package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	defaultWSAuthDeadline = 2000 * time.Millisecond
	defaultWSTicketTTL    = 30 * time.Second
	defaultWSRingSize     = 1000
	wsClientSendBuf       = 256
	wsCloseAuthFailed     = websocket.StatusCode(4401)
)

type wsTicketEntry struct {
	expiresAt time.Time
}

type wsClient struct {
	id   string
	conn *websocket.Conn
	send chan []byte
	done chan struct{}
	once sync.Once
}

func (c *wsClient) closeDone() {
	c.once.Do(func() { close(c.done) })
}

// WSHub manages authenticated local WebSocket clients, single-use WS tickets,
// 2,000 ms auth deadlines (close 4401), unified WSEventEnvelope framing, and a
// 1,000-event ring buffer for reconnect resume/resync_required (RT-02, M-09).
type WSHub struct {
	sessionID    string
	authDeadline time.Duration
	ticketTTL    time.Duration
	ringSize     int
	clock        func() time.Time

	mu      sync.Mutex
	closed  bool
	seq     int64
	ring    []WSEventEnvelope
	tickets map[string]wsTicketEntry
	clients map[*wsClient]struct{}
}

// NewWSHub initializes a WebSocket hub bound to sessionID.
func NewWSHub(sessionID string, authDeadline, ticketTTL time.Duration, clock func() time.Time) *WSHub {
	if sessionID == "" {
		sessionID = store.NewULID()
	}
	if authDeadline <= 0 {
		authDeadline = defaultWSAuthDeadline
	}
	if ticketTTL <= 0 {
		ticketTTL = defaultWSTicketTTL
	}
	if clock == nil {
		clock = time.Now
	}
	return &WSHub{
		sessionID:    sessionID,
		authDeadline: authDeadline,
		ticketTTL:    ticketTTL,
		ringSize:     defaultWSRingSize,
		clock:        clock,
		ring:         make([]WSEventEnvelope, 0, defaultWSRingSize),
		tickets:      make(map[string]wsTicketEntry),
		clients:      make(map[*wsClient]struct{}),
	}
}

// IssueTicket mints a cryptographically random single-use WebSocket auth ticket (TTL 30s).
func (h *WSHub) IssueTicket() (string, time.Time) {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	ticket := store.NewULID() + "-" + hex.EncodeToString(raw)
	exp := h.clock().UTC().Add(h.ticketTTL)

	h.mu.Lock()
	h.pruneExpiredTicketsLocked(h.clock().UTC())
	h.tickets[ticket] = wsTicketEntry{expiresAt: exp}
	h.mu.Unlock()

	return ticket, exp
}

// ConsumeTicket atomically validates and removes a single-use WS ticket.
func (h *WSHub) ConsumeTicket(ticket string) bool {
	if len(ticket) < 16 {
		return false
	}
	now := h.clock().UTC()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneExpiredTicketsLocked(now)
	ent, ok := h.tickets[ticket]
	if !ok {
		return false
	}
	delete(h.tickets, ticket)
	return now.Before(ent.expiresAt) || now.Equal(ent.expiresAt)
}

func (h *WSHub) pruneExpiredTicketsLocked(now time.Time) {
	for k, v := range h.tickets {
		if now.After(v.expiresAt) {
			delete(h.tickets, k)
		}
	}
}

// Publish records an event into the 1,000-event ring buffer with a monotonic seq
// and fans out the unified WSEventEnvelope to all authenticated clients.
func (h *WSHub) Publish(eventType string, payload any) WSEventEnvelope {
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		rawPayload = []byte("{}")
	}

	h.mu.Lock()
	h.seq++
	env := WSEventEnvelope{
		Type:    eventType,
		Seq:     h.seq,
		At:      h.clock().UTC().Format(time.RFC3339Nano),
		Payload: rawPayload,
	}
	if len(h.ring) >= h.ringSize {
		// Drop oldest entry while maintaining contiguous monotonic seq window.
		copy(h.ring, h.ring[1:])
		h.ring[len(h.ring)-1] = env
	} else {
		h.ring = append(h.ring, env)
	}
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()

	encoded, err := json.Marshal(env)
	if err != nil {
		return env
	}
	for _, c := range clients {
		select {
		case c.send <- encoded:
		default:
			// Slow consumer dropped for backpressure; client can resync via REST/resume.
		}
	}
	return env
}

// LatestSeq returns the latest published monotonic event sequence number.
func (h *WSHub) LatestSeq() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.seq
}

// snapshotReplay returns either the missed events with seq > lastSeq or a resync_required payload.
func (h *WSHub) snapshotReplay(lastSeq int64) (events []WSEventEnvelope, resync *WSResyncRequiredPayload, latest int64) {
	h.mu.Lock()
	defer h.mu.Unlock()

	latest = h.seq
	if len(h.ring) == 0 || lastSeq >= latest {
		return nil, nil, latest
	}
	oldest := h.ring[0].Seq
	if oldest > 1 && lastSeq+1 < oldest {
		return nil, &WSResyncRequiredPayload{
			Reason:             "ring_buffer_overflow",
			OldestAvailableSeq: oldest,
			LatestSeq:          latest,
		}, latest
	}
	for _, ev := range h.ring {
		if ev.Seq > lastSeq {
			events = append(events, ev)
		}
	}
	return events, nil, latest
}

// HandleWS upgrades an HTTP connection to WebSocket, enforces the strict 2,000 ms
// ticket authentication deadline (closing 4401 on failure/timeout), sends unified
// auth_ok, and serves live events plus resume/resync_required.
func (h *WSHub) HandleWS(w http.ResponseWriter, r *http.Request, expectedHost string) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{expectedHost},
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20) // 1 MiB max client control frame

	// Detach connection lifecycle from r.Context() per coder/websocket docs,
	// while still closing cleanly when WSHub.Close() runs.
	connCtx, cancelConn := context.WithCancel(context.Background())
	defer cancelConn()

	// Step 1: Enforce strict 2,000 ms auth deadline on FIRST client frame (RT-02).
	// Read in a goroutine with a separate timer rather than passing a timeout context
	// directly to conn.Read (which aborts the TCP socket immediately without sending
	// an RFC 6455 close frame). Closing conn directly on timer expiry transmits code 4401
	// cleanly and unblocks the reader goroutine.
	type firstRead struct {
		msgType websocket.MessageType
		raw     []byte
		err     error
	}
	readCh := make(chan firstRead, 1)
	go func() {
		mt, data, rErr := conn.Read(connCtx)
		readCh <- firstRead{msgType: mt, raw: data, err: rErr}
	}()

	timer := time.NewTimer(h.authDeadline)
	defer timer.Stop()

	var first firstRead
	select {
	case first = <-readCh:
	case <-timer.C:
		_ = conn.Close(wsCloseAuthFailed, "auth_timeout")
		cancelConn()
		<-readCh
		return
	}
	if first.err != nil || first.msgType != websocket.MessageText {
		_ = conn.Close(wsCloseAuthFailed, "auth_read_error")
		return
	}
	raw := first.raw

	var authMsg WSClientMessage
	if err := json.Unmarshal(raw, &authMsg); err != nil || authMsg.Type != "auth" || !h.ConsumeTicket(authMsg.Ticket) {
		_ = conn.Close(wsCloseAuthFailed, "auth_invalid")
		return
	}

	// Step 2: Register authenticated client.
	client := &wsClient{
		id:   store.NewULID(),
		conn: conn,
		send: make(chan []byte, wsClientSendBuf),
		done: make(chan struct{}),
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = conn.Close(websocket.StatusGoingAway, "server_shutting_down")
		return
	}
	h.clients[client] = struct{}{}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.clients, client)
		h.mu.Unlock()
		client.closeDone()
		_ = conn.Close(websocket.StatusNormalClosure, "closed")
	}()

	// Step 3: Send unified auth_ok envelope (matching api/schema/fixtures/ws_events.json).
	authOkEnv := h.makeControlEnvelope("auth_ok", 0, WSAuthOkPayload{SessionID: h.sessionID})
	if rawOK, err := json.Marshal(authOkEnv); err == nil {
		if err := h.writeFrame(connCtx, conn, rawOK); err != nil {
			return
		}
	}

	// Step 4: Start dedicated writer goroutine so publishes never block readers.
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for {
			select {
			case <-client.done:
				return
			case <-connCtx.Done():
				return
			case frame := <-client.send:
				if err := h.writeFrame(connCtx, conn, frame); err != nil {
					cancelConn()
					return
				}
			}
		}
	}()

	// Step 5: Read loop for client control frames (resume).
	for {
		mt, data, err := conn.Read(connCtx)
		if err != nil {
			break
		}
		if mt != websocket.MessageText {
			continue
		}
		var cm WSClientMessage
		if err := json.Unmarshal(data, &cm); err != nil {
			continue
		}
		if cm.Type == "resume" && cm.LastSeq != nil {
			h.handleResume(client, *cm.LastSeq)
		}
	}

	client.closeDone()
	cancelConn()
	<-writerDone
}

func (h *WSHub) handleResume(client *wsClient, lastSeq int64) {
	if lastSeq < 0 {
		lastSeq = 0
	}
	events, resync, latest := h.snapshotReplay(lastSeq)
	if resync != nil {
		env := h.makeControlEnvelope("resync_required", latest, resync)
		if raw, err := json.Marshal(env); err == nil {
			select {
			case client.send <- raw:
			case <-client.done:
			default:
			}
		}
		return
	}
	for _, ev := range events {
		raw, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		select {
		case client.send <- raw:
		case <-client.done:
			return
		default:
			return
		}
	}
}

func (h *WSHub) makeControlEnvelope(eventType string, seq int64, payload any) WSEventEnvelope {
	rawPayload, _ := json.Marshal(payload)
	return WSEventEnvelope{
		Type:    eventType,
		Seq:     seq,
		At:      h.clock().UTC().Format(time.RFC3339Nano),
		Payload: rawPayload,
	}
}

func (h *WSHub) writeFrame(ctx context.Context, conn *websocket.Conn, data []byte) error {
	wCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return conn.Write(wCtx, websocket.MessageText, data)
}

// Close terminates all active WebSocket connections cleanly.
func (h *WSHub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.clients = make(map[*wsClient]struct{})
	h.mu.Unlock()

	for _, c := range clients {
		c.closeDone()
		_ = c.conn.Close(websocket.StatusGoingAway, "server_shutdown")
	}
}

// TelemetryHook returns an engine.TelemetryHook forwarding live engine events over WebSocket.
func (h *WSHub) TelemetryHook() engine.TelemetryHook {
	return engine.TelemetryHook{
		OnExperimentStatus: func(ev engine.ExperimentStatusTelemetry) {
			h.Publish("experiment.status", WSExperimentStatusPayload{
				ExperimentID:  ev.ExperimentID,
				Status:        ev.Status,
				Reason:        ev.Reason,
				CompletedRuns: ev.CompletedRuns,
				TotalRuns:     ev.TotalRuns,
				SpentUSD:      ev.SpentUSD,
				CostCap:       ev.CostCap,
			})
		},
		OnContextTurn: func(runID, _ string, turn store.RunContextTurn) {
			segs := parseContextSegments(turn.SegmentsJSON)
			summary := make([]ContextSegmentSummaryDTO, 0, len(segs))
			for _, seg := range segs {
				summary = append(summary, ContextSegmentSummaryDTO{
					Kind:      seg.Kind,
					Bytes:     seg.Bytes,
					EstTokens: seg.EstTokens,
				})
			}
			h.Publish("run.context_turn", WSRunContextTurnPayload{
				RunID:          runID,
				TurnSeq:        turn.TurnSeq,
				TokensIn:       turn.TokensIn,
				TokensCached:   turn.TokensCached,
				TokensOut:      turn.TokensOut,
				SegmentSummary: summary,
			})
		},
		OnTraceStep: func(runID, experimentID string, step store.TraceStep) {
			var expPtr *string
			if experimentID != "" {
				expPtr = &experimentID
			}
			h.Publish("run.timeline_step", WSRunTimelineStepPayload{
				RunID:        runID,
				ExperimentID: expPtr,
				Step:         toTraceStepDTO(step),
			})
		},
		OnRunCompleted: func(ev engine.RunCompletedTelemetry) {
			var gs GraderSummaryDTO
			for _, gr := range ev.GraderResults {
				switch gr.Result {
				case "pass":
					gs.Passed++
				case "fail":
					gs.Failed++
				default:
					gs.Errored++
				}
			}
			h.Publish("run.completed", WSRunCompletedPayload{
				RunID:            ev.RunID,
				Status:           ev.Status,
				EnvFailureReason: ev.EnvFailureReason,
				CostUSD:          ev.CostUSD,
				GraderSummary:    gs,
			})
		},
		OnVerdictUpdated: func(experimentID string, verdicts []store.Verdict, adoptionAllowed bool) {
			vDTOs := make([]VerdictDTO, 0, len(verdicts))
			for _, v := range verdicts {
				vDTOs = append(vDTOs, VerdictDTO{
					CaseID:          v.CaseID,
					GraderID:        v.GraderID,
					KA:              v.KA,
					NA:              v.NA,
					KB:              v.KB,
					NB:              v.NB,
					EnvFailures:     v.EnvFailures,
					Result:          v.Result,
					FisherP:         v.FisherP,
					AdoptionAllowed: adoptionAllowed,
				})
			}
			h.Publish("verdict.updated", WSVerdictUpdatedPayload{
				ExperimentID: experimentID,
				Verdicts:     vDTOs,
			})
		},
	}
}

func parseContextSegments(raw string) []ContextSegmentDTO {
	if raw == "" {
		return []ContextSegmentDTO{}
	}
	var segs []ContextSegmentDTO
	if err := json.Unmarshal([]byte(raw), &segs); err != nil || segs == nil {
		return []ContextSegmentDTO{}
	}
	return segs
}

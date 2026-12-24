package capture

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// MaxRequestBodyBytes caps inbound request payloads at 16 MiB (M-03).
	MaxRequestBodyBytes int64 = 16 << 20

	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"

	AuthModeAPIKey       = "api_key"
	AuthModeAPIKeyHelper = "api_key_helper"
	AuthModeOAuth        = "oauth"

	AnthropicUpstreamBaseURL = "https://api.anthropic.com"
	OpenAIUpstreamBaseURL    = "https://api.openai.com"

	maxUsageLineBytes     = 512 << 10 // 512 KiB per SSE line for usage parsing
	maxNonSSEUsageBytes   = 2 << 20   // 2 MiB cap for non-SSE usage JSON parsing
	streamRelayBufferSize = 4096
)

var (
	// ErrProxyNotStarted is returned when RegisterRun is called before Start.
	ErrProxyNotStarted = errors.New("capture proxy has not been started")
	// ErrProxyClosed is returned when operations are attempted on a closed proxy.
	ErrProxyClosed = errors.New("capture proxy is closed")
	// ErrUpstreamNotAllowlisted is returned when UpstreamBaseURL violates the strict provider allow-list.
	ErrUpstreamNotAllowlisted = errors.New("upstream base URL is not allow-listed")
	// ErrRedirectRefused is returned whenever an upstream responds with any 3xx redirect (RT-05).
	ErrRedirectRefused = errors.New("capture proxy refused upstream HTTP redirect")
)

// RunProxyRegistration configures a single isolated run's path-secret route on the capture proxy.
type RunProxyRegistration struct {
	RunID           string
	Secret          string // 256-bit random hex (auto-generated if empty)
	Provider        string // "anthropic" | "openai"
	UpstreamBaseURL string // verified allow-listed host ONLY
	AuthMode        string // "api_key" | "api_key_helper" | "oauth"
	APIKeySlot      secrets.Key
	DataClass       store.DataClass
	ExcludedPrivate []string
	Sink            func(turn store.RunContextTurn)
}

type runState struct {
	reg         RunProxyRegistration
	upstreamURL *url.URL
	inFlight    sync.WaitGroup

	mu            sync.Mutex
	nextTurnSeq   int
	turns         []store.RunContextTurn
	sysPromptHash string
	toolsHash     string
}

// Proxy is the hardened 127.0.0.1 streaming capture proxy (F-06, F-47, D-18, RT-05).
type Proxy struct {
	store             *store.Store
	gate              *egress.Gate
	secrets           *secrets.Store
	allowTestUpstream bool
	client            *http.Client

	mu      sync.RWMutex
	ln      net.Listener
	srv     *http.Server
	addr    string
	started bool
	closed  bool
	runs    map[string]*runState // keyed by RunID
}

// NewProxy constructs a hardened capture proxy backed by CAS/store, egress policy gate,
// and Keychain secret store. Set allowTestUpstream=false in production so only fixed
// provider HTTPS hosts (https://api.anthropic.com, https://api.openai.com) are accepted.
func NewProxy(st *store.Store, gate *egress.Gate, sec *secrets.Store, allowTestUpstream bool) (*Proxy, error) {
	if st == nil {
		return nil, errors.New("capture proxy requires non-nil store")
	}
	if gate == nil {
		return nil, errors.New("capture proxy requires non-nil egress gate")
	}

	transport := &http.Transport{
		Proxy: nil, // Never obey HTTP_PROXY/HTTPS_PROXY overrides.
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	}

	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("%w: redirect target %s", ErrRedirectRefused, req.URL.Redacted())
		},
	}

	return &Proxy{
		store:             st,
		gate:              gate,
		secrets:           sec,
		allowTestUpstream: allowTestUpstream,
		client:            client,
		runs:              make(map[string]*runState),
	}, nil
}

// Start binds strictly on IPv4 loopback 127.0.0.1:0 (never 0.0.0.0 or localhost) and begins serving.
func (p *Proxy) Start() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return "", ErrProxyClosed
	}
	if p.started {
		return p.addr, nil
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen 127.0.0.1:0: %w", err)
	}
	addr := ln.Addr().String()
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		_ = ln.Close()
		return "", fmt.Errorf("refused non-loopback listener address %q", addr)
	}

	srv := &http.Server{
		Handler:           p, // Direct handler (NOT http.ServeMux) so raw ".." / "//" are never auto-cleaned.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	p.ln = ln
	p.srv = srv
	p.addr = addr
	p.started = true

	go func() {
		_ = srv.Serve(ln)
	}()

	return addr, nil
}

// Addr returns the bound 127.0.0.1:<port> address, or empty if not started.
func (p *Proxy) Addr() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.addr
}

// Close gracefully shuts down the capture proxy listener and closes idle upstream connections.
func (p *Proxy) Close(ctx context.Context) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	srv := p.srv
	p.mu.Unlock()

	if p.client != nil {
		p.client.CloseIdleConnections()
	}
	if srv == nil {
		return nil
	}
	if ctx == nil {
		return srv.Close()
	}
	return srv.Shutdown(ctx)
}

// GenerateRunSecret creates a cryptographically random 256-bit hex secret for per-run proxy URLs.
func GenerateRunSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate run secret: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// GenerateDummyAPIKey returns an ephemeral placeholder API key safe to pass to child CLI processes (D-18, RT-04).
// Its format intentionally does not match live provider key patterns scanned by INF-15.
func GenerateDummyAPIKey(provider string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	suffix := hex.EncodeToString(b[:])
	if strings.EqualFold(strings.TrimSpace(provider), ProviderAnthropic) {
		return "sk-ant-zoorompt-dummy-" + suffix
	}
	return "sk-zoorompt-dummy-" + suffix
}

// RegisterRun validates and registers an isolated per-run secret route, returning the
// base URL (http://127.0.0.1:<port>/<secret>) suitable for ANTHROPIC_BASE_URL / OPENAI_BASE_URL.
func (p *Proxy) RegisterRun(reg RunProxyRegistration) (string, error) {
	if strings.TrimSpace(reg.RunID) == "" {
		return "", errors.New("runID is required")
	}
	reg.Provider = strings.ToLower(strings.TrimSpace(reg.Provider))
	if reg.Provider != ProviderAnthropic && reg.Provider != ProviderOpenAI {
		return "", fmt.Errorf("unsupported provider %q", reg.Provider)
	}

	if reg.UpstreamBaseURL == "" {
		if reg.Provider == ProviderAnthropic {
			reg.UpstreamBaseURL = AnthropicUpstreamBaseURL
		} else {
			reg.UpstreamBaseURL = OpenAIUpstreamBaseURL
		}
	}
	upURL, err := validateUpstreamBaseURL(reg.Provider, reg.UpstreamBaseURL, p.allowTestUpstream)
	if err != nil {
		return "", err
	}
	reg.UpstreamBaseURL = strings.TrimRight(upURL.String(), "/")

	reg.AuthMode = strings.ToLower(strings.TrimSpace(reg.AuthMode))
	switch reg.AuthMode {
	case AuthModeAPIKey:
		if reg.APIKeySlot == "" {
			if reg.Provider == ProviderAnthropic {
				reg.APIKeySlot = secrets.AnthropicAPIKey
			} else {
				reg.APIKeySlot = secrets.OpenAIAPIKey
			}
		}
		if !reg.APIKeySlot.Valid() {
			return "", fmt.Errorf("invalid APIKeySlot %q", reg.APIKeySlot)
		}
	case AuthModeAPIKeyHelper:
		if reg.APIKeySlot != "" && !reg.APIKeySlot.Valid() {
			return "", fmt.Errorf("invalid APIKeySlot %q", reg.APIKeySlot)
		}
	case AuthModeOAuth:
		// OAuth forwards incoming Authorization untouched without persisting it.
	default:
		return "", fmt.Errorf("unsupported authMode %q", reg.AuthMode)
	}

	switch reg.DataClass {
	case store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly:
	default:
		return "", fmt.Errorf("invalid dataClass %q", reg.DataClass)
	}

	if reg.Secret == "" {
		sec, err := GenerateRunSecret()
		if err != nil {
			return "", err
		}
		reg.Secret = sec
	} else if err := validateRunSecret(reg.Secret); err != nil {
		return "", err
	}

	if len(reg.ExcludedPrivate) > 0 {
		cp := make([]string, len(reg.ExcludedPrivate))
		copy(cp, reg.ExcludedPrivate)
		reg.ExcludedPrivate = cp
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return "", ErrProxyClosed
	}
	if !p.started {
		return "", ErrProxyNotStarted
	}
	if _, exists := p.runs[reg.RunID]; exists {
		return "", fmt.Errorf("run %q already registered", reg.RunID)
	}
	for _, existing := range p.runs {
		if subtle.ConstantTimeCompare([]byte(existing.reg.Secret), []byte(reg.Secret)) == 1 {
			return "", errors.New("duplicate run proxy secret")
		}
	}

	p.runs[reg.RunID] = &runState{
		reg:         reg,
		upstreamURL: upURL,
	}

	return fmt.Sprintf("http://%s/%s", p.addr, reg.Secret), nil
}

// UnregisterRun revokes a run's secret route immediately and returns all staged
// per-turn context ledger rows plus the captured system_prompt_hash and tools_hash.
func (p *Proxy) UnregisterRun(runID string) (turns []store.RunContextTurn, sysPromptHash, toolsHash string) {
	p.mu.Lock()
	st, ok := p.runs[runID]
	if ok {
		delete(p.runs, runID)
	}
	p.mu.Unlock()

	if !ok {
		return nil, "", ""
	}

	// Wait for any in-flight proxy requests for this run to finish recording
	// their RunContextTurn before returning staged turns.
	st.inFlight.Wait()

	st.mu.Lock()
	defer st.mu.Unlock()

	turns = make([]store.RunContextTurn, len(st.turns))
	copy(turns, st.turns)
	sort.Slice(turns, func(i, j int) bool {
		return turns[i].TurnSeq < turns[j].TurnSeq
	})
	return turns, st.sysPromptHash, st.toolsHash
}

// ServeHTTP handles every incoming capture proxy request with strict RT-05 & M-03 enforcement.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawPath, rawQuery := extractRawPathAndQuery(r)

	// 1. Reject path traversal, double-slashes, encoded dot-segments, or malformed paths BEFORE routing (RT-05).
	providedSecret, upstreamPath, ok := splitAndValidateProxyPath(rawPath, r.URL.Path, r.URL.RawPath)
	if !ok {
		p.denyAndAudit(r.Context(), w, store.ClassLocalOnly, "capture_proxy:invalid_path", "capture_proxy:rejected", false, false)
		return
	}

	// 2. Constant-time secret match across ALL registered runs (RT-05).
	state := p.lookupRunConstantTime(providedSecret)
	if state == nil {
		p.denyAndAudit(r.Context(), w, store.ClassLocalOnly, "capture_proxy:unknown_secret", "capture_proxy:rejected", false, false)
		return
	}
	defer state.inFlight.Done()

	// 3. Strict provider (method, path) allow-list (M-03).
	if !isAllowedProviderEndpoint(state.reg.Provider, r.Method, upstreamPath) {
		target := fmt.Sprintf("run:%s:%s %s", state.reg.RunID, r.Method, upstreamPath)
		p.denyAndAudit(r.Context(), w, state.reg.DataClass, target, state.reg.UpstreamBaseURL+upstreamPath, true, false)
		return
	}

	// 4. Cap inbound request body at 16 MiB (M-03).
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "request body exceeds 16 MiB limit")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "failed to read request body")
		return
	}

	// 5. Classify 9-segment context & strip sensitive fields (zero HTTP auth headers touch blobs/DB/logs).
	var classified classifiedRequest
	switch state.reg.Provider {
	case ProviderAnthropic:
		classified, err = classifyAnthropicDetailed(body, state.reg.ExcludedPrivate)
	case ProviderOpenAI:
		classified, err = classifyOpenAIDetailed(body, state.reg.ExcludedPrivate)
	default:
		writeJSONError(w, http.StatusForbidden, egress.CodeCaptureProxyForbidden, "unsupported provider")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "INVALID_JSON", "request body must be valid JSON")
		return
	}

	// 6. Egress policy gate (N-01, Row 24, INF-15 secret scan on request body BEFORE writing blobs or dialing).
	// Dummy keys (sk-ant-zoorompt-dummy-*, sk-zoorompt-dummy-*) do not match live secret rules,
	// so live keys pasted in prompts are still caught fail-closed by INF-15.
	destURL := state.reg.UpstreamBaseURL + upstreamPath
	_, err = p.gate.Prepare(r.Context(), egress.Request{
		Actor:                  "capture_proxy",
		Target:                 fmt.Sprintf("run:%s:%s", state.reg.RunID, upstreamPath),
		Destination:            destURL,
		DestKind:               egress.DestCaptureProxy,
		Purpose:                egress.PurposeProxyForward,
		DataClass:              state.reg.DataClass,
		CaptureSecretValid:     true,
		CaptureHostAllowlisted: true,
		SkipSecretScan:         false,
	}, body)
	if err != nil {
		code := egress.CodeCaptureProxyForbidden
		if errors.Is(err, egress.ErrSecretDetected) {
			code = egress.CodeSecretDetected
		}
		writeJSONError(w, http.StatusForbidden, code, "egress policy denied request")
		return
	}

	// 7. Persist system_prompt, tools_schema, and sanitized messages blobs immediately for crash safety (F-47).
	var sysHash, toolsHash, messagesBlob string
	if len(classified.SystemBytes) > 0 {
		h, _, putErr := p.store.Blobs().Put(classified.SystemBytes)
		if putErr != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to persist system prompt blob")
			return
		}
		sysHash = h
	}
	if len(classified.ToolsBytes) > 0 {
		h, _, putErr := p.store.Blobs().Put(classified.ToolsBytes)
		if putErr != nil {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to persist tools schema blob")
			return
		}
		toolsHash = h
	}
	msgBytes := classified.SanitizedMessages
	if len(msgBytes) == 0 {
		msgBytes = []byte("[]")
	}
	messagesBlob, _, err = p.store.Blobs().Put(msgBytes)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to persist messages blob")
		return
	}

	segments := classified.Segments
	if segments == nil {
		segments = []ContextSegment{}
	}
	segmentsBytes, err := json.Marshal(segments)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to serialize context segments")
		return
	}

	// 8. Build outbound request targeting ONLY the validated allow-listed upstream host & inject Keychain key (D-18).
	forwardURL := buildUpstreamForwardURL(state.upstreamURL, upstreamPath, rawQuery)
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, forwardURL, bytes.NewReader(body))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to build upstream request")
		return
	}
	copySafeRequestHeaders(upReq.Header, r.Header)
	if upReq.Header.Get("Content-Type") == "" {
		upReq.Header.Set("Content-Type", "application/json")
	}

	if err := p.injectOutboundAuth(r.Context(), state.reg, upReq, r); err != nil {
		writeJSONError(w, http.StatusBadGateway, "UPSTREAM_AUTH_FAILED", "failed to prepare upstream credentials")
		return
	}

	// Allocate monotonic turn_seq before dialing so concurrent turns keep deterministic sequence order.
	state.mu.Lock()
	state.nextTurnSeq++
	turnSeq := state.nextTurnSeq
	state.mu.Unlock()

	// 9. Dial allow-listed upstream (TLS >= 1.2 for HTTPS, ALL 3xx redirects refused).
	resp, err := p.client.Do(upReq)
	if err != nil {
		if errors.Is(err, ErrRedirectRefused) {
			// Audit refused redirect attempt under Row 24.
			_, _ = p.gate.Prepare(r.Context(), egress.Request{
				Actor:                  "capture_proxy",
				Target:                 fmt.Sprintf("run:%s:%s:redirect_refused", state.reg.RunID, upstreamPath),
				Destination:            destURL,
				DestKind:               egress.DestCaptureProxy,
				Purpose:                egress.PurposeProxyForward,
				DataClass:              state.reg.DataClass,
				CaptureSecretValid:     true,
				CaptureHostAllowlisted: false,
			}, nil)
		}
		writeJSONError(w, http.StatusBadGateway, "UPSTREAM_ERROR", "upstream request failed")
		return
	}
	defer resp.Body.Close()

	// 10. Relay response headers (stripping cookies/auth/hop-by-hop) & stream response zero-buffer via http.Flusher.
	copySafeResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)

	isSSE := strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream")
	usage := relayAndParseUsage(w, resp.Body, state.reg.Provider, isSSE)

	// 11. Stage RunContextTurn and emit live Sink telemetry callback.
	turn := store.RunContextTurn{
		TurnSeq:          turnSeq,
		SystemPromptHash: sysHash,
		ToolsHash:        toolsHash,
		MessagesBlob:     messagesBlob,
		SegmentsJSON:     string(segmentsBytes),
		TokensIn:         usage.TokensIn,
		TokensCached:     usage.TokensCached,
		TokensOut:        usage.TokensOut,
		RecordedAt:       store.NowRFC3339(),
	}

	state.mu.Lock()
	state.turns = append(state.turns, turn)
	if sysHash != "" {
		state.sysPromptHash = sysHash
	}
	if toolsHash != "" {
		state.toolsHash = toolsHash
	}
	sink := state.reg.Sink
	state.mu.Unlock()

	if sink != nil {
		sink(turn)
	}
}

func (p *Proxy) denyAndAudit(ctx context.Context, w http.ResponseWriter, class store.DataClass, target, dest string, secretValid, hostAllowlisted bool) {
	_, _ = p.gate.Prepare(ctx, egress.Request{
		Actor:                  "capture_proxy",
		Target:                 target,
		Destination:            dest,
		DestKind:               egress.DestCaptureProxy,
		Purpose:                egress.PurposeProxyForward,
		DataClass:              class,
		CaptureSecretValid:     secretValid,
		CaptureHostAllowlisted: hostAllowlisted,
	}, nil)
	writeJSONError(w, http.StatusForbidden, egress.CodeCaptureProxyForbidden, "capture proxy forbidden")
}

func (p *Proxy) lookupRunConstantTime(providedSecret string) *runState {
	p.mu.RLock()
	defer p.mu.RUnlock()

	var matched *runState
	providedBytes := []byte(providedSecret)
	for _, st := range p.runs {
		if subtle.ConstantTimeCompare(providedBytes, []byte(st.reg.Secret)) == 1 {
			matched = st
		}
	}
	if matched != nil {
		matched.inFlight.Add(1)
	}
	return matched
}

func (p *Proxy) injectOutboundAuth(ctx context.Context, reg RunProxyRegistration, upReq, inReq *http.Request) error {
	switch reg.AuthMode {
	case AuthModeAPIKey:
		return p.injectKeychainSecret(ctx, reg.Provider, reg.APIKeySlot, upReq)

	case AuthModeAPIKeyHelper:
		if reg.APIKeySlot != "" && p.secrets != nil {
			return p.injectKeychainSecret(ctx, reg.Provider, reg.APIKeySlot, upReq)
		}
		// Helper supplied its own auth header; forward untouched without storing anywhere.
		if reg.Provider == ProviderAnthropic {
			if k := inReq.Header.Get("x-api-key"); k != "" {
				upReq.Header.Set("x-api-key", k)
			}
		} else {
			if a := inReq.Header.Get("Authorization"); a != "" {
				upReq.Header.Set("Authorization", a)
			}
		}
		return nil

	case AuthModeOAuth:
		// Forward OAuth Authorization untouched without persisting it in any blob, DB row, or log.
		if a := inReq.Header.Get("Authorization"); a != "" {
			upReq.Header.Set("Authorization", a)
		}
		return nil

	default:
		return fmt.Errorf("unsupported authMode %q", reg.AuthMode)
	}
}

func (p *Proxy) injectKeychainSecret(ctx context.Context, provider string, slot secrets.Key, upReq *http.Request) error {
	if p.secrets == nil {
		return errors.New("secrets store is not configured")
	}
	val, err := p.secrets.Get(ctx, slot)
	if err != nil {
		return err
	}
	switch provider {
	case ProviderAnthropic:
		upReq.Header.Set("x-api-key", val.RevealString())
	case ProviderOpenAI:
		upReq.Header.Set("Authorization", "Bearer "+val.RevealString())
	default:
		return fmt.Errorf("unsupported provider %q", provider)
	}
	return nil
}

// --- Path, Endpoint & Upstream Validation ---

func validateUpstreamBaseURL(provider, rawURL string, allowTestUpstream bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstreamNotAllowlisted, err)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: userinfo not allowed", ErrUpstreamNotAllowlisted)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%w: query and fragment not allowed", ErrUpstreamNotAllowlisted)
	}
	if u.Path != "" && u.Path != "/" {
		return nil, fmt.Errorf("%w: non-root base path %q not allowed", ErrUpstreamNotAllowlisted, u.Path)
	}
	u.Path = ""
	u.RawPath = ""

	host := strings.ToLower(u.Hostname())
	port := u.Port()

	// Production fixed allow-list.
	if u.Scheme == "https" && (port == "" || port == "443") {
		if provider == ProviderAnthropic && host == "api.anthropic.com" {
			return u, nil
		}
		if provider == ProviderOpenAI && host == "api.openai.com" {
			return u, nil
		}
	}

	// Test loopback allow-list (STRICTLY 127.0.0.1:<port> and ONLY when allowTestUpstream==true).
	if allowTestUpstream && (u.Scheme == "http" || u.Scheme == "https") && host == "127.0.0.1" && port != "" {
		return u, nil
	}

	return nil, fmt.Errorf("%w: %q for provider %q", ErrUpstreamNotAllowlisted, rawURL, provider)
}

func validateRunSecret(secret string) error {
	if len(secret) == 0 {
		return errors.New("run secret must not be empty")
	}
	if strings.Contains(secret, "..") || strings.ContainsAny(secret, "/\\?#% \t\r\n") {
		return errors.New("run secret contains forbidden path characters")
	}
	for i := 0; i < len(secret); i++ {
		if secret[i] < 0x21 || secret[i] > 0x7e {
			return errors.New("run secret contains control or non-ASCII characters")
		}
	}
	return nil
}

func extractRawPathAndQuery(r *http.Request) (rawPath, rawQuery string) {
	if r.RequestURI != "" {
		if idx := strings.IndexByte(r.RequestURI, '?'); idx >= 0 {
			return r.RequestURI[:idx], r.RequestURI[idx+1:]
		}
		return r.RequestURI, ""
	}
	if r.URL != nil {
		if r.URL.RawPath != "" {
			return r.URL.RawPath, r.URL.RawQuery
		}
		return r.URL.Path, r.URL.RawQuery
	}
	return "", ""
}

func splitAndValidateProxyPath(rawPath, urlPath, urlRawPath string) (secret, upstreamPath string, ok bool) {
	for _, candidate := range []string{rawPath, urlPath, urlRawPath} {
		if candidate == "" {
			continue
		}
		if hasForbiddenPathSequence(candidate) {
			return "", "", false
		}
	}
	if rawPath == "" || rawPath[0] != '/' {
		return "", "", false
	}

	trimmed := rawPath[1:]
	slashIdx := strings.IndexByte(trimmed, '/')
	if slashIdx <= 0 || slashIdx == len(trimmed)-1 {
		return "", "", false
	}
	secret = trimmed[:slashIdx]
	upstreamPath = trimmed[slashIdx:] // begins with "/"

	// Verify every path segment is clean and non-empty.
	segments := strings.Split(trimmed, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return "", "", false
		}
	}
	return secret, upstreamPath, true
}

func hasForbiddenPathSequence(p string) bool {
	if strings.Contains(p, "..") || strings.Contains(p, "//") || strings.ContainsAny(p, "\\\x00") {
		return true
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") || strings.Contains(lower, "%00") {
		return true
	}
	return false
}

func isAllowedProviderEndpoint(provider, method, upstreamPath string) bool {
	if method != http.MethodPost {
		return false
	}
	switch provider {
	case ProviderAnthropic:
		return upstreamPath == "/v1/messages"
	case ProviderOpenAI:
		return upstreamPath == "/v1/chat/completions" || upstreamPath == "/v1/responses"
	default:
		return false
	}
}

func buildUpstreamForwardURL(base *url.URL, upstreamPath, rawQuery string) string {
	u := *base
	u.Path = upstreamPath
	u.RawPath = ""
	if rawQuery != "" {
		if q, err := url.ParseQuery(rawQuery); err == nil {
			for k := range q {
				lk := strings.ToLower(k)
				if lk == "api_key" || lk == "key" || lk == "token" || lk == "access_token" || lk == "authorization" {
					q.Del(k)
				}
			}
			u.RawQuery = q.Encode()
		}
	}
	return u.String()
}

// --- Header Filtering (N-08, RT-05) ---

var strippedRequestHeaders = map[string]struct{}{
	"authorization":       {},
	"x-api-key":           {},
	"cookie":              {},
	"set-cookie":          {},
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailer":             {},
	"transfer-encoding":   {},
	"upgrade":             {},
	"host":                {},
	"content-length":      {},
	"accept-encoding":     {}, // Let Go Transport negotiate & transparently decompress for usage parsing.
}

var strippedResponseHeaders = map[string]struct{}{
	"authorization":       {},
	"x-api-key":           {},
	"cookie":              {},
	"set-cookie":          {},
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailer":             {},
	"transfer-encoding":   {},
	"upgrade":             {},
}

func copySafeRequestHeaders(dst, src http.Header) {
	connHops := connectionHopHeaders(src)
	for k, vals := range src {
		lk := strings.ToLower(k)
		if _, strip := strippedRequestHeaders[lk]; strip {
			continue
		}
		if _, hop := connHops[lk]; hop {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func copySafeResponseHeaders(dst, src http.Header) {
	connHops := connectionHopHeaders(src)
	for k, vals := range src {
		lk := strings.ToLower(k)
		if _, strip := strippedResponseHeaders[lk]; strip {
			continue
		}
		if _, hop := connHops[lk]; hop {
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func connectionHopHeaders(h http.Header) map[string]struct{} {
	vals := h.Values("Connection")
	if len(vals) == 0 {
		return nil
	}
	out := make(map[string]struct{})
	for _, v := range vals {
		for _, token := range strings.Split(v, ",") {
			if name := strings.ToLower(strings.TrimSpace(token)); name != "" {
				out[name] = struct{}{}
			}
		}
	}
	return out
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": msg,
		},
	})
}

// --- Zero-Buffer Streaming Relay & Usage Token Parser ---

type parsedUsage struct {
	TokensIn     int
	TokensCached int
	TokensOut    int
}

func relayAndParseUsage(w http.ResponseWriter, body io.Reader, provider string, isSSE bool) parsedUsage {
	flusher, canFlush := w.(http.Flusher)

	if isSSE {
		parser := newSSEUsageParser(provider)
		buf := make([]byte, streamRelayBufferSize)
		for {
			n, readErr := body.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				_, _ = w.Write(chunk)
				if canFlush {
					flusher.Flush()
				}
				parser.Feed(chunk)
			}
			if readErr != nil {
				break
			}
		}
		parser.Finish()
		return parser.Usage()
	}

	// Non-SSE response: stream directly to client while teeing up to maxNonSSEUsageBytes for usage extraction.
	var captureBuf bytes.Buffer
	buf := make([]byte, streamRelayBufferSize)
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = w.Write(chunk)
			if canFlush {
				flusher.Flush()
			}
			if captureBuf.Len() < maxNonSSEUsageBytes {
				rem := maxNonSSEUsageBytes - captureBuf.Len()
				if len(chunk) > rem {
					captureBuf.Write(chunk[:rem])
				} else {
					captureBuf.Write(chunk)
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	return parseResponseUsageJSON(captureBuf.Bytes(), provider)
}

type sseUsageParser struct {
	provider      string
	lineBuf       bytes.Buffer
	lineOverflow  bool
	inputTokens   int
	cacheCreation int
	cacheRead     int
	outputTokens  int
}

func newSSEUsageParser(provider string) *sseUsageParser {
	return &sseUsageParser{provider: provider}
}

func (p *sseUsageParser) Feed(chunk []byte) {
	for len(chunk) > 0 {
		nlIdx := bytes.IndexByte(chunk, '\n')
		if nlIdx < 0 {
			p.appendLine(chunk)
			return
		}
		p.appendLine(chunk[:nlIdx])
		p.processLine()
		chunk = chunk[nlIdx+1:]
	}
}

func (p *sseUsageParser) Finish() {
	if p.lineBuf.Len() > 0 || p.lineOverflow {
		p.processLine()
	}
}

func (p *sseUsageParser) appendLine(data []byte) {
	if p.lineOverflow {
		return
	}
	if p.lineBuf.Len()+len(data) > maxUsageLineBytes {
		p.lineBuf.Reset()
		p.lineOverflow = true
		return
	}
	p.lineBuf.Write(data)
}

func (p *sseUsageParser) processLine() {
	defer func() {
		p.lineBuf.Reset()
		p.lineOverflow = false
	}()
	if p.lineOverflow {
		return
	}
	line := bytes.TrimRight(p.lineBuf.Bytes(), "\r")
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	payload := bytes.TrimSpace(line[len("data:"):])
	if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
		return
	}
	p.applyJSON(payload)
}

func (p *sseUsageParser) applyJSON(payload []byte) {
	switch p.provider {
	case ProviderAnthropic:
		var ev struct {
			Type    string `json:"type"`
			Message *struct {
				Usage *anthropicUsage `json:"usage"`
			} `json:"message"`
			Usage *anthropicUsage `json:"usage"`
		}
		if err := json.Unmarshal(payload, &ev); err != nil {
			return
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil && ev.Message.Usage != nil {
				p.applyAnthropicUsage(ev.Message.Usage)
			}
		case "message_delta":
			if ev.Usage != nil {
				p.applyAnthropicUsage(ev.Usage)
			}
		}

	case ProviderOpenAI:
		var ev struct {
			Type     string       `json:"type"`
			Usage    *openAIUsage `json:"usage"`
			Response *struct {
				Usage *openAIUsage `json:"usage"`
			} `json:"response"`
		}
		if err := json.Unmarshal(payload, &ev); err != nil {
			return
		}
		if ev.Usage != nil {
			p.applyOpenAIUsage(ev.Usage)
		}
		if ev.Response != nil && ev.Response.Usage != nil {
			p.applyOpenAIUsage(ev.Response.Usage)
		}
	}
}

func (p *sseUsageParser) applyAnthropicUsage(u *anthropicUsage) {
	if u.InputTokens > 0 {
		p.inputTokens = u.InputTokens
	}
	if u.CacheCreationInputTokens > 0 {
		p.cacheCreation = u.CacheCreationInputTokens
	}
	if u.CacheReadInputTokens > 0 {
		p.cacheRead = u.CacheReadInputTokens
	}
	if u.OutputTokens > 0 {
		p.outputTokens = u.OutputTokens
	}
}

func (p *sseUsageParser) applyOpenAIUsage(u *openAIUsage) {
	if u.PromptTokens > 0 {
		p.inputTokens = u.PromptTokens
	}
	if u.InputTokens > 0 {
		p.inputTokens = u.InputTokens
	}
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens > 0 {
		p.cacheRead = u.PromptTokensDetails.CachedTokens
	}
	if u.InputTokensDetails != nil && u.InputTokensDetails.CachedTokens > 0 {
		p.cacheRead = u.InputTokensDetails.CachedTokens
	}
	if u.CompletionTokens > 0 {
		p.outputTokens = u.CompletionTokens
	}
	if u.OutputTokens > 0 {
		p.outputTokens = u.OutputTokens
	}
}

func (p *sseUsageParser) Usage() parsedUsage {
	if p.provider == ProviderAnthropic {
		return parsedUsage{
			TokensIn:     p.inputTokens + p.cacheCreation + p.cacheRead,
			TokensCached: p.cacheRead,
			TokensOut:    p.outputTokens,
		}
	}
	return parsedUsage{
		TokensIn:     p.inputTokens,
		TokensCached: p.cacheRead,
		TokensOut:    p.outputTokens,
	}
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	OutputTokens             int `json:"output_tokens"`
}

type openAIUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	InputTokens        int `json:"input_tokens"`
	OutputTokens       int `json:"output_tokens"`
	InputTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

func parseResponseUsageJSON(body []byte, provider string) parsedUsage {
	if len(bytes.TrimSpace(body)) == 0 {
		return parsedUsage{}
	}
	switch provider {
	case ProviderAnthropic:
		var resp struct {
			Usage *anthropicUsage `json:"usage"`
		}
		if err := json.Unmarshal(body, &resp); err != nil || resp.Usage == nil {
			return parsedUsage{}
		}
		u := resp.Usage
		return parsedUsage{
			TokensIn:     u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens,
			TokensCached: u.CacheReadInputTokens,
			TokensOut:    u.OutputTokens,
		}

	case ProviderOpenAI:
		var resp struct {
			Usage *openAIUsage `json:"usage"`
		}
		if err := json.Unmarshal(body, &resp); err != nil || resp.Usage == nil {
			return parsedUsage{}
		}
		parser := newSSEUsageParser(ProviderOpenAI)
		parser.applyOpenAIUsage(resp.Usage)
		return parser.Usage()

	default:
		return parsedUsage{}
	}
}

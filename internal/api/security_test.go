package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock(t time.Time) *testClock {
	return &testClock{now: t}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func extractBootstrapCode(t *testing.T, bootstrapURL string) string {
	t.Helper()
	const marker = "#code="
	idx := strings.Index(bootstrapURL, marker)
	if idx < 0 {
		t.Fatalf("bootstrapURL missing #code=: %q", bootstrapURL)
	}
	return bootstrapURL[idx+len(marker):]
}

func assertZeroCORSHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	for k := range resp.Header {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Fatalf("forbidden CORS header emitted: %s=%v", k, resp.Header[k])
		}
	}
}

func extractCSPNonce(t *testing.T, csp string) string {
	t.Helper()
	const prefix = "style-src 'self' 'nonce-"
	idx := strings.Index(csp, prefix)
	if idx < 0 {
		t.Fatalf("CSP missing %q: %s", prefix, csp)
	}
	rest := csp[idx+len(prefix):]
	end := strings.IndexByte(rest, '\'')
	if end <= 0 {
		t.Fatalf("CSP malformed nonce directive: %s", csp)
	}
	nonce := rest[:end]
	raw, err := base64.StdEncoding.DecodeString(nonce)
	if err != nil || len(raw) != 16 {
		t.Fatalf("expected 128-bit base64 CSP nonce, got %q (len=%d err=%v)", nonce, len(raw), err)
	}
	return nonce
}

func assertStandardSecurityHeaders(t *testing.T, resp *http.Response, port int) string {
	t.Helper()
	assertZeroCORSHeaders(t, resp)
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("expected Referrer-Policy: no-referrer, got %q", got)
	}
	gotCSP := resp.Header.Get("Content-Security-Policy")
	if strings.Contains(gotCSP, "'unsafe-inline'") {
		t.Fatalf("CSP MUST NEVER contain 'unsafe-inline': %s", gotCSP)
	}
	if strings.Contains(gotCSP, "'unsafe-eval'") {
		t.Fatalf("CSP MUST NEVER contain 'unsafe-eval': %s", gotCSP)
	}
	if !strings.Contains(gotCSP, "form-action 'none'") {
		t.Fatalf("CSP MUST contain form-action 'none': %s", gotCSP)
	}
	nonce := extractCSPNonce(t, gotCSP)
	wantCSP := buildDefaultCSP(port, nonce)
	if gotCSP != wantCSP {
		t.Fatalf("CSP mismatch:\nwant: %s\ngot:  %s", wantCSP, gotCSP)
	}
	return nonce
}

func readErrorCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read error body: %v", err)
	}
	var env ErrorEnvelope
	decodeStrict(t, raw, &env)
	if env.Error.RequestID == "" {
		t.Fatalf("error envelope missing requestId: %s", string(raw))
	}
	return env.Error.Code
}

// TestRT01_AuthBootstrapReplayExpiryRateLimitAndSession0600 verifies RT-01:
// 1. 127.0.0.1 binding & atomic 0600 session.json written and cleaned up on Close.
// 2. Single-use #code exchange sets HttpOnly; SameSite=Strict cookie + returns wsTicket.
// 3. Replaying the same #code returns 401 AUTH_CODE_INVALID.
// 4. Expired #code (>30s TTL) returns 401 AUTH_CODE_INVALID.
// 5. Brute-force auth exchange attempts trigger 429 RATE_LIMIT_EXCEEDED.
func TestRT01_AuthBootstrapReplayExpiryRateLimitAndSession0600(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	clk := newTestClock(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "")
	gate := egress.NewGate(st, nil, nil)

	srv, err := NewServer(Dependencies{
		Store:         st,
		Gate:          gate,
		Secrets:       sec,
		DataDir:       dataDir,
		CodeTTL:       30 * time.Second,
		AuthRateLimit: 4,
		Clock:         clk.Now,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, bootstrapURL, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("expected 127.0.0.1 binding, got %q", addr)
	}
	baseURL := "http://" + addr

	// 1. Verify session.json exists with exact mode 0600 and matching fields.
	sessPath := filepath.Join(dataDir, "session.json")
	fi, err := os.Stat(sessPath)
	if err != nil {
		t.Fatalf("stat session.json: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected session.json mode 0600, got %o", perm)
	}
	rawSess, err := os.ReadFile(sessPath)
	if err != nil {
		t.Fatalf("read session.json: %v", err)
	}
	var sf SessionFile
	if err := json.Unmarshal(rawSess, &sf); err != nil {
		t.Fatalf("unmarshal session.json: %v", err)
	}
	if sf.Port != srv.Port() || sf.Token != srv.SessionToken() || sf.PID != os.Getpid() || sf.StartedAt == "" {
		t.Fatalf("unexpected session.json contents: %+v", sf)
	}

	client := &http.Client{Timeout: 5 * time.Second}

	// Unauthenticated /api/health -> 401 AUTH_REQUIRED.
	resp, err := client.Get(baseURL + "/api/health")
	if err != nil {
		t.Fatalf("unauth health: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth /api/health, got %d", resp.StatusCode)
	}
	assertStandardSecurityHeaders(t, resp, srv.Port())
	if code := readErrorCode(t, resp); code != CodeAuthRequired {
		t.Fatalf("expected AUTH_REQUIRED, got %q", code)
	}
	resp.Body.Close()

	// 2. Valid single-use #code exchange.
	code1 := extractBootstrapCode(t, bootstrapURL)
	exchReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/exchange", bytes.NewBufferString(`{"code":"`+code1+`"}`))
	exchReq.Header.Set("Content-Type", "application/json")
	exchReq.Header.Set("Origin", baseURL)
	exchReq.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err = client.Do(exchReq)
	if err != nil {
		t.Fatalf("auth exchange: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid exchange, got %d", resp.StatusCode)
	}
	assertStandardSecurityHeaders(t, resp, srv.Port())
	var authResp AuthExchangeResponse
	rawBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	decodeStrict(t, rawBody, &authResp)
	if !authResp.Authenticated || len(authResp.WSTicket) < 16 {
		t.Fatalf("unexpected auth exchange response: %+v", authResp)
	}

	// Verify Set-Cookie has HttpOnly and SameSite=Strict.
	var sidCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			sidCookie = c
		}
	}
	if sidCookie == nil || !sidCookie.HttpOnly || sidCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly SameSite=Strict zoorompt_sid cookie, got %+v", sidCookie)
	}

	// Authenticated cookie accesses /api/health cleanly.
	healthReq, _ := http.NewRequest(http.MethodGet, baseURL+"/api/health", nil)
	healthReq.AddCookie(sidCookie)
	resp, err = client.Do(healthReq)
	if err != nil {
		t.Fatalf("cookie health: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with session cookie, got %d", resp.StatusCode)
	}
	rawHealth, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var hResp HealthResponse
	decodeStrict(t, rawHealth, &hResp)
	if !hResp.OK || len(hResp.DoctorChecks) == 0 {
		t.Fatalf("unexpected health response: %+v", hResp)
	}

	// 3. Replay exact same #code -> 401 AUTH_CODE_INVALID.
	replayReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/exchange", bytes.NewBufferString(`{"code":"`+code1+`"}`))
	replayReq.Header.Set("Content-Type", "application/json")
	replayReq.Header.Set("Origin", baseURL)
	replayReq.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err = client.Do(replayReq)
	if err != nil {
		t.Fatalf("replay exchange: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on code replay, got %d", resp.StatusCode)
	}
	if code := readErrorCode(t, resp); code != CodeAuthCodeInvalid {
		t.Fatalf("expected AUTH_CODE_INVALID on replay, got %q", code)
	}
	resp.Body.Close()

	// 4. Expired #code (>30s TTL) -> 401 AUTH_CODE_INVALID.
	expCode := srv.NewBootstrapCode()
	clk.Advance(31 * time.Second)
	expReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/exchange", bytes.NewBufferString(`{"code":"`+expCode+`"}`))
	expReq.Header.Set("Content-Type", "application/json")
	expReq.Header.Set("Origin", baseURL)
	expReq.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err = client.Do(expReq)
	if err != nil {
		t.Fatalf("expired exchange: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on expired code, got %d", resp.StatusCode)
	}
	if code := readErrorCode(t, resp); code != CodeAuthCodeInvalid {
		t.Fatalf("expected AUTH_CODE_INVALID on expired code, got %q", code)
	}
	resp.Body.Close()

	// 5. Brute-force sliding window -> 429 RATE_LIMIT_EXCEEDED.
	// We already recorded 2 failures within the 60s window; 2 more reach limit=4, 5th returns 429.
	for i := 0; i < 2; i++ {
		badReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/exchange", bytes.NewBufferString(`{"code":"0000000000000000badcode"}`))
		badReq.Header.Set("Content-Type", "application/json")
		badReq.Header.Set("Origin", baseURL)
		badReq.Header.Set("Sec-Fetch-Site", "same-origin")
		resp, err = client.Do(badReq)
		if err != nil {
			t.Fatalf("bad exchange %d: %v", i, err)
		}
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 before rate limit hit (attempt %d), got %d", i, resp.StatusCode)
		}
		resp.Body.Close()
	}
	rlReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/exchange", bytes.NewBufferString(`{"code":"`+srv.NewBootstrapCode()+`"}`))
	rlReq.Header.Set("Content-Type", "application/json")
	rlReq.Header.Set("Origin", baseURL)
	rlReq.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err = client.Do(rlReq)
	if err != nil {
		t.Fatalf("rate-limited exchange: %v", err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 RATE_LIMIT_EXCEEDED, got %d", resp.StatusCode)
	}
	if code := readErrorCode(t, resp); code != CodeRateLimitExceeded {
		t.Fatalf("expected RATE_LIMIT_EXCEEDED, got %q", code)
	}
	resp.Body.Close()

	// Close cleans up session.json cleanly.
	if err := srv.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(sessPath); !os.IsNotExist(err) {
		t.Fatalf("expected session.json removed after Close, stat err=%v", err)
	}
}

// TestRT02_DNSRebindingCSRFFetchSiteZeroCORSAndWS4401 verifies RT-02 & M-10:
// - Bad Host (DNS rebinding) -> 403 FORBIDDEN_HOST
// - Foreign Origin -> 403 FORBIDDEN_ORIGIN
// - Cross-site Sec-Fetch-Site on GET & POST -> 403 FORBIDDEN_FETCH_SITE
// - Browser mutating POST missing Sec-Fetch-Site: same-origin -> 403 FORBIDDEN_FETCH_SITE
// - CLI/Electron Authorization: Bearer WITHOUT Sec-Fetch-Site -> allowed cleanly (M-10)
// - Zero CORS headers on every response
// - WebSocket unauthenticated connection closes with 4401 within 2s
// - WebSocket invalid/replayed ticket closes with 4401
// - Valid WS ticket receives unified auth_ok, streams live events, replays resume, and emits resync_required on overflow.
func TestRT02_DNSRebindingCSRFFetchSiteZeroCORSAndWS4401(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	srv, err := NewServer(Dependencies{
		Store:          st,
		Gate:           egress.NewGate(st, nil, nil),
		Secrets:        secrets.NewStore(secrets.NewMemoryKeychain(), ""),
		WSAuthDeadline: 350 * time.Millisecond, // fast deterministic check strictly < 2,000 ms
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, _, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close(context.Background())

	baseURL := "http://" + addr
	wsURL := "ws://" + addr + "/ws"
	client := &http.Client{Timeout: 5 * time.Second}
	sidCookie := &http.Cookie{Name: sessionCookieName, Value: srv.SessionToken()}

	// 1. DNS Rebinding: bad Host header -> 403 FORBIDDEN_HOST.
	for _, badHost := range []string{"evil.example:9999", "localhost:" + strings.Split(addr, ":")[1]} {
		req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/health", nil)
		req.Host = badHost
		req.Header.Set("Authorization", "Bearer "+srv.SessionToken())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("bad host %q: %v", badHost, err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for Host=%q, got %d", badHost, resp.StatusCode)
		}
		assertStandardSecurityHeaders(t, resp, srv.Port())
		if code := readErrorCode(t, resp); code != CodeForbiddenHost {
			t.Fatalf("expected FORBIDDEN_HOST for %q, got %q", badHost, code)
		}
		resp.Body.Close()
	}

	// 2. Foreign Origin -> 403 FORBIDDEN_ORIGIN.
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/health", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(sidCookie)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("foreign origin: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Origin, got %d", resp.StatusCode)
	}
	assertZeroCORSHeaders(t, resp)
	if code := readErrorCode(t, resp); code != CodeForbiddenOrigin {
		t.Fatalf("expected FORBIDDEN_ORIGIN, got %q", code)
	}
	resp.Body.Close()

	// 3. Cross-site Sec-Fetch-Site rejected on ALL methods (including GET).
	req, _ = http.NewRequest(http.MethodGet, baseURL+"/api/projects", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.AddCookie(sidCookie)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("cross-site GET: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site GET, got %d", resp.StatusCode)
	}
	if code := readErrorCode(t, resp); code != CodeForbiddenFetchSite {
		t.Fatalf("expected FORBIDDEN_FETCH_SITE on cross-site GET, got %q", code)
	}
	resp.Body.Close()

	// 4. Browser mutating POST with cookie lacking Sec-Fetch-Site: same-origin -> 403 FORBIDDEN_FETCH_SITE.
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/projects", bytes.NewBufferString(`{"name":"csrf","dataClass":"shareable"}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(sidCookie)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("missing fetch-site POST: %v", err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cookie POST without Sec-Fetch-Site, got %d", resp.StatusCode)
	}
	if code := readErrorCode(t, resp); code != CodeForbiddenFetchSite {
		t.Fatalf("expected FORBIDDEN_FETCH_SITE, got %q", code)
	}
	resp.Body.Close()

	// 5. CLI/Electron Bearer caller WITHOUT Sec-Fetch-Site -> 201 Created cleanly (M-10).
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/projects", bytes.NewBufferString(`{"name":"cli-project","dataClass":"shareable"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+srv.SessionToken())
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("Bearer POST: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 201 for Bearer POST without Sec-Fetch-Site, got %d: %s", resp.StatusCode, string(body))
	}
	assertStandardSecurityHeaders(t, resp, srv.Port())
	resp.Body.Close()

	// 6. WebSocket with foreign Origin rejected before upgrade (403).
	wsDialCtx, cancelDial := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelDial()
	_, wsResp, wsErr := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}},
	})
	if wsErr == nil || wsResp == nil || wsResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected WS foreign Origin rejection 403, got resp=%v err=%v", wsResp, wsErr)
	}

	// 7. WebSocket unauthenticated connection (never sends auth frame) closes with 4401 within 2s (RT-02).
	start := time.Now()
	unauthConn, _, err := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("dial unauth WS: %v", err)
	}
	_, _, readErr := unauthConn.Read(wsDialCtx)
	elapsed := time.Since(start)
	if elapsed >= 2*time.Second {
		t.Fatalf("expected unauth WS close within 2s, took %v", elapsed)
	}
	if status := websocket.CloseStatus(readErr); status != websocket.StatusCode(4401) {
		t.Fatalf("expected WS close status 4401 on auth timeout, got %d (err=%v)", status, readErr)
	}

	// 8. WebSocket bad ticket closes immediately with 4401.
	badConn, _, err := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("dial bad-ticket WS: %v", err)
	}
	_ = badConn.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"auth","ticket":"01JF9Z0000BADTICKET000000000000000"}`))
	_, _, readErr = badConn.Read(wsDialCtx)
	if status := websocket.CloseStatus(readErr); status != websocket.StatusCode(4401) {
		t.Fatalf("expected WS close status 4401 on invalid ticket, got %d (err=%v)", status, readErr)
	}

	// 9. Valid single-use ticket receives unified auth_ok, streams events, and rejects ticket replay (4401).
	ticketReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/auth/ws-ticket", bytes.NewBufferString(`{}`))
	ticketReq.Header.Set("Authorization", "Bearer "+srv.SessionToken())
	resp, err = client.Do(ticketReq)
	if err != nil {
		t.Fatalf("ws-ticket: %v", err)
	}
	var ticketResp WSTicketResponse
	rawTicket, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	decodeStrict(t, rawTicket, &ticketResp)

	conn, _, err := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("dial valid WS: %v", err)
	}
	if err := conn.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"auth","ticket":"`+ticketResp.WSTicket+`"}`)); err != nil {
		t.Fatalf("write auth frame: %v", err)
	}
	_, msgBytes, err := conn.Read(wsDialCtx)
	if err != nil {
		t.Fatalf("read auth_ok: %v", err)
	}
	var authOkEnv WSEventEnvelope
	decodeStrict(t, msgBytes, &authOkEnv)
	if authOkEnv.Type != "auth_ok" || authOkEnv.Seq != 0 || authOkEnv.At == "" {
		t.Fatalf("expected unified auth_ok envelope, got %+v", authOkEnv)
	}
	var authOkPayload WSAuthOkPayload
	decodeStrict(t, authOkEnv.Payload, &authOkPayload)
	if authOkPayload.SessionID == "" {
		t.Fatalf("auth_ok missing sessionId")
	}

	// Replaying the consumed wsTicket on a second connection MUST close 4401!
	replayWS, _, err := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("dial replay WS: %v", err)
	}
	_ = replayWS.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"auth","ticket":"`+ticketResp.WSTicket+`"}`))
	_, _, readErr = replayWS.Read(wsDialCtx)
	if status := websocket.CloseStatus(readErr); status != websocket.StatusCode(4401) {
		t.Fatalf("expected WS close 4401 on replayed ticket, got %d (err=%v)", status, readErr)
	}

	// Publish 2 events and verify live receipt + reconnect resume replay.
	srv.Hub().Publish("security.alert", WSSecurityAlertPayload{Code: "TEST_1", Message: "first", AuditSeq: 1})
	srv.Hub().Publish("security.alert", WSSecurityAlertPayload{Code: "TEST_2", Message: "second", AuditSeq: 2})
	_, ev1Raw, err := conn.Read(wsDialCtx)
	if err != nil {
		t.Fatalf("read live ev1: %v", err)
	}
	var ev1 WSEventEnvelope
	decodeStrict(t, ev1Raw, &ev1)
	if ev1.Type != "security.alert" || ev1.Seq != 1 {
		t.Fatalf("expected seq 1 alert, got %+v", ev1)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "reconnect_test")

	// Publish seq 3 while disconnected, reconnect with fresh ticket, send resume(lastSeq=1) -> expect seq 2 and seq 3.
	srv.Hub().Publish("security.alert", WSSecurityAlertPayload{Code: "TEST_3", Message: "third", AuditSeq: 3})

	ticket2, _ := srv.Hub().IssueTicket()
	conn2, _, err := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("dial resume WS: %v", err)
	}
	_ = conn2.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"auth","ticket":"`+ticket2+`"}`))
	_, _, _ = conn2.Read(wsDialCtx) // auth_ok
	_ = conn2.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"resume","lastSeq":1}`))

	var replayedSeqs []int64
	for i := 0; i < 2; i++ {
		_, b, err := conn2.Read(wsDialCtx)
		if err != nil {
			t.Fatalf("read replayed frame %d: %v", i, err)
		}
		var env WSEventEnvelope
		decodeStrict(t, b, &env)
		replayedSeqs = append(replayedSeqs, env.Seq)
	}
	if len(replayedSeqs) != 2 || replayedSeqs[0] != 2 || replayedSeqs[1] != 3 {
		t.Fatalf("expected replayed seqs [2 3], got %v", replayedSeqs)
	}
	_ = conn2.Close(websocket.StatusNormalClosure, "done")

	// Overflow 1,000-event ring buffer and verify resume(lastSeq=0) sends unified resync_required!
	for i := 0; i < 1005; i++ {
		srv.Hub().Publish("plugin.progress", WSPluginProgressPayload{
			PluginID: "p", Token: "t", Message: "tick",
		})
	}
	ticket3, _ := srv.Hub().IssueTicket()
	conn3, _, err := websocket.Dial(wsDialCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("dial overflow WS: %v", err)
	}
	defer conn3.Close(websocket.StatusNormalClosure, "done")
	_ = conn3.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"auth","ticket":"`+ticket3+`"}`))
	_, _, _ = conn3.Read(wsDialCtx) // auth_ok
	_ = conn3.Write(wsDialCtx, websocket.MessageText, []byte(`{"type":"resume","lastSeq":0}`))
	_, resyncRaw, err := conn3.Read(wsDialCtx)
	if err != nil {
		t.Fatalf("read resync_required: %v", err)
	}
	var resyncEnv WSEventEnvelope
	decodeStrict(t, resyncRaw, &resyncEnv)
	if resyncEnv.Type != "resync_required" {
		t.Fatalf("expected resync_required envelope, got %+v", resyncEnv)
	}
	var resyncPayload WSResyncRequiredPayload
	decodeStrict(t, resyncEnv.Payload, &resyncPayload)
	if resyncPayload.Reason != "ring_buffer_overflow" || resyncPayload.OldestAvailableSeq <= 1 || resyncPayload.LatestSeq < 1008 {
		t.Fatalf("unexpected resync_required payload: %+v", resyncPayload)
	}
}

// TestRT03_RawArtifactSandboxCSPAndStaticSPA verifies RT-03 & N-10:
// - Raw hostile XSS artifact (testdata/fixtures/security/xss_artifact.html) is served with
//   Content-Disposition: attachment AND Content-Security-Policy: sandbox; default-src 'none'.
// - Traversal & private/ paths are refused.
// - Embedded internal/webui GET / serves index.html with strict default-src 'self' CSP and zero CORS.
func TestRT03_RawArtifactSandboxCSPAndStaticSPA(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	// Seed a run with the golden hostile XSS HTML artifact.
	xssPath := filepath.Join("..", "..", "testdata", "fixtures", "security", "xss_artifact.html")
	xssBytes, err := os.ReadFile(xssPath)
	if err != nil {
		t.Fatalf("read xss_artifact.html: %v", err)
	}
	ctx := context.Background()
	proj, err := st.CreateProject(ctx, "sec-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	manifestBlob, _, _ := st.Blobs().Put([]byte("SKILL.md\t0644\t" + store.HashBytes([]byte("# skill")) + "\n"))
	verID := manifestBlob
	if err := st.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "file", ManifestBlob: manifestBlob}); err != nil {
		t.Fatalf("PutPromptVersion: %v", err)
	}
	envID := store.HashBytes([]byte("rt03-env"))
	if err := st.PutEnvironment(ctx, store.Environment{
		ID: envID, Runner: "fake", RunnerVersion: "1.0", Mode: "harness", AuthMode: "api_key", Model: "claude-sonnet-4-6", OS: "darwin",
	}); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}
	xssHash, _, err := st.Blobs().Put(xssBytes)
	if err != nil {
		t.Fatalf("Blobs.Put: %v", err)
	}
	runID, err := st.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind:              "exploratory",
			ProjectID:            proj.ID,
			VersionID:            verID,
			EnvironmentID:        envID,
			Status:               "passed",
			ContextCaptureStatus: "full",
			CostSource:           "reported",
		},
		Artifacts: []store.RunArtifact{
			{Kind: "file", Path: "xss_artifact.html", Blob: xssHash},
		},
	})
	if err != nil {
		t.Fatalf("CommitRunAtomic: %v", err)
	}

	srv, err := NewServer(Dependencies{
		Store:   st,
		Gate:    egress.NewGate(st, nil, nil),
		Secrets: secrets.NewStore(secrets.NewMemoryKeychain(), ""),
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, _, err := srv.Start(ctx)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close(ctx)

	baseURL := "http://" + addr
	client := &http.Client{Timeout: 5 * time.Second}

	// 1. Fetch raw hostile artifact -> MUST carry attachment + sandbox; default-src 'none' CSP!
	req, _ := http.NewRequest(http.MethodGet, baseURL+"/api/runs/"+runID+"/artifacts/raw?kind=file&path=xss_artifact.html", nil)
	req.Header.Set("Authorization", "Bearer "+srv.SessionToken())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("get raw artifact: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for raw artifact, got %d: %s", resp.StatusCode, string(body))
	}
	assertZeroCORSHeaders(t, resp)
	if got := resp.Header.Get("Content-Security-Policy"); got != "sandbox; default-src 'none'" {
		t.Fatalf("expected raw artifact CSP \"sandbox; default-src 'none'\", got %q", got)
	}
	if disp := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(disp, "attachment;") {
		t.Fatalf("expected Content-Disposition: attachment, got %q", disp)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff on raw artifact, got %q", got)
	}
	if !bytes.Equal(body, xssBytes) {
		t.Fatalf("raw artifact bytes mismatch")
	}

	// 2. Traversal and private/ paths MUST be rejected.
	for _, tc := range []struct {
		rel      string
		wantCode string
	}{
		{"../etc/passwd", CodeValidationError},
		{"/etc/passwd", CodeValidationError},
		{"private/secrets.txt", CodePrivatePathRefused},
		{"sub/Private/key.pem", CodePrivatePathRefused},
	} {
		badReq, _ := http.NewRequest(http.MethodGet, baseURL+"/api/runs/"+runID+"/artifacts/raw?kind=file&path="+tc.rel, nil)
		badReq.Header.Set("Authorization", "Bearer "+srv.SessionToken())
		badResp, err := client.Do(badReq)
		if err != nil {
			t.Fatalf("bad raw path %q: %v", tc.rel, err)
		}
		if badResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for %q, got %d", tc.rel, badResp.StatusCode)
		}
		if code := readErrorCode(t, badResp); code != tc.wantCode {
			t.Fatalf("for %q expected %q, got %q", tc.rel, tc.wantCode, code)
		}
		badResp.Body.Close()
	}

	// 3. Embedded internal/webui static SPA served at GET / with strict per-request nonce CSP and matching meta tag.
	spaResp, err := client.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	spaBody, _ := io.ReadAll(spaResp.Body)
	spaResp.Body.Close()
	if spaResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GET /, got %d", spaResp.StatusCode)
	}
	nonce1 := assertStandardSecurityHeaders(t, spaResp, srv.Port())
	if !strings.Contains(string(spaBody), "<html") && !strings.Contains(string(spaBody), "<!doctype html") && !strings.Contains(string(spaBody), "<!DOCTYPE html") {
		t.Fatalf("expected embedded HTML SPA at /, got %q", string(spaBody))
	}
	wantMeta1 := `<meta name="csp-nonce" content="` + nonce1 + `"`
	if !strings.Contains(string(spaBody), wantMeta1) {
		t.Fatalf("expected index.html to contain %s, got:\n%s", wantMeta1, string(spaBody))
	}

	// Second request MUST receive a distinct per-request cryptographic nonce matching its own meta tag.
	spaResp2, err := client.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET / (2nd): %v", err)
	}
	spaBody2, _ := io.ReadAll(spaResp2.Body)
	spaResp2.Body.Close()
	nonce2 := assertStandardSecurityHeaders(t, spaResp2, srv.Port())
	if nonce2 == nonce1 {
		t.Fatalf("expected distinct per-request CSP nonces across requests, got identical %q", nonce1)
	}
	wantMeta2 := `<meta name="csp-nonce" content="` + nonce2 + `"`
	if !strings.Contains(string(spaBody2), wantMeta2) {
		t.Fatalf("expected 2nd index.html to contain %s, got:\n%s", wantMeta2, string(spaBody2))
	}

	// Favicon asset served cleanly.
	favResp, err := client.Get(baseURL + "/favicon.svg")
	if err != nil {
		t.Fatalf("GET /favicon.svg: %v", err)
	}
	favResp.Body.Close()
	if favResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GET /favicon.svg, got %d", favResp.StatusCode)
	}
	assertStandardSecurityHeaders(t, favResp, srv.Port())
}

// TestStrictCSPPerRequestNonceAndMetaInjection exercises middleware + index.html nonce injection
// via httptest.ResponseRecorder (no TCP socket required, N-03 / N-10 / 05-api-contract.md §1).
func TestStrictCSPPerRequestNonceAndMetaInjection(t *testing.T) {
	memFS := fstest.MapFS{
		"index.html": &fstest.MapFile{
			Data: []byte("<!doctype html><html><head><title>zoorompt</title></head><body><div id=\"root\"></div></body></html>"),
		},
	}
	srv, err := NewServer(Dependencies{
		StaticFS: memFS,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.port = 43210
	srv.sessionTok = "test-session-token-0123456789abcdef"

	callIndex := func() (string, string) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43210/", nil)
		req.Host = "127.0.0.1:43210"
		rec := httptest.NewRecorder()
		srv.handler.ServeHTTP(rec, req)
		resp := rec.Result()
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		nonce := assertStandardSecurityHeaders(t, resp, 43210)
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nonce, string(bodyBytes)
	}

	n1, html1 := callIndex()
	n2, html2 := callIndex()
	if n1 == n2 {
		t.Fatalf("per-request CSP nonces must be distinct; both were %q", n1)
	}
	if !strings.Contains(html1, `<meta name="csp-nonce" content="`+n1+`" />`) {
		t.Fatalf("index.html #1 missing matching csp-nonce meta tag:\n%s", html1)
	}
	if !strings.Contains(html2, `<meta name="csp-nonce" content="`+n2+`" />`) {
		t.Fatalf("index.html #2 missing matching csp-nonce meta tag:\n%s", html2)
	}
}

// TestAppendOnlyZeroSQLUpdates verifies N-04 / D-18: internal/api contains zero SQL UPDATE statements.
func TestAppendOnlyZeroSQLUpdates(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		upper := strings.ToUpper(string(raw))
		if strings.Contains(upper, "UPDATE ") && strings.Contains(upper, " SET ") {
			t.Fatalf("SQL UPDATE detected in %s (violates N-04/D-18)", e.Name())
		}
	}
	// Ensure errors.Is sanity unused import check isn't needed.
	_ = errors.New
}

// TestBearerOnlyBootstrapCodeMinting verifies POST /api/auth/bootstrap-code strictly requires
// local Authorization: Bearer (from 0600 session.json) and rejects unauthenticated & cookie callers (D-18, RT-01).
func TestBearerOnlyBootstrapCodeMinting(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "")
	gate := egress.NewGate(st, nil, nil)
	srv, err := NewServer(Dependencies{
		Store:   st,
		Gate:    gate,
		Secrets: sec,
		DataDir: dataDir,
		CodeTTL: 30 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx := context.Background()
	addr, bootstrapURL, err := srv.Start(ctx)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		_ = srv.Close(context.Background())
	}()
	baseURL := "http://" + addr
	code := extractBootstrapCode(t, bootstrapURL)

	// 1. Unauthenticated caller -> 401 AUTH_REQUIRED.
	reqUnauth, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/bootstrap-code", http.NoBody)
	reqUnauth.Header.Set("Sec-Fetch-Site", "same-origin")
	respUnauth, err := http.DefaultClient.Do(reqUnauth)
	if err != nil {
		t.Fatalf("unauth mint request: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth mint status = %d, want 401", respUnauth.StatusCode)
	}

	// 2. Exchange initial code for HttpOnly cookie, then attempt to mint with cookie -> 403 FORBIDDEN.
	exBody := strings.NewReader(`{"code":"` + code + `"}`)
	reqEx, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/exchange", exBody)
	reqEx.Header.Set("Content-Type", "application/json")
	reqEx.Header.Set("Origin", baseURL)
	reqEx.Header.Set("Sec-Fetch-Site", "same-origin")
	respEx, err := http.DefaultClient.Do(reqEx)
	if err != nil {
		t.Fatalf("exchange initial code: %v", err)
	}
	cookies := respEx.Cookies()
	_ = respEx.Body.Close()
	if respEx.StatusCode != http.StatusOK || len(cookies) == 0 {
		t.Fatalf("expected 200 + session cookie on exchange, got %d cookies=%d", respEx.StatusCode, len(cookies))
	}

	reqCookie, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/bootstrap-code", http.NoBody)
	reqCookie.Header.Set("Origin", baseURL)
	reqCookie.Header.Set("Sec-Fetch-Site", "same-origin")
	for _, c := range cookies {
		reqCookie.AddCookie(c)
	}
	respCookie, err := http.DefaultClient.Do(reqCookie)
	if err != nil {
		t.Fatalf("cookie mint request: %v", err)
	}
	_ = respCookie.Body.Close()
	if respCookie.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie mint status = %d, want 403 (only local Bearer may mint codes)", respCookie.StatusCode)
	}

	// 3. Valid Bearer token from 0600 session.json -> 200 + fresh single-use code that exchanges cleanly.
	reqBearer, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/bootstrap-code", http.NoBody)
	reqBearer.Header.Set("Authorization", "Bearer "+srv.SessionToken())
	respBearer, err := http.DefaultClient.Do(reqBearer)
	if err != nil {
		t.Fatalf("bearer mint request: %v", err)
	}
	defer respBearer.Body.Close()
	if respBearer.StatusCode != http.StatusOK {
		t.Fatalf("bearer mint status = %d, want 200", respBearer.StatusCode)
	}
	var minted struct {
		BootstrapURL     string `json:"bootstrapUrl"`
		Code             string `json:"code"`
		ExpiresInSeconds int    `json:"expiresInSeconds"`
	}
	if err := json.NewDecoder(respBearer.Body).Decode(&minted); err != nil {
		t.Fatalf("decode minted code: %v", err)
	}
	if !strings.HasPrefix(minted.BootstrapURL, baseURL+"/#code=") || len(minted.Code) < 32 || minted.ExpiresInSeconds <= 0 {
		t.Fatalf("unexpected minted payload: %+v", minted)
	}

	// Freshly minted code exchanges once and fails on replay.
	reqEx2, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/exchange", strings.NewReader(`{"code":"`+minted.Code+`"}`))
	reqEx2.Header.Set("Content-Type", "application/json")
	reqEx2.Header.Set("Origin", baseURL)
	reqEx2.Header.Set("Sec-Fetch-Site", "same-origin")
	respEx2, err := http.DefaultClient.Do(reqEx2)
	if err != nil {
		t.Fatalf("exchange minted code: %v", err)
	}
	_ = respEx2.Body.Close()
	if respEx2.StatusCode != http.StatusOK {
		t.Fatalf("minted code exchange status = %d, want 200", respEx2.StatusCode)
	}

	reqReplay, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/auth/exchange", strings.NewReader(`{"code":"`+minted.Code+`"}`))
	reqReplay.Header.Set("Content-Type", "application/json")
	reqReplay.Header.Set("Origin", baseURL)
	reqReplay.Header.Set("Sec-Fetch-Site", "same-origin")
	respReplay, err := http.DefaultClient.Do(reqReplay)
	if err != nil {
		t.Fatalf("replay minted code: %v", err)
	}
	_ = respReplay.Body.Close()
	if respReplay.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed minted code status = %d, want 401", respReplay.StatusCode)
	}
}

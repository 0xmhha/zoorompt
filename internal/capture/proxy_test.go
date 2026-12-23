package capture

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

func setupCaptureTestEnv(t *testing.T, allowTestUpstream bool) (*Proxy, *store.Store, *secrets.Store, string) {
	t.Helper()
	blobDir := filepath.Join(t.TempDir(), "blobs")
	st, err := store.OpenMemory(blobDir)
	if err != nil {
		t.Fatalf("store.OpenMemory: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	gate := egress.NewGate(st, nil, nil)
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "")

	p, err := NewProxy(st, gate, sec, allowTestUpstream)
	if err != nil {
		t.Fatalf("NewProxy: %v", err)
	}
	addr, err := p.Start()
	if err != nil {
		t.Fatalf("Proxy.Start: %v", err)
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("proxy must bind strictly to 127.0.0.1:*, got %q", addr)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = p.Close(ctx)
	})
	return p, st, sec, blobDir
}

func assertNoSecretBytesInStorage(t *testing.T, st *store.Store, blobDir string, turns []store.RunContextTurn, forbidden []string) {
	t.Helper()

	// 1. Scan every CAS blob file on disk.
	err := filepath.WalkDir(blobDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		lower := strings.ToLower(string(data))
		for _, secret := range forbidden {
			if secret == "" {
				continue
			}
			if strings.Contains(lower, strings.ToLower(secret)) {
				t.Errorf("forbidden secret/header %q leaked into CAS blob %s", secret, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk blobDir: %v", err)
	}

	// 2. Scan every audit row in SQLite.
	audits, err := st.QueryAudit(context.Background(), 1000)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	auditJSON, _ := json.Marshal(audits)
	lowerAudit := strings.ToLower(string(auditJSON))
	for _, secret := range forbidden {
		if secret == "" {
			continue
		}
		if strings.Contains(lowerAudit, strings.ToLower(secret)) {
			t.Errorf("forbidden secret/header %q leaked into audit table: %s", secret, string(auditJSON))
		}
	}

	// 3. Scan every staged RunContextTurn.
	turnsJSON, _ := json.Marshal(turns)
	lowerTurns := strings.ToLower(string(turnsJSON))
	for _, secret := range forbidden {
		if secret == "" {
			continue
		}
		if strings.Contains(lowerTurns, strings.ToLower(secret)) {
			t.Errorf("forbidden secret/header %q leaked into RunContextTurn: %s", secret, string(turnsJSON))
		}
	}
}

func TestGenerateDummyAPIKeyDoesNotTriggerINF15(t *testing.T) {
	ant1 := GenerateDummyAPIKey(ProviderAnthropic)
	ant2 := GenerateDummyAPIKey(ProviderAnthropic)
	oai1 := GenerateDummyAPIKey(ProviderOpenAI)

	if !strings.HasPrefix(ant1, "sk-ant-zoorompt-dummy-") {
		t.Fatalf("unexpected anthropic dummy prefix: %q", ant1)
	}
	if ant1 == ant2 {
		t.Fatalf("dummy keys must be random per run")
	}
	if !strings.HasPrefix(oai1, "sk-zoorompt-dummy-") {
		t.Fatalf("unexpected openai dummy prefix: %q", oai1)
	}
	if findings := egress.ScanSecrets([]byte(ant1)); len(findings) != 0 {
		t.Fatalf("anthropic dummy key triggered INF-15 secret scan: %+v", findings)
	}
	if findings := egress.ScanSecrets([]byte(oai1)); len(findings) != 0 {
		t.Fatalf("openai dummy key triggered INF-15 secret scan: %+v", findings)
	}
	// Sanity check: a real key format MUST still trigger INF-15.
	liveSample := "sk-ant-api" + "03-1234567890abcdef1234567890"
	if findings := egress.ScanSecrets([]byte(liveSample)); len(findings) == 0 {
		t.Fatalf("expected live anthropic key to trigger INF-15")
	}
}

func TestProxyBindsStrictlyIPv4LoopbackAndValidatesUpstreamAllowlist(t *testing.T) {
	t.Run("production_allowlist_blocks_loopback_and_arbitrary_hosts", func(t *testing.T) {
		p, _, _, _ := setupCaptureTestEnv(t, false)
		if !strings.HasPrefix(p.Addr(), "127.0.0.1:") {
			t.Fatalf("expected 127.0.0.1 binding, got %q", p.Addr())
		}

		// Valid production hosts succeed.
		urlAnt, err := p.RegisterRun(RunProxyRegistration{
			RunID:           "run-prod-ant",
			Provider:        ProviderAnthropic,
			UpstreamBaseURL: AnthropicUpstreamBaseURL,
			AuthMode:        AuthModeAPIKey,
			DataClass:       store.ClassShareable,
		})
		if err != nil {
			t.Fatalf("RegisterRun anthropic prod failed: %v", err)
		}
		if !strings.HasPrefix(urlAnt, "http://127.0.0.1:") {
			t.Fatalf("unexpected proxy baseURL: %q", urlAnt)
		}

		if _, err := p.RegisterRun(RunProxyRegistration{
			RunID:           "run-prod-oai",
			Provider:        ProviderOpenAI,
			UpstreamBaseURL: OpenAIUpstreamBaseURL,
			AuthMode:        AuthModeAPIKey,
			DataClass:       store.ClassLocalOnly,
		}); err != nil {
			t.Fatalf("RegisterRun openai prod failed: %v", err)
		}

		// Invalid/non-allowlisted upstreams MUST be rejected.
		badCases := []struct {
			name     string
			provider string
			upstream string
		}{
			{"loopback_disallowed_in_prod", ProviderAnthropic, "http://127.0.0.1:8080"},
			{"arbitrary_host", ProviderAnthropic, "https://evil.example"},
			{"http_not_https", ProviderAnthropic, "http://api.anthropic.com"},
			{"cross_provider_host", ProviderAnthropic, "https://api.openai.com"},
			{"userinfo_smuggle", ProviderAnthropic, "https://api.anthropic.com@evil.example"},
			{"path_suffix", ProviderAnthropic, "https://api.anthropic.com/v1"},
			{"query_smuggle", ProviderOpenAI, "https://api.openai.com?x=1"},
		}
		for _, tc := range badCases {
			_, err := p.RegisterRun(RunProxyRegistration{
				RunID:           "bad-" + tc.name,
				Provider:        tc.provider,
				UpstreamBaseURL: tc.upstream,
				AuthMode:        AuthModeAPIKey,
				DataClass:       store.ClassShareable,
			})
			if err == nil {
				t.Errorf("%s: expected error for upstream %q, got nil", tc.name, tc.upstream)
			}
		}
	})

	t.Run("test_mode_only_allows_127_0_0_1_loopback", func(t *testing.T) {
		p, _, _, _ := setupCaptureTestEnv(t, true)
		for _, bad := range []string{"http://0.0.0.0:8080", "http://localhost:8080", "https://evil.example", "http://127.0.0.1"} {
			if _, err := p.RegisterRun(RunProxyRegistration{
				RunID:           "bad-" + bad,
				Provider:        ProviderAnthropic,
				UpstreamBaseURL: bad,
				AuthMode:        AuthModeAPIKey,
				DataClass:       store.ClassShareable,
			}); err == nil {
				t.Errorf("expected rejection for %q in allowTestUpstream mode", bad)
			}
		}
	})
}

func TestRT05_WrongSecretPathTraversalDisallowedEndpointsAndRedirectRefusal(t *testing.T) {
	p, st, sec, blobDir := setupCaptureTestEnv(t, true)
	ctx := context.Background()
	if err := sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte("sk-ant-api"+"03-TESTKEY000000000000000001"))); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}

	var redirectTargetHits atomic.Int64
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectTargetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()

	var upstreamHits atomic.Int64
	var returnRedirect atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if returnRedirect.Load() {
			http.Redirect(w, r, redirectTarget.URL+"/steal", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","usage":{"input_tokens":10,"output_tokens":5}}`))
	}))
	defer upstream.Close()

	antSecret, err := GenerateRunSecret()
	if err != nil {
		t.Fatalf("GenerateRunSecret: %v", err)
	}
	antBase, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-rt05-ant",
		Secret:          antSecret,
		Provider:        ProviderAnthropic,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKey,
		APIKeySlot:      secrets.AnthropicAPIKey,
		DataClass:       store.ClassLocalOnly,
	})
	if err != nil {
		t.Fatalf("RegisterRun ant: %v", err)
	}

	oaiBase, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-rt05-oai",
		Provider:        ProviderOpenAI,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeOAuth,
		DataClass:       store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("RegisterRun oai: %v", err)
	}

	countAudits := func() int {
		rows, err := st.QueryAudit(ctx, 500)
		if err != nil {
			t.Fatalf("QueryAudit: %v", err)
		}
		return len(rows)
	}

	// (a) Wrong secret -> 403 + audit + upstream NEVER dialed.
	before := countAudits()
	resp, err := http.Post("http://"+p.Addr()+"/wrong-secret-token/v1/messages", "application/json", strings.NewReader(`{"messages":[]}`))
	if err != nil {
		t.Fatalf("wrong secret POST: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong secret status = %d, want 403", resp.StatusCode)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("upstream was dialed on wrong secret!")
	}
	if countAudits() <= before {
		t.Fatalf("expected audit row logged for wrong secret")
	}

	// (b) Raw TCP path traversal attacks -> 403 + audit + upstream NEVER dialed.
	traversalPaths := []string{
		"/" + antSecret + "/../admin",
		"/" + antSecret + "/%2e%2e/admin",
		"/" + antSecret + "//v1/messages",
		"/" + antSecret + "/v1/../v1/messages",
		"/" + antSecret + "/v1/messages%2f..%2fadmin",
	}
	for _, rawTarget := range traversalPaths {
		before = countAudits()
		status := sendRawHTTPStatus(t, p.Addr(), "POST", rawTarget, `{"messages":[]}`)
		if status != http.StatusForbidden {
			t.Errorf("raw path %q returned %d, want 403", rawTarget, status)
		}
		if upstreamHits.Load() != 0 {
			t.Fatalf("upstream was dialed on path traversal %q!", rawTarget)
		}
		if countAudits() <= before {
			t.Errorf("expected audit row logged for traversal %q", rawTarget)
		}
	}

	// (c) Disallowed provider (method, path) -> 403 + audit + upstream NEVER dialed.
	disallowed := []struct {
		method string
		url    string
	}{
		{http.MethodGet, antBase + "/v1/files"},
		{http.MethodDelete, antBase + "/v1/messages"},
		{http.MethodPost, antBase + "/v1/chat/completions"},
		{http.MethodPost, oaiBase + "/v1/messages"},
		{http.MethodGet, oaiBase + "/v1/models"},
	}
	for _, d := range disallowed {
		before = countAudits()
		req, _ := http.NewRequest(d.method, d.url, strings.NewReader(`{"messages":[]}`))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("disallowed %s %s: %v", d.method, d.url, err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusForbidden {
			t.Errorf("disallowed %s %s status = %d, want 403", d.method, d.url, r.StatusCode)
		}
		if upstreamHits.Load() != 0 {
			t.Fatalf("upstream was dialed on disallowed endpoint %s %s!", d.method, d.url)
		}
		if countAudits() <= before {
			t.Errorf("expected audit row logged for disallowed %s %s", d.method, d.url)
		}
	}

	// (d) Request body exceeding 16 MiB -> 413 + upstream NEVER dialed.
	oversized := bytes.Repeat([]byte("a"), int(MaxRequestBodyBytes)+1024)
	r413, err := http.Post(antBase+"/v1/messages", "application/json", bytes.NewReader(oversized))
	if err != nil {
		t.Fatalf("oversized POST: %v", err)
	}
	_ = r413.Body.Close()
	if r413.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized status = %d, want 413", r413.StatusCode)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("upstream was dialed on oversized body!")
	}

	// (e) INF-15: Live API key accidentally pasted in prompt body -> 403 SECRET_DETECTED + audit + NEVER dialed or stored in CAS.
	liveLeakInBody := "sk-ant-api" + "03-ACCIDENTALLYPASTEDLIVEKEY999999999"
	before = countAudits()
	rLeak, err := http.Post(antBase+"/v1/messages", "application/json",
		strings.NewReader(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"my key is `+liveLeakInBody+`"}]}`))
	if err != nil {
		t.Fatalf("INF-15 POST: %v", err)
	}
	leakRespBody, _ := io.ReadAll(rLeak.Body)
	_ = rLeak.Body.Close()
	if rLeak.StatusCode != http.StatusForbidden {
		t.Fatalf("INF-15 status = %d, want 403 (body=%s)", rLeak.StatusCode, string(leakRespBody))
	}
	if !strings.Contains(string(leakRespBody), egress.CodeSecretDetected) {
		t.Fatalf("expected SECRET_DETECTED error code, got %s", string(leakRespBody))
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("upstream was dialed despite INF-15 secret detection!")
	}
	if countAudits() <= before {
		t.Fatalf("expected INF-15 audit entry")
	}
	// Verify live secret was NEVER persisted to CAS or audit.
	assertNoSecretBytesInStorage(t, st, blobDir, nil, []string{liveLeakInBody, antSecret})

	// (f) Upstream 302 redirect MUST be refused (never follow Location to external host).
	returnRedirect.Store(true)
	before = countAudits()
	r302, err := http.Post(antBase+"/v1/messages", "application/json",
		strings.NewReader(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatalf("redirect test POST: %v", err)
	}
	_ = r302.Body.Close()
	if r302.StatusCode != http.StatusBadGateway {
		t.Fatalf("upstream 302 status = %d, want 502", r302.StatusCode)
	}
	if redirectTargetHits.Load() != 0 {
		t.Fatalf("capture proxy followed 302 redirect to external target!")
	}
	if countAudits() <= before+1 {
		// Expect both allow attempt AND deny redirect_refused audit rows.
		t.Fatalf("expected redirect refusal audit row, audits before=%d after=%d", before, countAudits())
	}
}

func sendRawHTTPStatus(t *testing.T, addr, method, rawTarget, body string) int {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("net.Dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	rawReq := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		method, rawTarget, addr, len(body), body)
	if _, err := io.WriteString(conn, rawReq); err != nil {
		t.Fatalf("write raw request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read raw response for %q: %v", rawTarget, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestD18_OutboundKeychainInjectionZeroHeaderLeakAndSSEProgressiveStreaming(t *testing.T) {
	p, st, sec, blobDir := setupCaptureTestEnv(t, true)
	ctx := context.Background()

	realAnthropicKey := "sk-ant-api" + "03-REALKEYCHAINVALUE1234567890ABCD"
	dummyKey := GenerateDummyAPIKey(ProviderAnthropic)
	incomingAuth := "Bearer incoming-oauth-should-be-stripped-in-apikey-mode"
	incomingCookie := "client_sid=secret_client_cookie_999"
	upstreamSetCookie := "upstream_sid=secret_upstream_cookie_888"

	if err := sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte(realAnthropicKey))); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}

	// Channels proving chunk 1 arrives at the HTTP client BEFORE upstream even sends chunk 2!
	chunk1ReceivedByClient := make(chan struct{})
	var upstreamSawKey, upstreamSawAuth, upstreamSawCookie, upstreamSawBeta string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamSawKey = r.Header.Get("x-api-key")
		upstreamSawAuth = r.Header.Get("Authorization")
		upstreamSawCookie = r.Header.Get("Cookie")
		upstreamSawBeta = r.URL.Query().Get("beta")

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Set-Cookie", upstreamSetCookie)
		w.WriteHeader(http.StatusOK)

		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("upstream ResponseWriter does not implement Flusher")
			return
		}

		// Chunk 1: message_start with cache read/creation usage + first text delta.
		_, _ = io.WriteString(w, "event: message_start\n"+
			"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_sse_1\",\"usage\":{\"input_tokens\":120,\"cache_creation_input_tokens\":30,\"cache_read_input_tokens\":1400,\"output_tokens\":1}}}\n\n"+
			"event: content_block_delta\n"+
			"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"CHUNK_ONE\"}}\n\n")
		flusher.Flush()

		// Block until client proves it ALREADY received CHUNK_ONE!
		select {
		case <-chunk1ReceivedByClient:
		case <-time.After(5 * time.Second):
			t.Errorf("timed out waiting for progressive SSE chunk 1 delivery (proxy buffered response!)")
			return
		}

		// Chunk 2: final delta + message_delta usage + message_stop.
		_, _ = io.WriteString(w, "event: content_block_delta\n"+
			"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"CHUNK_TWO\"}}\n\n"+
			"event: message_delta\n"+
			"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":42}}\n\n"+
			"event: message_stop\n"+
			"data: {\"type\":\"message_stop\"}\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	var sinkTurns []store.RunContextTurn
	var sinkMu sync.Mutex

	runSecret, err := GenerateRunSecret()
	if err != nil {
		t.Fatalf("GenerateRunSecret: %v", err)
	}
	baseURL, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-sse-d18",
		Secret:          runSecret,
		Provider:        ProviderAnthropic,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKey,
		APIKeySlot:      secrets.AnthropicAPIKey,
		DataClass:       store.ClassLocalOnly,
		ExcludedPrivate: []string{"private/compensation.csv"},
		Sink: func(turn store.RunContextTurn) {
			sinkMu.Lock()
			sinkTurns = append(sinkTurns, turn)
			sinkMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("RegisterRun: %v", err)
	}

	reqBody, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "context", "sample_messages_request.json"))
	if err != nil {
		t.Fatalf("read golden request fixture: %v", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/messages?beta=true", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", dummyKey)
	req.Header.Set("Authorization", incomingAuth)
	req.Header.Set("Cookie", incomingCookie)
	req.Header.Set("Anthropic-Version", "2023-06-01")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST through proxy: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 200 (body=%s)", resp.StatusCode, string(b))
	}
	if sc := resp.Header.Get("Set-Cookie"); sc != "" {
		t.Fatalf("Set-Cookie header was not stripped from response: %q", sc)
	}

	// Read progressively line-by-line until CHUNK_ONE arrives, then unblock upstream chunk 2!
	reader := bufio.NewReader(resp.Body)
	var fullSSE strings.Builder
	unblocked := false
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			fullSSE.WriteString(line)
			if !unblocked && strings.Contains(line, "CHUNK_ONE") {
				unblocked = true
				close(chunk1ReceivedByClient)
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			t.Fatalf("reading SSE stream: %v", readErr)
		}
	}
	if !unblocked {
		t.Fatalf("never observed CHUNK_ONE in streamed SSE output: %s", fullSSE.String())
	}
	if !strings.Contains(fullSSE.String(), "CHUNK_TWO") {
		t.Fatalf("never observed CHUNK_TWO in streamed SSE output: %s", fullSSE.String())
	}

	// Verify D-18 outbound key injection at mock upstream.
	if upstreamSawKey != realAnthropicKey {
		t.Fatalf("upstream x-api-key = %q, want real Keychain key", upstreamSawKey)
	}
	if upstreamSawAuth != "" {
		t.Fatalf("upstream unexpectedly saw Authorization header in api_key mode: %q", upstreamSawAuth)
	}
	if upstreamSawCookie != "" {
		t.Fatalf("upstream unexpectedly saw Cookie header: %q", upstreamSawCookie)
	}
	if upstreamSawBeta != "true" {
		t.Fatalf("expected beta=true query param preserved, got %q", upstreamSawBeta)
	}

	// Give the server handler a brief moment to complete Sink/staging right after EOF.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		sinkMu.Lock()
		n := len(sinkTurns)
		sinkMu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	turns, sysHash, toolsHash := p.UnregisterRun("run-sse-d18")
	if len(turns) != 1 {
		t.Fatalf("expected 1 staged RunContextTurn, got %d", len(turns))
	}
	sinkMu.Lock()
	if len(sinkTurns) != 1 {
		t.Fatalf("expected 1 Sink callback, got %d", len(sinkTurns))
	}
	sinkMu.Unlock()

	turn := turns[0]
	if turn.TurnSeq != 1 {
		t.Errorf("TurnSeq = %d, want 1", turn.TurnSeq)
	}
	if turn.TokensIn != 1550 || turn.TokensCached != 1400 || turn.TokensOut != 42 {
		t.Errorf("parsed SSE usage = (in=%d, cached=%d, out=%d), want (1550, 1400, 42)",
			turn.TokensIn, turn.TokensCached, turn.TokensOut)
	}
	if err := store.ValidateHash(sysHash); err != nil {
		t.Errorf("invalid sysHash %q: %v", sysHash, err)
	}
	if err := store.ValidateHash(toolsHash); err != nil {
		t.Errorf("invalid toolsHash %q: %v", toolsHash, err)
	}
	if !st.Blobs().Exists(sysHash) || !st.Blobs().Exists(toolsHash) || !st.Blobs().Exists(turn.MessagesBlob) {
		t.Fatalf("expected system, tools, and messages blobs to exist in CAS")
	}

	var parsedSegs []ContextSegment
	if err := json.Unmarshal([]byte(turn.SegmentsJSON), &parsedSegs); err != nil {
		t.Fatalf("unmarshal turn.SegmentsJSON: %v", err)
	}
	// 7 golden segments + 1 excluded_private segment.
	if len(parsedSegs) != 8 {
		t.Fatalf("expected 8 segments (7 golden + 1 excluded_private), got %d: %+v", len(parsedSegs), parsedSegs)
	}
	last := parsedSegs[len(parsedSegs)-1]
	if last.Kind != SegmentExcludedPrivate || last.SourcePath != "private/compensation.csv" || last.Bytes != 0 || last.EstTokens != 0 {
		t.Errorf("unexpected excluded_private segment: %+v", last)
	}

	// RT-05 & N-08: Verify ZERO real key, dummy key, run secret, or auth/cookie headers appear anywhere in CAS/DB/turns!
	assertNoSecretBytesInStorage(t, st, blobDir, turns, []string{
		realAnthropicKey,
		dummyKey,
		runSecret,
		incomingAuth,
		"secret_client_cookie_999",
		"secret_upstream_cookie_888",
		"x-api-key",
		"authorization",
		"cookie",
	})

	// After UnregisterRun, reusing the old secret MUST return 403!
	rAfter, err := http.Post(baseURL+"/v1/messages", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatalf("post after unregister: %v", err)
	}
	_ = rAfter.Body.Close()
	if rAfter.StatusCode != http.StatusForbidden {
		t.Fatalf("status after UnregisterRun = %d, want 403", rAfter.StatusCode)
	}
}

func TestOpenAIKeychainInjectionAndResponsesEndpoint(t *testing.T) {
	p, st, sec, blobDir := setupCaptureTestEnv(t, true)
	ctx := context.Background()

	realOpenAIKey := "sk-proj-" + "TESTOPENAIREALKEY1234567890ABCDEF"
	dummyOAI := GenerateDummyAPIKey(ProviderOpenAI)
	if err := sec.Set(ctx, secrets.OpenAIAPIKey, secrets.NewValue([]byte(realOpenAIKey))); err != nil {
		t.Fatalf("sec.Set openai: %v", err)
	}

	var seenAuths []string
	var mu sync.Mutex
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenAuths = append(seenAuths, r.Header.Get("Authorization"))
		mu.Unlock()

		switch r.URL.Path {
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"chatcmpl-1",
				"usage":{"prompt_tokens":320,"completion_tokens":45,"prompt_tokens_details":{"cached_tokens":128}}
			}`))
		case "/v1/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			_, _ = io.WriteString(w, "event: response.completed\n"+
				"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":500,\"input_tokens_details\":{\"cached_tokens\":250},\"output_tokens\":77}}}\n\n")
			flusher.Flush()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	baseURL, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-openai-multi",
		Provider:        ProviderOpenAI,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKey,
		DataClass:       store.ClassRedacted,
	})
	if err != nil {
		t.Fatalf("RegisterRun openai: %v", err)
	}

	// Turn 1: /v1/chat/completions (non-streaming JSON).
	req1, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/chat/completions",
		strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"system","content":"Be concise"},{"role":"user","content":"Hi"}]}`))
	req1.Header.Set("Authorization", "Bearer "+dummyOAI)
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatalf("chat completions POST: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp1.Body)
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("chat completions status = %d, want 200", resp1.StatusCode)
	}

	// Turn 2: /v1/responses (SSE).
	req2, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/responses",
		strings.NewReader(`{"model":"gpt-4.1","instructions":"Be strict","input":"Generate table"}`))
	req2.Header.Set("Authorization", "Bearer "+dummyOAI)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("responses POST: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("responses status = %d, want 200", resp2.StatusCode)
	}

	turns, sysHash, _ := p.UnregisterRun("run-openai-multi")
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d", len(turns))
	}
	if turns[0].TurnSeq != 1 || turns[0].TokensIn != 320 || turns[0].TokensCached != 128 || turns[0].TokensOut != 45 {
		t.Errorf("turn 1 unexpected: %+v", turns[0])
	}
	if turns[1].TurnSeq != 2 || turns[1].TokensIn != 500 || turns[1].TokensCached != 250 || turns[1].TokensOut != 77 {
		t.Errorf("turn 2 unexpected: %+v", turns[1])
	}
	if sysHash == "" {
		t.Errorf("expected non-empty sysHash")
	}

	mu.Lock()
	for i, auth := range seenAuths {
		if auth != "Bearer "+realOpenAIKey {
			t.Errorf("upstream call %d Authorization = %q, want Bearer <realOpenAIKey>", i, auth)
		}
	}
	mu.Unlock()

	assertNoSecretBytesInStorage(t, st, blobDir, turns, []string{realOpenAIKey, dummyOAI})
}

func TestOAuthAndAPIKeyHelperModes(t *testing.T) {
	p, st, sec, blobDir := setupCaptureTestEnv(t, true)
	ctx := context.Background()

	keychainKey := "sk-ant-api" + "03-HELPERKEYCHAINSECRET1234567890"
	if err := sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte(keychainKey))); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}

	var gotAuth, gotAPIKey string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_ok","usage":{"input_tokens":50,"output_tokens":10}}`))
	}))
	defer upstream.Close()

	// 1. OAuth mode: Authorization forwarded untouched, never persisted.
	oauthToken := "Bearer oauth-live-session-token-never-persist-987654"
	oauthBase, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-oauth",
		Provider:        ProviderAnthropic,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeOAuth,
		DataClass:       store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("RegisterRun oauth: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, oauthBase+"/v1/messages",
		strings.NewReader(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"oauth hello"}]}`))
	req.Header.Set("Authorization", oauthToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("oauth POST: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || gotAuth != oauthToken || gotAPIKey != "" {
		t.Fatalf("oauth forwarding mismatch: status=%d gotAuth=%q gotAPIKey=%q", resp.StatusCode, gotAuth, gotAPIKey)
	}
	oauthTurns, _, _ := p.UnregisterRun("run-oauth")

	// 2. api_key_helper mode WITH Keychain slot configured: injects real Keychain key outbound.
	helperBase, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-helper-slot",
		Provider:        ProviderAnthropic,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKeyHelper,
		APIKeySlot:      secrets.AnthropicAPIKey,
		DataClass:       store.ClassLocalOnly,
	})
	if err != nil {
		t.Fatalf("RegisterRun api_key_helper: %v", err)
	}
	req2, _ := http.NewRequest(http.MethodPost, helperBase+"/v1/messages",
		strings.NewReader(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"helper hello"}]}`))
	req2.Header.Set("x-api-key", GenerateDummyAPIKey(ProviderAnthropic))
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("helper POST: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || gotAPIKey != keychainKey {
		t.Fatalf("helper slot injection mismatch: status=%d gotAPIKey=%q", resp2.StatusCode, gotAPIKey)
	}
	helperTurns, _, _ := p.UnregisterRun("run-helper-slot")

	// 3. api_key_helper mode WITHOUT Keychain slot: forwards helper-supplied key untouched, never persists.
	helperDirectKey := "helper-provided-ephemeral-token-never-persist-123"
	helperDirectBase, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-helper-direct",
		Provider:        ProviderAnthropic,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKeyHelper,
		DataClass:       store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("RegisterRun api_key_helper direct: %v", err)
	}
	req3, _ := http.NewRequest(http.MethodPost, helperDirectBase+"/v1/messages",
		strings.NewReader(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"helper direct"}]}`))
	req3.Header.Set("x-api-key", helperDirectKey)
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatalf("helper direct POST: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp3.Body)
	_ = resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK || gotAPIKey != helperDirectKey {
		t.Fatalf("helper direct mismatch: status=%d gotAPIKey=%q", resp3.StatusCode, gotAPIKey)
	}
	helperDirectTurns, _, _ := p.UnregisterRun("run-helper-direct")

	// 4. api_key mode when Keychain slot is missing -> 502 (never crashes, never dials upstream).
	missingBase, err := p.RegisterRun(RunProxyRegistration{
		RunID:           "run-missing-key",
		Provider:        ProviderOpenAI,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKey,
		APIKeySlot:      secrets.OpenAIAPIKey, // not populated in sec
		DataClass:       store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("RegisterRun missing key: %v", err)
	}
	resp4, err := http.Post(missingBase+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("missing key POST: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp4.Body)
	_ = resp4.Body.Close()
	if resp4.StatusCode != http.StatusBadGateway {
		t.Fatalf("missing key status = %d, want 502", resp4.StatusCode)
	}
	p.UnregisterRun("run-missing-key")

	allTurns := append(append(oauthTurns, helperTurns...), helperDirectTurns...)
	assertNoSecretBytesInStorage(t, st, blobDir, allTurns, []string{oauthToken, keychainKey, helperDirectKey})
}

func TestProxyTransportHardeningAndStoreCommitIntegration(t *testing.T) {
	p, st, sec, _ := setupCaptureTestEnv(t, true)
	ctx := context.Background()

	// Verify TLS >= 1.2 and Proxy == nil on upstream http.Transport.
	tr, ok := p.client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", p.client.Transport)
	}
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Fatalf("TLS MinVersion must be >= TLS 1.2, got %+v", tr.TLSClientConfig)
	}
	if tr.Proxy != nil {
		t.Fatalf("upstream Transport.Proxy must be nil so env proxies cannot hijack capture traffic")
	}

	// Verify staged RunContextTurns commit cleanly via store.CommitRunAtomic and round-trip via GetRunContextTurns.
	_ = sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte("sk-ant-api"+"03-COMMITTESTKEY1234567890ABCD")))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_commit","usage":{"input_tokens":200,"cache_read_input_tokens":50,"output_tokens":30}}`))
	}))
	defer upstream.Close()

	proj, err := st.CreateProject(ctx, "capture-integration", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	manifestBlob, _, err := st.Blobs().Put([]byte(`{"files":[]}`))
	if err != nil {
		t.Fatalf("Blobs.Put manifest: %v", err)
	}
	verID := store.HashBytes([]byte("v1-capture-test"))
	if err := st.PutPromptVersion(ctx, store.PromptVersion{
		ID:           verID,
		Kind:         "skill",
		ManifestBlob: manifestBlob,
	}); err != nil {
		t.Fatalf("PutPromptVersion: %v", err)
	}
	envID := store.HashBytes([]byte("env-capture-test"))
	if err := st.PutEnvironment(ctx, store.Environment{
		ID:            envID,
		Runner:        "claude-code",
		RunnerVersion: "2.1.354",
		Mode:          "controlled",
		AuthMode:      "api_key",
		Model:         "claude-sonnet-4-6",
		Effort:        "medium",
		Tools:         "[]",
		SettingsHash:  manifestBlob,
		AllowListHash: manifestBlob,
		OS:            "darwin",
	}); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}

	runID := store.NewULID()
	baseURL, err := p.RegisterRun(RunProxyRegistration{
		RunID:           runID,
		Provider:        ProviderAnthropic,
		UpstreamBaseURL: upstream.URL,
		AuthMode:        AuthModeAPIKey,
		DataClass:       store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("RegisterRun: %v", err)
	}

	reqBody, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "context", "sample_messages_request.json"))
	if err != nil {
		t.Fatalf("read sample_messages_request.json: %v", err)
	}
	resp, err := http.Post(baseURL+"/v1/messages", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatalf("POST /v1/messages: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	turns, sysHash, toolsHash := p.UnregisterRun(runID)
	committedID, err := st.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			ID:                   runID,
			RunKind:              "exploratory",
			ProjectID:            proj.ID,
			VersionID:            verID,
			EnvironmentID:        envID,
			Status:               "passed",
			ContextCaptureStatus: "full",
			SystemPromptHash:     sysHash,
			ToolsHash:            toolsHash,
			TokensIn:             250,
			TokensOut:            30,
		},
		ContextTurns: turns,
	})
	if err != nil {
		t.Fatalf("CommitRunAtomic: %v", err)
	}
	if committedID != runID {
		t.Fatalf("committedID = %q, want %q", committedID, runID)
	}

	persistedTurns, err := st.GetRunContextTurns(ctx, runID)
	if err != nil {
		t.Fatalf("GetRunContextTurns: %v", err)
	}
	if len(persistedTurns) != 1 {
		t.Fatalf("persisted turns = %d, want 1", len(persistedTurns))
	}
	if persistedTurns[0].TokensIn != 250 || persistedTurns[0].TokensCached != 50 || persistedTurns[0].TokensOut != 30 {
		t.Fatalf("persisted turn tokens mismatch: %+v", persistedTurns[0])
	}

	// Verify audit rows include allow:N-01,D-18 outcome.
	audits, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundAllow := false
	for _, a := range audits {
		if a.Action == "egress.proxy_forward" && strings.HasPrefix(a.Outcome, "allow:") {
			foundAllow = true
			break
		}
	}
	if !foundAllow {
		t.Fatalf("expected allow egress.proxy_forward audit row, got %+v", audits)
	}
}

func TestSSEUsageParserFragmentedChunks(t *testing.T) {
	stream := "event: message_start\r\n" +
		"data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10,\"cache_creation_input_tokens\":5,\"cache_read_input_tokens\":100,\"output_tokens\":1}}}\r\n\r\n" +
		"event: message_delta\r\n" +
		"data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":77}}\r\n\r\n"

	parser := newSSEUsageParser(ProviderAnthropic)
	// Feed in tiny 7-byte fragments split mid-JSON to verify incremental buffering.
	for i := 0; i < len(stream); i += 7 {
		end := i + 7
		if end > len(stream) {
			end = len(stream)
		}
		parser.Feed([]byte(stream[i:end]))
	}
	parser.Finish()

	u := parser.Usage()
	if u.TokensIn != 115 || u.TokensCached != 100 || u.TokensOut != 77 {
		t.Fatalf("fragmented SSE usage = %+v, want {115 100 77}", u)
	}
}

func TestConcurrentRunsIsolationAndRaceSafety(t *testing.T) {
	p, _, sec, _ := setupCaptureTestEnv(t, true)
	ctx := context.Background()
	_ = sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte("sk-ant-api"+"03-CONCURRENTKEY1234567890ABCD")))
	_ = sec.Set(ctx, secrets.OpenAIAPIKey, secrets.NewValue([]byte("sk-proj-"+"CONCURRENTOAIKEY1234567890ABCDEF")))

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/messages" {
			_, _ = w.Write([]byte(`{"usage":{"input_tokens":100,"output_tokens":20}}`))
		} else {
			_, _ = w.Write([]byte(`{"usage":{"prompt_tokens":80,"completion_tokens":15}}`))
		}
	}))
	defer upstream.Close()

	const numRuns = 4
	const turnsPerRun = 3
	bases := make([]string, numRuns)
	providers := []string{ProviderAnthropic, ProviderOpenAI, ProviderAnthropic, ProviderOpenAI}

	for i := 0; i < numRuns; i++ {
		base, err := p.RegisterRun(RunProxyRegistration{
			RunID:           fmt.Sprintf("concurrent-run-%d", i),
			Provider:        providers[i],
			UpstreamBaseURL: upstream.URL,
			AuthMode:        AuthModeAPIKey,
			DataClass:       store.ClassShareable,
		})
		if err != nil {
			t.Fatalf("RegisterRun %d: %v", i, err)
		}
		bases[i] = base
	}

	var wg sync.WaitGroup
	for i := 0; i < numRuns; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			endpoint := "/v1/messages"
			if providers[idx] == ProviderOpenAI {
				endpoint = "/v1/chat/completions"
			}
			for turn := 0; turn < turnsPerRun; turn++ {
				payload := fmt.Sprintf(`{"model":"m","messages":[{"role":"user","content":"run %d turn %d"}]}`, idx, turn)
				resp, err := http.Post(bases[idx]+endpoint, "application/json", strings.NewReader(payload))
				if err != nil {
					t.Errorf("run %d turn %d POST: %v", idx, turn, err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					t.Errorf("run %d turn %d status=%d", idx, turn, resp.StatusCode)
				}
			}
		}(i)
	}
	wg.Wait()

	for i := 0; i < numRuns; i++ {
		turns, _, _ := p.UnregisterRun(fmt.Sprintf("concurrent-run-%d", i))
		if len(turns) != turnsPerRun {
			t.Errorf("run %d got %d turns, want %d", i, len(turns), turnsPerRun)
		}
		for j, tr := range turns {
			if tr.TurnSeq != j+1 {
				t.Errorf("run %d turn[%d].TurnSeq = %d, want %d", i, j, tr.TurnSeq, j+1)
			}
		}
	}
}

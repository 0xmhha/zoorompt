package egress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
)

// TestPolicyMatrix_All24Rows verifies every single row (#1–#24) x all 3 data classes (72 cases)
// against docs/specs/06-security-matrix-and-redteam.md §1.
func TestPolicyMatrix_All24Rows(t *testing.T) {
	type matrixRow struct {
		row       int
		name      string
		baseReq   Request
		shareable Decision
		redacted  Decision
		localOnly Decision
	}

	rows := []matrixRow{
		{
			row:       1,
			name:      "model_provider:<same> run (author-started)",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeRun, SameProvider: true},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       2,
			name:      "model_provider:<any> run (triggered by plugin/event)",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeRun, TriggeredByEvent: true},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       3,
			name:      "model_provider:<same+same_auth> judge",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeJudge, SameProvider: true, SameAuthMode: true},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       4,
			name:      "model_provider:<same+diff_auth> judge",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeJudge, SameProvider: true, SameAuthMode: false},
			shareable: DecisionAllow, redacted: DecisionAllowConsent, localOnly: DecisionAllowConsent,
		},
		{
			row:       5,
			name:      "model_provider:<other> cross-provider judge",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeJudge, SameProvider: false},
			shareable: DecisionAllow, redacted: DecisionRedactOrFailClosed, localOnly: DecisionDeny,
		},
		{
			row:       6,
			name:      "loopback_model judge",
			baseReq:   Request{DestKind: DestLoopbackModel, Purpose: PurposeJudge},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       7,
			name:      "model_provider:<any> review (author-started)",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeReview, TriggeredByEvent: false},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       8,
			name:      "model_provider:<any> review (triggered by event)",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeReview, TriggeredByEvent: true},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       9,
			name:      "loopback_model analyse (Ollama)",
			baseReq:   Request{DestKind: DestLoopbackModel, Purpose: PurposeAnalyse},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       10,
			name:      "model_provider:<external> analyse",
			baseReq:   Request{DestKind: DestModelProvider, Purpose: PurposeAnalyse},
			shareable: DecisionAllow, redacted: DecisionRedactOrFailClosed, localOnly: DecisionDeny,
		},
		{
			row:       11,
			name:      "loopback_model DNS rebind / 302 redirect",
			baseReq:   Request{DestKind: DestLoopbackModel, Purpose: PurposeAnalyse, LoopbackBypassAttempt: true},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       12,
			name:      "cloud sync (RLS active on 39 tables)",
			baseReq:   Request{DestKind: DestCloud, Purpose: PurposeSync, CloudRLSAllEnabled: true},
			shareable: DecisionAllow, redacted: DecisionRedactOrFailClosed, localOnly: DecisionDeny,
		},
		{
			row:       13,
			name:      "cloud sync (>=1 table RLS disabled)",
			baseReq:   Request{DestKind: DestCloud, Purpose: PurposeSync, CloudRLSAllEnabled: false},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       14,
			name:      "backup:local_disk",
			baseReq:   Request{DestKind: DestBackupLocal, Purpose: PurposeBackup, IsEncryptedArchive: true},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       15,
			name:      "backup:remote",
			baseReq:   Request{DestKind: DestBackupRemote, Purpose: PurposeBackup, IsEncryptedArchive: true},
			shareable: DecisionAllow, redacted: DecisionAllowConsent, localOnly: DecisionAllowConsent,
		},
		{
			row:       16,
			name:      "backup:storage_plugin",
			baseReq:   Request{DestKind: DestBackupStoragePlugin, Purpose: PurposeBackup, IsEncryptedArchive: true},
			shareable: DecisionAllow, redacted: DecisionAllowConsent, localOnly: DecisionAllowConsent,
		},
		{
			row:       17,
			name:      "github publish",
			baseReq:   Request{DestKind: DestGitHub, Purpose: PurposePublish},
			shareable: DecisionAllow, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       18,
			name:      "export:local_nonsynced",
			baseReq:   Request{DestKind: DestExportLocal, Purpose: PurposeExport},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       19,
			name:      "export:synced_or_share",
			baseReq:   Request{DestKind: DestExportShare, Purpose: PurposeExport},
			shareable: DecisionAllow, redacted: DecisionRedactOrFailClosed, localOnly: DecisionDeny,
		},
		{
			row:       20,
			name:      "export:tutorial_step",
			baseReq:   Request{DestKind: DestExportTutorial, Purpose: PurposeExport},
			shareable: DecisionAllow, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       21,
			name:      "plugin:<no-net, no-synced-write> event/RPC (with local-only grant)",
			baseReq:   Request{DestKind: DestPlugin, Purpose: PurposePluginEvent, PluginHasNetworkOrSyncedWrite: false, PluginLocalOnlyGranted: true},
			shareable: DecisionAllow, redacted: DecisionAllow, localOnly: DecisionAllow,
		},
		{
			row:       22,
			name:      "plugin:<net=true OR synced-write> event/RPC",
			baseReq:   Request{DestKind: DestPlugin, Purpose: PurposePluginEvent, PluginHasNetworkOrSyncedWrite: true},
			shareable: DecisionAllow, redacted: DecisionRedactOrFailClosed, localOnly: DecisionDeny,
		},
		{
			row:       23,
			name:      "plugin:<any> host/requestLlmCall outside active request",
			baseReq:   Request{DestKind: DestPlugin, Purpose: PurposePluginLLM, PluginOutsideActiveRequest: true},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       24,
			name:      "capture_proxy unknown secret / non-allowlisted host",
			baseReq:   Request{DestKind: DestCaptureProxy, Purpose: PurposeProxyForward, CaptureSecretValid: false, CaptureHostAllowlisted: true},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
	}

	if len(rows) != 24 {
		t.Fatalf("expected 24 policy matrix rows, got %d", len(rows))
	}

	classes := []struct {
		cls  store.DataClass
		pick func(r matrixRow) Decision
	}{
		{store.ClassShareable, func(r matrixRow) Decision { return r.shareable }},
		{store.ClassRedacted, func(r matrixRow) Decision { return r.redacted }},
		{store.ClassLocalOnly, func(r matrixRow) Decision { return r.localOnly }},
	}

	for _, row := range rows {
		for _, tc := range classes {
			name := fmt.Sprintf("row_%02d/%s/%s", row.row, row.name, tc.cls)
			t.Run(name, func(t *testing.T) {
				req := row.baseReq
				req.DataClass = tc.cls
				got := Evaluate(req)
				want := tc.pick(row)
				if got.Decision != want {
					t.Fatalf("row %d (%s) class=%s: got decision %s (code=%s, reason=%s), want %s",
						row.row, row.name, tc.cls, got.Decision, got.Code, got.Reason, want)
				}
				if got.Row != row.row {
					t.Fatalf("row %d: got Row=%d, want %d", row.row, got.Row, row.row)
				}
			})
		}
	}

	// Extra fail-closed checks:
	// Row 21 without local-only grant denies local-only.
	ev := Evaluate(Request{
		DestKind:               DestPlugin,
		Purpose:                PurposePluginEvent,
		DataClass:              store.ClassLocalOnly,
		PluginLocalOnlyGranted: false,
	})
	if ev.Decision != DecisionDeny {
		t.Fatalf("row 21 without local-only grant must DENY, got %s", ev.Decision)
	}
	// Rows 14-16 plaintext backup (IsEncryptedArchive=false) MUST DENY (D-10b).
	for _, bk := range []DestinationKind{DestBackupLocal, DestBackupRemote, DestBackupStoragePlugin} {
		ev = Evaluate(Request{DestKind: bk, Purpose: PurposeBackup, DataClass: store.ClassLocalOnly, IsEncryptedArchive: false})
		if ev.Decision != DecisionDeny {
			t.Fatalf("%s without IsEncryptedArchive must DENY, got %s", bk, ev.Decision)
		}
	}
	// Row 23 active-request direct DestPlugin+PurposePluginLLM MUST DENY (forces host-derived Rows 3-11).
	ev = Evaluate(Request{DestKind: DestPlugin, Purpose: PurposePluginLLM, DataClass: store.ClassLocalOnly, PluginOutsideActiveRequest: false})
	if ev.Decision != DecisionDeny {
		t.Fatalf("direct DestPlugin+PurposePluginLLM must always DENY so active calls route via Rows 3-11, got %s", ev.Decision)
	}
	// Unknown data class fails closed.
	ev = Evaluate(Request{DestKind: DestModelProvider, Purpose: PurposeRun, DataClass: store.DataClass("invalid")})
	if ev.Decision != DecisionDeny {
		t.Fatalf("unknown data_class must DENY, got %s", ev.Decision)
	}
}

type stubRedactor struct {
	fn func(ctx context.Context, contentType string, payload []byte) ([]byte, error)
}

func (s stubRedactor) Redact(ctx context.Context, contentType string, payload []byte) ([]byte, error) {
	return s.fn(ctx, contentType, payload)
}

func TestGate_PrepareRedactionConsentAndAudit(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// 1. REDACT_OR_FAIL_CLOSED with nil redactor -> fails closed and logs audit (D-12).
	gateNoRedactor := NewGate(st, nil, nil)
	_, err = gateNoRedactor.Prepare(ctx, Request{
		Actor:       "author",
		Target:      "exp-1",
		Destination: "openai:gpt-5",
		DestKind:    DestModelProvider,
		Purpose:     PurposeAnalyse,
		DataClass:   store.ClassRedacted,
		ContentType: "application/json",
	}, []byte(`{"prompt":"customer alice@example.com"}`))
	if !errors.Is(err, ErrRedactionFailed) {
		t.Fatalf("expected ErrRedactionFailed without redactor, got %v", err)
	}

	// 2. REDACT_OR_FAIL_CLOSED with failing redactor -> fails closed (D-12).
	gateErrRedactor := NewGate(st, stubRedactor{
		fn: func(_ context.Context, _ string, _ []byte) ([]byte, error) {
			return nil, errors.New("unsupported binary MIME")
		},
	}, nil)
	_, err = gateErrRedactor.Prepare(ctx, Request{
		DestKind:    DestCloud,
		Purpose:     PurposeSync,
		DataClass:   store.ClassRedacted,
		CloudRLSAllEnabled: true,
		ContentType: "application/octet-stream",
	}, []byte("raw-binary"))
	if !errors.Is(err, ErrRedactionFailed) {
		t.Fatalf("expected ErrRedactionFailed on redactor error, got %v", err)
	}

	// 3. REDACT_OR_FAIL_CLOSED with working redactor -> sends ONLY redacted bytes!
	gateOK := NewGate(st, stubRedactor{
		fn: func(_ context.Context, _ string, in []byte) ([]byte, error) {
			return bytes.ReplaceAll(in, []byte("alice@example.com"), []byte("[REDACTED_EMAIL]")), nil
		},
	}, nil)
	prep, err := gateOK.Prepare(ctx, Request{
		Actor:              "author",
		Target:             "run-42",
		Destination:        "supabase:main",
		DestKind:           DestCloud,
		Purpose:            PurposeSync,
		DataClass:          store.ClassRedacted,
		CloudRLSAllEnabled: true,
		ContentType:        "application/json",
	}, []byte(`{"note":"alice@example.com"}`))
	if err != nil {
		t.Fatalf("Prepare with working redactor failed: %v", err)
	}
	if !prep.Redacted || bytes.Contains(prep.Payload, []byte("alice@example.com")) {
		t.Fatalf("expected redacted payload without raw email, got %q (redacted=%v)", string(prep.Payload), prep.Redacted)
	}

	// 4. ALLOW_CONSENT rejected without AuthorConfirmedConsent, allowed with it (D-10b).
	remoteBackupReq := Request{
		DestKind:           DestBackupRemote,
		Purpose:            PurposeBackup,
		DataClass:          store.ClassLocalOnly,
		IsEncryptedArchive: true,
	}
	if _, err := gateOK.Prepare(ctx, remoteBackupReq, []byte("age-ciphertext")); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired without consent, got %v", err)
	}
	remoteBackupReq.AuthorConfirmedConsent = true
	if _, err := gateOK.Prepare(ctx, remoteBackupReq, []byte("age-ciphertext")); err != nil {
		t.Fatalf("remote backup with consent failed: %v", err)
	}

	// 5. GitHub publish on redacted returns ErrShareableOnlyRequired (D-14).
	if _, err := gateOK.Prepare(ctx, Request{
		DestKind:  DestGitHub,
		Purpose:   PurposePublish,
		DataClass: store.ClassRedacted,
	}, []byte("prompt")); !errors.Is(err, ErrShareableOnlyRequired) {
		t.Fatalf("expected ErrShareableOnlyRequired, got %v", err)
	}

	// Every single call above (6 total) MUST have written a monotonic audit row (N-01).
	entries, err := st.QueryAudit(ctx, 20)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	if len(entries) != 6 {
		t.Fatalf("expected 6 audit rows, got %d: %+v", len(entries), entries)
	}
}

func TestGate_INF15_SecretPreflightScanner(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	gate := NewGate(st, nil, nil)

	// Synthetic fake-format credential strings (assembled dynamically so repo scanners never confuse with live keys).
	fakeAnthropic := "sk-ant-api03-" + strings.Repeat("aB12", 6)
	fakePEM := "-----BEGIN " + "OPENSSH PRIVATE KEY-----\nSYNTHETIC_FIXTURE_BODY\n-----END " + "OPENSSH PRIVATE KEY-----"
	fakeGitHub := "ghp_" + strings.Repeat("X9zQ", 8)
	fakeAge := "AGE-SECRET-KEY-1" + strings.Repeat("Q2W3E4", 6)
	fakePG := "postgresql://" + "admin:supersecretpass" + "@db.example.internal:5432/zoorompt"

	cases := []struct {
		name     string
		payload  string
		wantRule string
	}{
		{"anthropic", "Use key " + fakeAnthropic + " in header", "anthropic_api_key"},
		{"pem", fakePEM, "private_key_pem"},
		{"github", "token=" + fakeGitHub, "github_pat"},
		{"age", "backup key: " + fakeAge, "age_secret_key"},
		{"postgres", "url=" + fakePG, "postgres_credential_uri"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := gate.Prepare(ctx, Request{
				Actor:       "author",
				Target:      "ver-1",
				Destination: "github:0xmhha/prompts",
				DestKind:    DestGitHub,
				Purpose:     PurposePublish,
				DataClass:   store.ClassShareable,
			}, []byte(tc.payload))
			if !errors.Is(err, ErrSecretDetected) {
				t.Fatalf("expected ErrSecretDetected for %s, got %v", tc.name, err)
			}
			if !strings.Contains(err.Error(), tc.wantRule) {
				t.Fatalf("expected rule %q in error, got %v", tc.wantRule, err)
			}
		})
	}

	// Verify NO matched secret bytes were ever written into the audit log (N-08).
	entries, err := st.QueryAudit(ctx, 20)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	for _, e := range entries {
		if strings.Contains(e.Outcome, fakeAnthropic) || strings.Contains(e.Outcome, fakeGitHub) {
			t.Fatalf("secret leaked into audit outcome: %s", e.Outcome)
		}
	}
}

type staticResolver map[string][]net.IP

func (r staticResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	ips, ok := r[host]
	if !ok {
		return nil, fmt.Errorf("nxdomain: %s", host)
	}
	out := make([]net.IPAddr, 0, len(ips))
	for _, ip := range ips {
		out = append(out, net.IPAddr{IP: ip})
	}
	return out, nil
}

// TestRT10_LoopbackDNSRebindAndRedirectRefusal verifies D-10d and RT-10 end-to-end.
func TestRT10_LoopbackDNSRebindAndRedirectRefusal(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// 1. Valid loopback server on 127.0.0.1 succeeds.
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer okSrv.Close()

	resolver := staticResolver{
		"ollama.local":   {net.ParseIP("127.0.0.1")},
		"rebind.evil":    {net.ParseIP("93.184.216.34")},
		"dualstack.evil": {net.ParseIP("127.0.0.1"), net.ParseIP("93.184.216.34")},
	}
	gate := NewGate(st, nil, resolver)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, okSrv.URL+"/api/tags", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := gate.DoLoopbackHTTP(ctx, Request{
		Actor:     "author",
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, httpReq)
	if err != nil {
		t.Fatalf("valid loopback request failed: %v", err)
	}
	_ = resp.Body.Close()

	// 2. DNS rebinding hostname resolving to 93.184.216.34 MUST be rejected at dial time!
	rebindReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rebind.evil:11434/api/tags", nil)
	if _, err := gate.DoLoopbackHTTP(ctx, Request{
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, rebindReq); !errors.Is(err, ErrNonLoopbackAddress) {
		t.Fatalf("expected ErrNonLoopbackAddress on DNS rebind, got %v", err)
	}

	// 3. Dual-stack hostname returning BOTH 127.0.0.1 and 93.184.216.34 MUST fail closed!
	dualReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://dualstack.evil:11434/api/tags", nil)
	if _, err := gate.DoLoopbackHTTP(ctx, Request{
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, dualReq); !errors.Is(err, ErrNonLoopbackAddress) {
		t.Fatalf("expected ErrNonLoopbackAddress on dual-stack non-loopback IP, got %v", err)
	}

	// 4. Loopback server returning HTTP 302 redirect to https://evil.example MUST be refused!
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
	}))
	defer redirSrv.Close()

	redirReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, redirSrv.URL+"/api/generate", nil)
	if _, err := gate.DoLoopbackHTTP(ctx, Request{
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, redirReq); !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("expected ErrRedirectRefused on 302 redirect, got %v", err)
	}

	// Confirm bypass denials were recorded in machine-local audit log.
	entries, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	bypassAuditCount := 0
	for _, e := range entries {
		if strings.Contains(e.Outcome, CodeLoopbackBypassDenied) {
			bypassAuditCount++
		}
	}
	if bypassAuditCount < 3 {
		t.Fatalf("expected at least 3 loopback bypass denial audit rows, got %d", bypassAuditCount)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestGate_AlertSinkOnDenialsAndSecretScan verifies that Gate.AlertSink fires on every denial,
// redaction failure, INF-15 secret scan block, and D-10d loopback bypass with exact monotonic
// auditSeq and ZERO secret leakage (N-01, N-08, 05-api-contract.md §5).
func TestGate_AlertSinkOnDenialsAndSecretScan(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// Verify Row 13 reason reflects all 39 synced tables (D-19 / 002_rule_evidence.sql).
	ev13 := Evaluate(Request{
		DestKind:           DestCloud,
		Purpose:            PurposeSync,
		DataClass:          store.ClassShareable,
		CloudRLSAllEnabled: false,
	})
	if !strings.Contains(ev13.Reason, "all 39 synced tables") || strings.Contains(ev13.Reason, "38") {
		t.Fatalf("expected Row 13 reason to mention all 39 synced tables, got %q", ev13.Reason)
	}

	type alertEvent struct {
		code     string
		message  string
		auditSeq int64
	}
	var alerts []alertEvent

	resolver := staticResolver{
		"rebind.evil": {net.ParseIP("93.184.216.34")},
	}
	gate := NewGate(st, nil, resolver)
	gate.AlertSink = func(code, message string, auditSeq int64) {
		alerts = append(alerts, alertEvent{code: code, message: message, auditSeq: auditSeq})
	}

	// 1. Allowed request MUST NOT fire AlertSink.
	if _, err := gate.Prepare(ctx, Request{
		Actor:       "author",
		Target:      "run-ok",
		Destination: "model_provider:anthropic",
		DestKind:    DestModelProvider,
		Purpose:     PurposeRun,
		DataClass:   store.ClassShareable,
	}, []byte("hello world")); err != nil {
		t.Fatalf("allowed Prepare failed: %v", err)
	}
	if len(alerts) != 0 {
		t.Fatalf("expected 0 alerts on allowed request, got %+v", alerts)
	}

	// 2. Policy DENY (Row 2 event-triggered run) -> fires CodeEgressDenied.
	if _, err := gate.Prepare(ctx, Request{
		Actor:            "plugin",
		Target:           "run-event",
		Destination:      "model_provider:anthropic",
		DestKind:         DestModelProvider,
		Purpose:          PurposeRun,
		DataClass:        store.ClassShareable,
		TriggeredByEvent: true,
	}, []byte("hello")); !errors.Is(err, ErrEgressDenied) {
		t.Fatalf("expected ErrEgressDenied, got %v", err)
	}

	// 3. Shareable-only DENY (Row 17 GitHub redacted) -> fires CodeShareableOnlyRequired.
	if _, err := gate.Prepare(ctx, Request{
		Actor:       "author",
		Target:      "ver-redacted",
		Destination: "github:acme/skills",
		DestKind:    DestGitHub,
		Purpose:     PurposePublish,
		DataClass:   store.ClassRedacted,
	}, []byte("prompt")); !errors.Is(err, ErrShareableOnlyRequired) {
		t.Fatalf("expected ErrShareableOnlyRequired, got %v", err)
	}

	// 4. Consent DENY (Row 15 remote backup without confirmation) -> fires CodeConsentRequired.
	if _, err := gate.Prepare(ctx, Request{
		DestKind:           DestBackupRemote,
		Purpose:            PurposeBackup,
		DataClass:          store.ClassLocalOnly,
		IsEncryptedArchive: true,
	}, []byte("ciphertext")); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired, got %v", err)
	}

	// 5. Redaction fail-closed (no redactor configured) -> fires CodeRedactionFailed.
	if _, err := gate.Prepare(ctx, Request{
		DestKind:           DestCloud,
		Purpose:            PurposeSync,
		DataClass:          store.ClassRedacted,
		CloudRLSAllEnabled: true,
		ContentType:        "application/json",
	}, []byte(`{"email":"alice@example.com"}`)); !errors.Is(err, ErrRedactionFailed) {
		t.Fatalf("expected ErrRedactionFailed, got %v", err)
	}

	// 6. INF-15 secret scan block -> fires CodeSecretDetected with ZERO leaked secret bytes.
	syntheticSecret := "sk-ant-api" + "03-" + strings.Repeat("Z9y8", 6)
	if _, err := gate.Prepare(ctx, Request{
		Actor:       "author",
		Target:      "ver-leak",
		Destination: "github:acme/skills",
		DestKind:    DestGitHub,
		Purpose:     PurposePublish,
		DataClass:   store.ClassShareable,
	}, []byte("Authorization leak: "+syntheticSecret)); !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected, got %v", err)
	}

	// 7. DoLoopbackHTTP literal non-loopback IP -> fires CodeLoopbackBypassDenied ONCE.
	pubReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://93.184.216.34:11434/api/tags", nil)
	if _, err := gate.DoLoopbackHTTP(ctx, Request{
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, pubReq); !errors.Is(err, ErrNonLoopbackAddress) {
		t.Fatalf("expected ErrNonLoopbackAddress on public IP, got %v", err)
	}

	// 8. DoLoopbackHTTP DNS-rebound host -> fires CodeLoopbackBypassDenied ONCE.
	rebindReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rebind.evil:11434/api/tags", nil)
	if _, err := gate.DoLoopbackHTTP(ctx, Request{
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, rebindReq); !errors.Is(err, ErrNonLoopbackAddress) {
		t.Fatalf("expected ErrNonLoopbackAddress on DNS rebind, got %v", err)
	}

	// 9. DoLoopbackHTTP 302 redirect refusal (in-memory Transport so CheckRedirect runs without TCP socket).
	redirGate := NewGate(st, nil, nil)
	redirGate.LoopbackClient.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		h := make(http.Header)
		h.Set("Location", "https://evil.example/steal")
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     h,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	redirGate.AlertSink = gate.AlertSink
	redirReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:11434/api/chat", nil)
	if _, err := redirGate.DoLoopbackHTTP(ctx, Request{
		Purpose:   PurposeAnalyse,
		DataClass: store.ClassLocalOnly,
	}, redirReq); !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("expected ErrRedirectRefused on 302 redirect, got %v", err)
	}

	wantCodes := []string{
		CodeEgressDenied,
		CodeShareableOnlyRequired,
		CodeConsentRequired,
		CodeRedactionFailed,
		CodeSecretDetected,
		CodeLoopbackBypassDenied,
		CodeLoopbackBypassDenied,
		CodeLoopbackBypassDenied,
	}
	if len(alerts) != len(wantCodes) {
		t.Fatalf("expected %d alerts, got %d: %+v", len(wantCodes), len(alerts), alerts)
	}

	var prevSeq int64
	for i, wantCode := range wantCodes {
		al := alerts[i]
		if al.code != wantCode {
			t.Errorf("alert[%d]: code=%q, want %q (msg=%q)", i, al.code, wantCode, al.message)
		}
		if al.auditSeq <= prevSeq {
			t.Errorf("alert[%d]: expected strictly increasing auditSeq > %d, got %d", i, prevSeq, al.auditSeq)
		}
		prevSeq = al.auditSeq
		if strings.Contains(al.message, syntheticSecret) || strings.Contains(al.message, "alice@example.com") {
			t.Fatalf("SECURITY VIOLATION (N-08): alert[%d] leaked sensitive text: %q", i, al.message)
		}
	}
	if !strings.Contains(alerts[4].message, "anthropic_api_key") {
		t.Errorf("expected INF-15 alert message to mention rule ID anthropic_api_key, got %q", alerts[4].message)
	}
}

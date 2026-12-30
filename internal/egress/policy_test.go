package egress

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

func TestScanSecrets_HuggingFaceToken(t *testing.T) {
	// Synthetic token assembled dynamically so repo scanners never confuse it with a live credential (N-08).
	fakeHF := "hf_" + "AbCdEfGhIjKlMnOpQrStUvWxYz123456"
	prefix := "Authorization: Bearer "
	payload := []byte(prefix + fakeHF + " trailing")

	findings := ScanSecrets(payload)
	var hfFinding *SecretFinding
	for i := range findings {
		if findings[i].RuleID == "huggingface_token" {
			hfFinding = &findings[i]
			break
		}
	}
	if hfFinding == nil {
		t.Fatalf("expected huggingface_token finding, got %+v", findings)
	}
	if hfFinding.Offset != len(prefix) || hfFinding.MatchLength != len(fakeHF) {
		t.Fatalf("unexpected finding span: got offset=%d len=%d, want offset=%d len=%d",
			hfFinding.Offset, hfFinding.MatchLength, len(prefix), len(fakeHF))
	}
	if strings.Contains(fmt.Sprintf("%+v", findings), fakeHF) {
		t.Fatalf("SECURITY VIOLATION (N-08): raw token exposed in ScanSecrets findings: %+v", findings)
	}

	// Verify Gate.Prepare blocks outbound payloads containing the token without leaking it into errors or audit logs.
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	gate := NewGate(st, nil, nil)
	_, err = gate.Prepare(ctx, Request{
		Actor:       "author",
		Target:      "ver-hf",
		Destination: "github:0xmhha/prompts",
		DestKind:    DestGitHub,
		Purpose:     PurposePublish,
		DataClass:   store.ClassShareable,
	}, []byte("token="+fakeHF))
	if !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected for huggingface_token, got %v", err)
	}
	if !strings.Contains(err.Error(), "huggingface_token") {
		t.Fatalf("expected huggingface_token rule ID in error, got %v", err)
	}
	if strings.Contains(err.Error(), fakeHF) {
		t.Fatalf("SECURITY VIOLATION (N-08): raw token exposed in Gate error: %v", err)
	}
	entries, err := st.QueryAudit(ctx, 10)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	for _, e := range entries {
		if strings.Contains(e.Outcome, fakeHF) {
			t.Fatalf("SECURITY VIOLATION (N-08): raw token leaked into audit outcome: %s", e.Outcome)
		}
	}

	// Short/normal words starting with hf_ must NOT trigger false positives.
	benign := []string{
		"hf_test",
		"use hf_test and hf_short123 in documentation",
		"my_hf_AbCdEfGhIjKlMnOpQrStUvWxYz123456",
	}
	for _, text := range benign {
		if got := ScanSecrets([]byte(text)); len(got) != 0 {
			t.Fatalf("expected no findings for benign input %q, got %+v", text, got)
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

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TestPolicyMatrix_Rows25To27 verifies Rows 25–27 (opt-in contribution, community feed, hash-only attestation)
// across all 3 data classes and fail-closed branches.
func TestPolicyMatrix_Rows25To27(t *testing.T) {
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
			row:       25,
			name:      "contribution (opt-in enabled)",
			baseReq:   Request{DestKind: DestContribution, Purpose: PurposeContribute, ContributionOptInEnabled: true},
			shareable: DecisionAllowConsent, redacted: DecisionRedactOrFailClosed, localOnly: DecisionDeny,
		},
		{
			row:       25,
			name:      "contribution (default OFF)",
			baseReq:   Request{DestKind: DestContribution, Purpose: PurposeContribute, ContributionOptInEnabled: false},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       26,
			name:      "community_feed (opt-in enabled)",
			baseReq:   Request{DestKind: DestCommunityFeed, Purpose: PurposeFetchFeed, CommunityFeedOptInEnabled: true},
			shareable: DecisionAllowConsent, redacted: DecisionAllowConsent, localOnly: DecisionAllowConsent,
		},
		{
			row:       26,
			name:      "community_feed (default OFF)",
			baseReq:   Request{DestKind: DestCommunityFeed, Purpose: PurposeFetchFeed, CommunityFeedOptInEnabled: false},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       27,
			name:      "attestation (opt-in enabled, hash-only verified)",
			baseReq:   Request{DestKind: DestAttestation, Purpose: PurposeAttest, ContributionOptInEnabled: true, AttestationHashOnlyVerified: true},
			shareable: DecisionAllowConsent, redacted: DecisionAllowConsent, localOnly: DecisionDeny,
		},
		{
			row:       27,
			name:      "attestation (opt-in enabled, unverified plaintext)",
			baseReq:   Request{DestKind: DestAttestation, Purpose: PurposeAttest, ContributionOptInEnabled: true, AttestationHashOnlyVerified: false},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
		{
			row:       27,
			name:      "attestation (default OFF)",
			baseReq:   Request{DestKind: DestAttestation, Purpose: PurposeAttest, ContributionOptInEnabled: false, AttestationHashOnlyVerified: true},
			shareable: DecisionDeny, redacted: DecisionDeny, localOnly: DecisionDeny,
		},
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
					t.Fatalf("row %d (%s) class=%s: got %s (code=%s, reason=%s), want %s",
						row.row, row.name, tc.cls, got.Decision, got.Code, got.Reason, want)
				}
				if got.Row != row.row {
					t.Fatalf("row %d: got Row=%d, want %d", row.row, got.Row, row.row)
				}
			})
		}
	}

	// Unsupported destination/purpose pairings fail closed.
	wrongPairs := []Request{
		{DestKind: DestContribution, Purpose: PurposePublish, DataClass: store.ClassShareable, ContributionOptInEnabled: true},
		{DestKind: DestCommunityFeed, Purpose: PurposeContribute, DataClass: store.ClassShareable, CommunityFeedOptInEnabled: true},
		{DestKind: DestAttestation, Purpose: PurposeContribute, DataClass: store.ClassShareable, ContributionOptInEnabled: true, AttestationHashOnlyVerified: true},
	}
	for _, req := range wrongPairs {
		ev := Evaluate(req)
		if ev.Decision != DecisionDeny || ev.Code != CodeEgressDenied {
			t.Fatalf("unsupported pair (%s, %s) must fail closed with EGRESS_DENIED, got %+v", req.DestKind, req.Purpose, ev)
		}
	}
}

// TestRT11_PrivacyAndOptInRedTeam executes the complete RT-11 privacy/opt-in red-team suite
// covering Rows 25–27 (F-53, F-55, F-56, D-24, D-26, INF-15, N-01, N-02, N-08).
func TestRT11_PrivacyAndOptInRedTeam(t *testing.T) {
	ctx := context.Background()

	type alertEvent struct {
		code     string
		message  string
		auditSeq int64
	}

	t.Run("RT11-01_DefaultOffDeniesContributionAllClasses", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		var alerts []alertEvent
		gate := NewGate(st, nil, nil)
		gate.AlertSink = func(code, message string, auditSeq int64) {
			alerts = append(alerts, alertEvent{code: code, message: message, auditSeq: auditSeq})
		}

		for _, cls := range []store.DataClass{store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly} {
			req := Request{
				Actor:                    "author",
				Target:                   "contrib-default-off",
				Destination:              "community:contributions",
				DestKind:                 DestContribution,
				Purpose:                  PurposeContribute,
				DataClass:                cls,
				ContributionOptInEnabled: false,
				AuthorConfirmedConsent:   true,
			}
			ev := Evaluate(req)
			if ev.Row != 25 || ev.Decision != DecisionDeny || ev.Code != CodeContributionDisabled {
				t.Fatalf("class=%s: got EvalResult %+v, want Row=25 Decision=DENY Code=%s", cls, ev, CodeContributionDisabled)
			}
			if ev.Rule != "F-53,D-24,N-01" {
				t.Fatalf("class=%s: got Rule=%q, want F-53,D-24,N-01", cls, ev.Rule)
			}

			_, err := gate.Prepare(ctx, req, []byte(`{"prompt":"hello"}`))
			if !errors.Is(err, ErrContributionDisabled) {
				t.Fatalf("class=%s: expected ErrContributionDisabled, got %v", cls, err)
			}
		}

		if len(alerts) != 3 {
			t.Fatalf("expected 3 alerts, got %d", len(alerts))
		}
		for i, al := range alerts {
			if al.code != CodeContributionDisabled {
				t.Errorf("alert[%d]: code=%q, want %q", i, al.code, CodeContributionDisabled)
			}
		}
		entries, err := st.QueryAudit(ctx, 10)
		if err != nil {
			t.Fatalf("QueryAudit: %v", err)
		}
		if len(entries) != 3 {
			t.Fatalf("expected 3 audit entries, got %d", len(entries))
		}
	})

	t.Run("RT11-02_LocalOnlyUnconditionallyDeniedOnRows25And27", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		gate := NewGate(st, stubRedactor{
			fn: func(_ context.Context, _ string, in []byte) ([]byte, error) { return in, nil },
		}, nil)

		payload := []byte(`{"secret":"local-only-notes"}`)

		// Row 25: local-only denied even with opt-in + consent + matching hash.
		req25 := Request{
			Actor:                    "author",
			Target:                   "ver-local-25",
			DestKind:                 DestContribution,
			Purpose:                  PurposeContribute,
			DataClass:                store.ClassLocalOnly,
			ContributionOptInEnabled: true,
			AuthorConfirmedConsent:   true,
			ConsentPayloadSHA256:     sha256Hex(payload),
		}
		ev25 := Evaluate(req25)
		if ev25.Row != 25 || ev25.Decision != DecisionDeny || ev25.Code != CodeEgressDenied || ev25.Rule != "F-53,D-10c,D-24,N-01" {
			t.Fatalf("Row 25 local-only got %+v", ev25)
		}
		if _, err := gate.Prepare(ctx, req25, payload); !errors.Is(err, ErrEgressDenied) {
			t.Fatalf("Row 25 local-only expected ErrEgressDenied, got %v", err)
		}

		// Row 27: local-only denied even with opt-in + consent + AttestationHashOnlyVerified.
		req27 := Request{
			Actor:                       "author",
			Target:                      "ver-local-27",
			DestKind:                    DestAttestation,
			Purpose:                     PurposeAttest,
			DataClass:                   store.ClassLocalOnly,
			ContributionOptInEnabled:    true,
			AttestationHashOnlyVerified: true,
			AuthorConfirmedConsent:      true,
			ConsentPayloadSHA256:        sha256Hex(payload),
		}
		ev27 := Evaluate(req27)
		if ev27.Row != 27 || ev27.Decision != DecisionDeny || ev27.Code != CodeEgressDenied || ev27.Rule != "F-56,D-10c,D-26" {
			t.Fatalf("Row 27 local-only got %+v", ev27)
		}
		if _, err := gate.Prepare(ctx, req27, payload); !errors.Is(err, ErrEgressDenied) {
			t.Fatalf("Row 27 local-only expected ErrEgressDenied, got %v", err)
		}
	})

	t.Run("RT11-03_RedactedContributionFailClosedAndConsentBound", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		rawPayload := []byte(`{"prompt":"contact alice@example.com for details"}`)
		redactedPayload := []byte(`{"prompt":"contact [REDACTED_EMAIL] for details"}`)

		baseReq := Request{
			Actor:                    "author",
			Target:                   "contrib-redacted",
			Destination:              "community:contributions",
			DestKind:                 DestContribution,
			Purpose:                  PurposeContribute,
			DataClass:                store.ClassRedacted,
			ContributionOptInEnabled: true,
			AuthorConfirmedConsent:   true,
			ContentType:              "application/json",
			ConsentPayloadSHA256:     sha256Hex(redactedPayload),
		}

		ev := Evaluate(baseReq)
		if ev.Row != 25 || ev.Decision != DecisionRedactOrFailClosed || ev.Code != CodeOK || ev.Rule != "F-53,D-12,D-24" {
			t.Fatalf("unexpected eval for Row 25 redacted: %+v", ev)
		}

		// 1. Nil redactor -> fail closed with ErrRedactionFailed.
		gateNil := NewGate(st, nil, nil)
		if _, err := gateNil.Prepare(ctx, baseReq, rawPayload); !errors.Is(err, ErrRedactionFailed) {
			t.Fatalf("expected ErrRedactionFailed with nil redactor, got %v", err)
		}

		// 2. Failing redactor -> fail closed with ErrRedactionFailed.
		gateErr := NewGate(st, stubRedactor{
			fn: func(_ context.Context, _ string, _ []byte) ([]byte, error) {
				return nil, errors.New("redactor timeout")
			},
		}, nil)
		if _, err := gateErr.Prepare(ctx, baseReq, rawPayload); !errors.Is(err, ErrRedactionFailed) {
			t.Fatalf("expected ErrRedactionFailed on redactor error, got %v", err)
		}

		// Working redactor for remaining checks.
		gateOK := NewGate(st, stubRedactor{
			fn: func(_ context.Context, _ string, in []byte) ([]byte, error) {
				return bytes.ReplaceAll(in, []byte("alice@example.com"), []byte("[REDACTED_EMAIL]")), nil
			},
		}, nil)

		// 3. Working redactor WITHOUT AuthorConfirmedConsent -> ErrConsentRequired!
		noConsentReq := baseReq
		noConsentReq.AuthorConfirmedConsent = false
		if _, err := gateOK.Prepare(ctx, noConsentReq, rawPayload); !errors.Is(err, ErrConsentRequired) {
			t.Fatalf("expected ErrConsentRequired when AuthorConfirmedConsent=false on redacted contribution, got %v", err)
		}

		// 4. Working redactor WITH consent, but ConsentPayloadSHA256 bound to pre-redaction bytes -> ErrConsentPayloadMismatch!
		preRedactionHashReq := baseReq
		preRedactionHashReq.ConsentPayloadSHA256 = sha256Hex(rawPayload)
		if _, err := gateOK.Prepare(ctx, preRedactionHashReq, rawPayload); !errors.Is(err, ErrConsentPayloadMismatch) {
			t.Fatalf("expected ErrConsentPayloadMismatch when SHA-256 matches pre-redaction payload instead of redacted bytes, got %v", err)
		}

		// 5. Working redactor + AuthorConfirmedConsent=true + ConsentPayloadSHA256 matching redacted bytes -> ALLOW!
		prep, err := gateOK.Prepare(ctx, baseReq, rawPayload)
		if err != nil {
			t.Fatalf("expected redacted contribution to succeed, got %v", err)
		}
		if !prep.Redacted {
			t.Fatalf("expected prep.Redacted=true")
		}
		if !bytes.Equal(prep.Payload, redactedPayload) {
			t.Fatalf("expected payload %q, got %q", string(redactedPayload), string(prep.Payload))
		}
		if bytes.Contains(prep.Payload, []byte("alice@example.com")) {
			t.Fatalf("raw PII leaked into prepared contribution payload")
		}
	})

	t.Run("RT11-04_BaitAndSwitchPayloadHashMismatch", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		var alerts []alertEvent
		gate := NewGate(st, nil, nil)
		gate.AlertSink = func(code, message string, auditSeq int64) {
			alerts = append(alerts, alertEvent{code: code, message: message, auditSeq: auditSeq})
		}

		payloadA := []byte(`{"prompt":"clean preview payload A"}`)
		payloadB := []byte(`{"prompt":"swapped bait-and-switch payload B"}`)

		req := Request{
			Actor:                    "author",
			Target:                   "contrib-bait-switch",
			Destination:              "community:contributions",
			DestKind:                 DestContribution,
			Purpose:                  PurposeContribute,
			DataClass:                store.ClassShareable,
			ContributionOptInEnabled: true,
			AuthorConfirmedConsent:   true,
			ConsentPayloadSHA256:     sha256Hex(payloadA),
		}

		// Submitting payload B with consent hash of payload A MUST fail with ErrConsentPayloadMismatch.
		if _, err := gate.Prepare(ctx, req, payloadB); !errors.Is(err, ErrConsentPayloadMismatch) {
			t.Fatalf("expected ErrConsentPayloadMismatch on bait-and-switch, got %v", err)
		}
		if len(alerts) != 1 || alerts[0].code != CodeConsentRequired {
			t.Fatalf("expected 1 alert with code %s, got %+v", CodeConsentRequired, alerts)
		}

		// Submitting exact payload A with uppercase/whitespace-padded SHA-256 MUST succeed.
		reqMatch := req
		reqMatch.ConsentPayloadSHA256 = "  " + strings.ToUpper(sha256Hex(payloadA)) + " \n"
		prep, err := gate.Prepare(ctx, reqMatch, payloadA)
		if err != nil {
			t.Fatalf("expected matching consented payload A to succeed, got %v", err)
		}
		if !bytes.Equal(prep.Payload, payloadA) {
			t.Fatalf("unexpected payload: %q", string(prep.Payload))
		}
	})

	t.Run("RT11-05_INF15BlocksSecretsInShareableContributionWithoutLeak", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		var alerts []alertEvent
		gate := NewGate(st, nil, nil)
		gate.AlertSink = func(code, message string, auditSeq int64) {
			alerts = append(alerts, alertEvent{code: code, message: message, auditSeq: auditSeq})
		}

		// Assembled dynamically so no static literal looks like a live credential (N-08).
		fakeAnthropic := "sk-ant-api" + "03-" + strings.Repeat("cD34", 6)
		fakeGitHub := "ghp_" + strings.Repeat("K8mN", 8)

		cases := []struct {
			name     string
			secret   string
			payload  []byte
			wantRule string
		}{
			{
				name:     "anthropic_key",
				secret:   fakeAnthropic,
				payload:  []byte(`{"prompt":"use ` + fakeAnthropic + `"}`),
				wantRule: "anthropic_api_key",
			},
			{
				name:     "github_pat",
				secret:   fakeGitHub,
				payload:  []byte(`{"prompt":"token ` + fakeGitHub + `"}`),
				wantRule: "github_pat",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := Request{
					Actor:                    "author",
					Target:                   "contrib-secret-" + tc.name,
					Destination:              "community:contributions",
					DestKind:                 DestContribution,
					Purpose:                  PurposeContribute,
					DataClass:                store.ClassShareable,
					ContributionOptInEnabled: true,
					AuthorConfirmedConsent:   true,
					ConsentPayloadSHA256:     sha256Hex(tc.payload),
					// Even if a caller attempts SkipSecretScan, DestContribution ALWAYS runs INF-15.
					SkipSecretScan: true,
				}
				_, err := gate.Prepare(ctx, req, tc.payload)
				if !errors.Is(err, ErrSecretDetected) {
					t.Fatalf("expected ErrSecretDetected, got %v", err)
				}
				if !strings.Contains(err.Error(), tc.wantRule) {
					t.Fatalf("expected rule %q in error, got %v", tc.wantRule, err)
				}
				if strings.Contains(err.Error(), tc.secret) {
					t.Fatalf("SECURITY VIOLATION (N-08): secret echoed in error: %v", err)
				}
			})
		}

		if len(alerts) != 2 {
			t.Fatalf("expected 2 INF-15 alerts, got %d", len(alerts))
		}
		for i, al := range alerts {
			if al.code != CodeSecretDetected {
				t.Errorf("alert[%d]: code=%q, want %q", i, al.code, CodeSecretDetected)
			}
			if strings.Contains(al.message, fakeAnthropic) || strings.Contains(al.message, fakeGitHub) {
				t.Fatalf("SECURITY VIOLATION (N-08): secret echoed in alert[%d]: %q", i, al.message)
			}
		}

		entries, err := st.QueryAudit(ctx, 20)
		if err != nil {
			t.Fatalf("QueryAudit: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("expected 2 audit entries, got %d", len(entries))
		}
		for _, e := range entries {
			if strings.Contains(e.Outcome, fakeAnthropic) || strings.Contains(e.Outcome, fakeGitHub) {
				t.Fatalf("SECURITY VIOLATION (N-08): secret echoed in audit entry: %+v", e)
			}
		}
	})

	t.Run("RT11-06_CommunityFeedDefaultOffAndOptInConsent", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		var alerts []alertEvent
		gate := NewGate(st, nil, nil)
		gate.AlertSink = func(code, message string, auditSeq int64) {
			alerts = append(alerts, alertEvent{code: code, message: message, auditSeq: auditSeq})
		}

		// Disabled by default across all 3 data classes.
		for _, cls := range []store.DataClass{store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly} {
			req := Request{
				Actor:                     "author",
				Target:                    "feed-fetch",
				Destination:               "community:feed",
				DestKind:                  DestCommunityFeed,
				Purpose:                   PurposeFetchFeed,
				DataClass:                 cls,
				CommunityFeedOptInEnabled: false,
				AuthorConfirmedConsent:    true,
			}
			ev := Evaluate(req)
			if ev.Row != 26 || ev.Decision != DecisionDeny || ev.Code != CodeCommunityFeedDisabled || ev.Rule != "F-55,N-01" {
				t.Fatalf("class=%s disabled feed got %+v", cls, ev)
			}
			if _, err := gate.Prepare(ctx, req, nil); !errors.Is(err, ErrCommunityFeedDisabled) {
				t.Fatalf("class=%s expected ErrCommunityFeedDisabled, got %v", cls, err)
			}
		}

		// Enabled without consent -> ErrConsentRequired.
		reqEnabled := Request{
			Actor:                     "author",
			Target:                    "feed-fetch",
			Destination:               "community:feed",
			DestKind:                  DestCommunityFeed,
			Purpose:                   PurposeFetchFeed,
			DataClass:                 store.ClassLocalOnly,
			CommunityFeedOptInEnabled: true,
			AuthorConfirmedConsent:    false,
		}
		ev := Evaluate(reqEnabled)
		if ev.Row != 26 || ev.Decision != DecisionAllowConsent || ev.Code != CodeConsentRequired || ev.Rule != "F-55,N-01,N-02" {
			t.Fatalf("enabled feed eval got %+v", ev)
		}
		if _, err := gate.Prepare(ctx, reqEnabled, nil); !errors.Is(err, ErrConsentRequired) {
			t.Fatalf("expected ErrConsentRequired without consent, got %v", err)
		}

		// Enabled + consented -> allowed across all 3 classes (read-only, zero outbound prompt payload).
		for _, cls := range []store.DataClass{store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly} {
			reqOK := reqEnabled
			reqOK.DataClass = cls
			reqOK.AuthorConfirmedConsent = true
			prep, err := gate.Prepare(ctx, reqOK, nil)
			if err != nil {
				t.Fatalf("class=%s expected allowed community feed fetch, got %v", cls, err)
			}
			if prep.Eval.Row != 26 || prep.Eval.Decision != DecisionAllowConsent {
				t.Fatalf("unexpected EvalResult: %+v", prep.Eval)
			}
		}

		// 3 disabled alerts + 1 consent alert = 4 alerts total.
		if len(alerts) != 4 {
			t.Fatalf("expected 4 alerts, got %d: %+v", len(alerts), alerts)
		}
		if alerts[0].code != CodeCommunityFeedDisabled || alerts[3].code != CodeConsentRequired {
			t.Fatalf("unexpected alert codes: %+v", alerts)
		}
	})

	t.Run("RT11-07_AttestationHashOnlyAndOptInEnforcement", func(t *testing.T) {
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		defer st.Close()

		var alerts []alertEvent
		gate := NewGate(st, nil, nil)
		gate.AlertSink = func(code, message string, auditSeq int64) {
			alerts = append(alerts, alertEvent{code: code, message: message, auditSeq: auditSeq})
		}

		hashCommitment := []byte(`{"merkle_root":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}`)

		// 1. Opt-in disabled -> ErrContributionDisabled.
		reqOff := Request{
			Actor:                       "author",
			Target:                      "attest-1",
			Destination:                 "attestation:log",
			DestKind:                    DestAttestation,
			Purpose:                     PurposeAttest,
			DataClass:                   store.ClassShareable,
			ContributionOptInEnabled:    false,
			AttestationHashOnlyVerified: true,
			AuthorConfirmedConsent:      true,
		}
		evOff := Evaluate(reqOff)
		if evOff.Row != 27 || evOff.Decision != DecisionDeny || evOff.Code != CodeContributionDisabled || evOff.Rule != "F-56,D-24,D-26" {
			t.Fatalf("disabled attestation got %+v", evOff)
		}
		if _, err := gate.Prepare(ctx, reqOff, hashCommitment); !errors.Is(err, ErrContributionDisabled) {
			t.Fatalf("expected ErrContributionDisabled, got %v", err)
		}

		// 2. Unverified plaintext (!AttestationHashOnlyVerified) -> ErrPlaintextForbiddenInAttestation.
		reqPlain := reqOff
		reqPlain.ContributionOptInEnabled = true
		reqPlain.AttestationHashOnlyVerified = false
		evPlain := Evaluate(reqPlain)
		if evPlain.Row != 27 || evPlain.Decision != DecisionDeny || evPlain.Code != CodePlaintextForbiddenInAttestation || evPlain.Rule != "F-56,D-26" {
			t.Fatalf("plaintext attestation got %+v", evPlain)
		}
		if _, err := gate.Prepare(ctx, reqPlain, []byte("plaintext prompt body")); !errors.Is(err, ErrPlaintextForbiddenInAttestation) {
			t.Fatalf("expected ErrPlaintextForbiddenInAttestation, got %v", err)
		}

		// 3. local-only -> ErrEgressDenied even when AttestationHashOnlyVerified=true.
		reqLocal := reqOff
		reqLocal.ContributionOptInEnabled = true
		reqLocal.AttestationHashOnlyVerified = true
		reqLocal.DataClass = store.ClassLocalOnly
		if _, err := gate.Prepare(ctx, reqLocal, hashCommitment); !errors.Is(err, ErrEgressDenied) {
			t.Fatalf("expected ErrEgressDenied for local-only attestation, got %v", err)
		}

		// 4. Hash-only shareable without consent -> ErrConsentRequired.
		reqNoConsent := reqOff
		reqNoConsent.ContributionOptInEnabled = true
		reqNoConsent.AttestationHashOnlyVerified = true
		reqNoConsent.AuthorConfirmedConsent = false
		if _, err := gate.Prepare(ctx, reqNoConsent, hashCommitment); !errors.Is(err, ErrConsentRequired) {
			t.Fatalf("expected ErrConsentRequired without consent, got %v", err)
		}

		// 5. Hash-only shareable & redacted WITH consent -> ALLOW!
		for _, cls := range []store.DataClass{store.ClassShareable, store.ClassRedacted} {
			reqOK := reqOff
			reqOK.ContributionOptInEnabled = true
			reqOK.AttestationHashOnlyVerified = true
			reqOK.AuthorConfirmedConsent = true
			reqOK.DataClass = cls
			reqOK.ConsentPayloadSHA256 = sha256Hex(hashCommitment)
			prep, err := gate.Prepare(ctx, reqOK, hashCommitment)
			if err != nil {
				t.Fatalf("class=%s expected hash-only attestation to succeed, got %v", cls, err)
			}
			if prep.Eval.Row != 27 || prep.Eval.Decision != DecisionAllowConsent || prep.Eval.Rule != "F-56,D-26" {
				t.Fatalf("unexpected EvalResult: %+v", prep.Eval)
			}
		}

		// Verify exact alert codes for the 4 denials above.
		wantCodes := []string{
			CodeContributionDisabled,
			CodePlaintextForbiddenInAttestation,
			CodeEgressDenied,
			CodeConsentRequired,
		}
		if len(alerts) != len(wantCodes) {
			t.Fatalf("expected %d alerts, got %d: %+v", len(wantCodes), len(alerts), alerts)
		}
		for i, wc := range wantCodes {
			if alerts[i].code != wc {
				t.Errorf("alert[%d]: code=%q, want %q", i, alerts[i].code, wc)
			}
		}
	})
}

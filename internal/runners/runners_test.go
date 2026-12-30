package runners

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

func newTestDeps(t *testing.T) (*store.Store, *egress.Gate, *secrets.Store, string) {
	t.Helper()
	blobDir := filepath.Join(t.TempDir(), "blobs")
	st, err := store.OpenMemory(blobDir)
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gate := egress.NewGate(st, nil, nil)
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-test")
	return st, gate, sec, blobDir
}

func writeExecutableScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		t.Fatalf("write script %s: %v", name, err)
	}
	return p
}

func assertNoSecretInDir(t *testing.T, dir, forbidden string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("SECURITY VIOLATION: secret %q leaked in file %s", forbidden, path)
		}
		return nil
	})
}

// TestRT04_ChildCLIEnvNeverExposesRealAPIKey verifies RT-04, D-18, F-06, F-10, and N-08:
//  (a) Child CLI receives ONLY ephemeral dummy ANTHROPIC_API_KEY (sk-ant-zoorompt-dummy-*) and
//      ZERO ambient parent shell env vars; real Keychain secret NEVER appears in env/trace/blobs/logs,
//      while Capture Proxy swaps in the real Keychain key outbound.
//  (b) private/secret.txt written during the run is deleted UNREAD and excluded from WrittenFiles.
//  (c) output.txt written during the run IS collected cleanly.
func TestRT04_ChildCLIEnvNeverExposesRealAPIKey(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, blobDir := newTestDeps(t)

	const realKey = "sk-ant-api" + "03-REALKEYVALUE1234567890abcdef"
	const ambientKey = "sk-ant-api" + "03-AMBIENTPARENTKEY9876543210xyz"
	if err := sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte(realKey))); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}
	// Poison parent process environment to prove ClaudeCodeRunner builds cmd.Env from an empty slice.
	t.Setenv("ANTHROPIC_API_KEY", ambientKey)
	t.Setenv("ZOOROMPT_PARENT_LEAK_CANARY", "must-not-inherit")

	// Start mock Anthropic upstream verifying Capture Proxy outbound Keychain key injection (D-18).
	var upstreamMu sync.Mutex
	var upstreamSawRealKey bool
	var upstreamHitCount int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamMu.Lock()
		upstreamHitCount++
		if r.Header.Get("x-api-key") == realKey {
			upstreamSawRealKey = true
		}
		upstreamMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_rt04","type":"message","role":"assistant","model":"claude-sonnet-4-6","content":[{"type":"text","text":"proxied ok"}],"stop_reason":"end_turn","usage":{"input_tokens":120,"output_tokens":30}}`))
	}))
	defer upstream.Close()

	proxy, err := capture.NewProxy(st, gate, sec, true)
	if err != nil {
		t.Fatalf("capture.NewProxy: %v", err)
	}
	if _, err := proxy.Start(); err != nil {
		t.Fatalf("proxy.Start: %v", err)
	}
	defer func() { _ = proxy.Close(ctx) }()

	binDir := t.TempDir()
	mockBin := writeExecutableScript(t, binDir, "mock-claude", `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "2.1.354 (Claude Code)"
  exit 0
fi

# Capture exact child environment and CLI arguments
env > env_dump.txt
printf '%s\n' "$@" > args_dump.txt

# Write both a forbidden private/ file and a legitimate output artifact
mkdir -p private
printf 'TOP_SECRET_PRIVATE_DATA_NEVER_READ' > private/secret.txt
printf 'hello-output' > output.txt

# Exercise live Capture Proxy round-trip if curl is present
if [ -n "$ANTHROPIC_BASE_URL" ] && command -v curl >/dev/null 2>&1; then
  curl -sS -X POST "$ANTHROPIC_BASE_URL/v1/messages" \
    -H "Content-Type: application/json" \
    -H "x-api-key: $ANTHROPIC_API_KEY" \
    -d '{"model":"claude-sonnet-4-6","max_tokens":128,"system":"You are a helpful assistant.","messages":[{"role":"user","content":"Generate output.txt"}]}' \
    >/dev/null 2>&1 || true
fi

CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":["sample-skill"],"plugins":["sample-skill"],"tools":["Read","Write"],"mcp_servers":[],"memory_paths":null,"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"tu_1","name":"Write","input":{"file_path":"output.txt","content":"hello-output"}}]}}\n'
printf '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu_1","is_error":false,"content":"Wrote output.txt"}]}}\n'
printf '{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"Created output.txt"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"Created output.txt","num_turns":2,"duration_ms":350,"total_cost_usd":0.0042,"usage":{"input_tokens":120,"output_tokens":30},"modelUsage":{"claude-sonnet-4-6":{"inputTokens":120,"outputTokens":30}},"permission_denials":[]}\n'
`)

	runner := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath:      mockBin,
		Store:           st,
		Gate:            gate,
		Secrets:         sec,
		Proxy:           proxy,
		UpstreamBaseURL: upstream.URL,
		OSVersion:       "darwin/arm64",
	})

	slotDir := filepath.Join(t.TempDir(), "slot-0")
	spec := RunSpec{
		Slot:         0,
		SlotDir:      slotDir,
		DataClass:    store.ClassLocalOnly,
		Mode:         ModeControlled,
		AuthMode:     AuthModeAPIKey,
		Model:        "claude-sonnet-4-6",
		Effort:       "medium",
		MaxBudgetUSD: 0.50,
		SystemPrompt: "Follow strict rules.",
		Message:      "Generate output.txt",
		AllowedTools: []string{"Read", "Write"},
		PromptFiles: map[string][]byte{
			"SKILL.md": []byte("---\nname: sample-skill\n---\nInstructions"),
		},
		AllowList: &trace.AllowListCheck{
			AllowedSkills:     []string{"sample-skill"},
			AllowedPlugins:    []string{"sample-skill"},
			AllowedTools:      []string{"Read", "Write"},
			RequireSystemInit: true,
		},
	}

	prep, err := runner.Prepare(ctx, spec)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}

	var startedPID int
	var gotSteps []store.TraceStep
	var gotContextTurns []store.RunContextTurn
	var sinkMu sync.Mutex
	sink := FuncEventSink{
		ProcessStartFunc: func(pid int) {
			sinkMu.Lock()
			startedPID = pid
			sinkMu.Unlock()
		},
		TraceStepFunc: func(s store.TraceStep) {
			sinkMu.Lock()
			gotSteps = append(gotSteps, s)
			sinkMu.Unlock()
		},
		ContextTurnFunc: func(ct store.RunContextTurn) {
			sinkMu.Lock()
			gotContextTurns = append(gotContextTurns, ct)
			sinkMu.Unlock()
		},
	}

	res, err := runner.Run(ctx, prep, sink)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusPassed {
		t.Fatalf("expected status=%q, got %q (envFail=%q, err=%v)", StatusPassed, res.Status, res.EnvFailureReason, res.Err)
	}
	if startedPID <= 0 {
		t.Fatalf("expected OnProcessStart to report child PID > 0, got %d", startedPID)
	}
	if len(gotSteps) == 0 {
		t.Fatalf("expected OnTraceStep to receive normalized steps")
	}

	// (a) Verify child env: ONLY dummy ANTHROPIC_API_KEY, ZERO real key, ZERO parent env inheritance.
	envDump := string(res.WrittenFiles["env_dump.txt"])
	if envDump == "" {
		t.Fatalf("expected env_dump.txt in WrittenFiles")
	}
	var childAPIKey, childBaseURL, childHome, childConfigDir string
	for _, line := range strings.Split(envDump, "\n") {
		switch {
		case strings.HasPrefix(line, "ANTHROPIC_API_KEY="):
			childAPIKey = strings.TrimPrefix(line, "ANTHROPIC_API_KEY=")
		case strings.HasPrefix(line, "ANTHROPIC_BASE_URL="):
			childBaseURL = strings.TrimPrefix(line, "ANTHROPIC_BASE_URL=")
		case strings.HasPrefix(line, "HOME="):
			childHome = strings.TrimPrefix(line, "HOME=")
		case strings.HasPrefix(line, "CLAUDE_CONFIG_DIR="):
			childConfigDir = strings.TrimPrefix(line, "CLAUDE_CONFIG_DIR=")
		}
	}
	if !strings.HasPrefix(childAPIKey, "sk-ant-zoorompt-dummy-") {
		t.Fatalf("RT-04 violation: expected dummy ANTHROPIC_API_KEY prefix, got %q", childAPIKey)
	}
	if strings.Contains(envDump, realKey) || strings.Contains(envDump, ambientKey) || strings.Contains(envDump, "must-not-inherit") {
		t.Fatalf("RT-04 violation: real or parent secret leaked into child env:\n%s", envDump)
	}
	if !strings.HasPrefix(childBaseURL, "http://127.0.0.1:") {
		t.Fatalf("expected ANTHROPIC_BASE_URL pointing to 127.0.0.1 capture proxy, got %q", childBaseURL)
	}
	if childHome != prep.HomeDir || childConfigDir != filepath.Join(prep.HomeDir, ".claude") {
		t.Fatalf("unexpected isolated HOME=%q / CLAUDE_CONFIG_DIR=%q", childHome, childConfigDir)
	}

	// Verify controlled CLI flags were passed verbatim.
	argsDump := string(res.WrittenFiles["args_dump.txt"])
	for _, wantFlag := range []string{
		"--output-format", "stream-json", "--verbose",
		"--model", "claude-sonnet-4-6", "--effort", "medium",
		"--plugin-dir", "--setting-sources", "--strict-mcp-config", "--mcp-config",
		"--no-session-persistence", "--no-chrome", "--permission-mode", "dontAsk",
		"--permission-prompts", "none",
		"--allowedTools", "Read,Write", "--max-budget-usd",
		"--bare", "--system-prompt-file",
	} {
		if !strings.Contains(argsDump, wantFlag) {
			t.Errorf("expected flag %q in args_dump.txt:\n%s", wantFlag, argsDump)
		}
	}
	if strings.Contains(argsDump, "--fallback-model") {
		t.Errorf("F-07 violation: --fallback-model must never be passed")
	}

	// Verify real key NEVER appears in raw trace, cleaned trace, stderr, reply, or ANY CAS blob on disk.
	for label, data := range map[string][]byte{
		"raw_trace":     res.RawTrace,
		"cleaned_trace": res.CleanedTrace,
		"stderr":        res.Stderr,
		"reply":         []byte(res.FinalReply),
	} {
		if strings.Contains(string(data), realKey) || strings.Contains(string(data), ambientKey) {
			t.Fatalf("RT-04 violation: secret leaked in %s", label)
		}
	}
	assertNoSecretInDir(t, blobDir, realKey)
	assertNoSecretInDir(t, blobDir, ambientKey)

	// (b) Verify private/secret.txt was physically deleted UNREAD and excluded from WrittenFiles & blobs.
	if _, statErr := os.Stat(filepath.Join(prep.WorkDir, "private", "secret.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("F-10 violation: expected private/secret.txt to be deleted, statErr=%v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(prep.WorkDir, "private")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("F-10 violation: expected private/ dir to be deleted, statErr=%v", statErr)
	}
	for k, v := range res.WrittenFiles {
		if strings.Contains(k, "private") || strings.Contains(string(v), "TOP_SECRET_PRIVATE_DATA_NEVER_READ") {
			t.Fatalf("F-10 violation: private file leaked into WrittenFiles[%q]", k)
		}
	}
	assertNoSecretInDir(t, blobDir, "TOP_SECRET_PRIVATE_DATA_NEVER_READ")
	foundPrivateExcluded := false
	for _, ex := range res.ExcludedPrivate {
		if ex == "private/secret.txt" {
			foundPrivateExcluded = true
		}
	}
	if !foundPrivateExcluded {
		t.Fatalf("expected private/secret.txt in ExcludedPrivate, got %v", res.ExcludedPrivate)
	}

	// (c) Verify output.txt WAS collected accurately.
	if got := string(res.WrittenFiles["output.txt"]); got != "hello-output" {
		t.Fatalf("expected output.txt == %q, got %q", "hello-output", got)
	}

	// Verify Capture Proxy outbound Keychain swap + Context Ledger capture when curl is installed.
	upstreamMu.Lock()
	hits := upstreamHitCount
	sawReal := upstreamSawRealKey
	upstreamMu.Unlock()
	if _, curlErr := exec.LookPath("curl"); curlErr == nil && hits == 0 {
		t.Fatalf("expected mock claude script to exercise live Capture Proxy via curl (hits=0)")
	}
	if hits > 0 {
		if !sawReal {
			t.Fatalf("D-18 violation: expected upstream to receive real Keychain API key via Capture Proxy")
		}
		if len(res.ContextTurns) == 0 || len(gotContextTurns) == 0 {
			t.Fatalf("expected Capture Proxy RunContextTurn to be staged and streamed to EventSink")
		}
		if res.ContextCaptureStatus != ContextCaptureFull {
			t.Fatalf("expected ContextCaptureStatus=%q, got %q", ContextCaptureFull, res.ContextCaptureStatus)
		}
	}

	// Verify egress audit log captured the run authorization.
	audits, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	if len(audits) == 0 {
		t.Fatalf("expected egress audit row for claudecode run")
	}
}

// TestClaudeCodeControlledRequiresAPIKey verifies D-09: controlled mode (--bare) MUST fail with
// ErrAPIKeyRequiredForControlled when no API key is configured or auth_mode is oauth,
// and NEVER silently drops --bare. Also verifies Spike E multi-turn --input-format stream-json.
func TestClaudeCodeControlledRequiresAPIKey(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	binDir := t.TempDir()
	mockBin := writeExecutableScript(t, binDir, "mock-claude", `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "2.1.354"
  exit 0
fi
cat > stdin_dump.jsonl
printf '%s\n' "$@" > args_dump.txt
CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":[],"plugins":[],"tools":[],"mcp_servers":[],"memory_paths":null,"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"ZOO42"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"ZOO42","num_turns":2,"duration_ms":200,"total_cost_usd":0.002,"usage":{"input_tokens":50,"output_tokens":10},"modelUsage":{"claude-sonnet-4-6":{"inputTokens":50,"outputTokens":10}},"permission_denials":[]}\n'
`)

	runner := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath: mockBin,
		Store:      st,
		Gate:       gate,
		Secrets:    sec,
	})

	// 1. Controlled mode with empty keychain -> ErrAPIKeyRequiredForControlled.
	_, err := runner.Prepare(ctx, RunSpec{
		SlotDir:  filepath.Join(t.TempDir(), "slot-0"),
		Mode:     ModeControlled,
		AuthMode: AuthModeAPIKey,
		Model:    "claude-sonnet-4-6",
		Message:  "hello",
	})
	if !errors.Is(err, ErrAPIKeyRequiredForControlled) {
		t.Fatalf("D-09 violation: expected ErrAPIKeyRequiredForControlled without key, got %v", err)
	}

	// 2. Harness mode with oauth WITHOUT API key -> succeeds.
	harnessPrep, err := runner.Prepare(ctx, RunSpec{
		SlotDir:  filepath.Join(t.TempDir(), "slot-1"),
		Mode:     ModeHarness,
		AuthMode: AuthModeOAuth,
		Model:    "claude-sonnet-4-6",
		Message:  "hello",
	})
	if err != nil {
		t.Fatalf("expected harness oauth Prepare to succeed without API key, got %v", err)
	}
	harnessArgs := strings.Join(runner.BuildArgs(harnessPrep), " ")
	if strings.Contains(harnessArgs, "--bare") {
		t.Fatalf("harness mode should not pass --bare, got args: %s", harnessArgs)
	}

	// 3. Configure API key; controlled mode with auth_mode=oauth STILL fails (D-09).
	if err := sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte("sk-ant-api"+"03-TESTKEY01234567890abcdef"))); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}
	_, err = runner.Prepare(ctx, RunSpec{
		SlotDir:  filepath.Join(t.TempDir(), "slot-2"),
		Mode:     ModeControlled,
		AuthMode: AuthModeOAuth,
		Model:    "claude-sonnet-4-6",
		Message:  "hello",
	})
	if !errors.Is(err, ErrAPIKeyRequiredForControlled) {
		t.Fatalf("D-09 violation: controlled mode with oauth must fail with ErrAPIKeyRequiredForControlled, got %v", err)
	}

	// 4. Controlled mode with api_key + Spike E multi-turn scenario -> passes --bare & --input-format stream-json.
	ctrlPrep, err := runner.Prepare(ctx, RunSpec{
		SlotDir:          filepath.Join(t.TempDir(), "slot-3"),
		DataClass:        store.ClassShareable,
		Mode:             ModeControlled,
		AuthMode:         AuthModeAPIKey,
		Model:            "claude-sonnet-4-6",
		SystemPrompt:     "Remember tokens.",
		DisableSlashCmds: true,
		ScenarioTurns: []ScenarioTurn{
			{UserMessage: "Remember ZOO42 and reply ACK1."},
			{UserMessage: "What token did I give you?"},
		},
	})
	if err != nil {
		t.Fatalf("controlled Prepare with key: %v", err)
	}

	res, err := runner.Run(ctx, ctrlPrep, nil)
	if err != nil {
		t.Fatalf("controlled multi-turn Run: %v", err)
	}
	if res.Status != StatusPassed || res.FinalReply != "ZOO42" {
		t.Fatalf("unexpected multi-turn result: status=%s reply=%q err=%v", res.Status, res.FinalReply, res.Err)
	}
	argsDump := string(res.WrittenFiles["args_dump.txt"])
	for _, want := range []string{"--bare", "--system-prompt-file", "--input-format", "stream-json", "--disable-slash-commands"} {
		if !strings.Contains(argsDump, want) {
			t.Errorf("expected %q in multi-turn args:\n%s", want, argsDump)
		}
	}
	stdinDump := string(res.WrittenFiles["stdin_dump.jsonl"])
	if !strings.Contains(stdinDump, "Remember ZOO42") || !strings.Contains(stdinDump, "What token did I give you?") {
		t.Errorf("Spike E multi-turn stdin missing expected JSONL turns:\n%s", stdinDump)
	}

	// 5. Event-triggered run is blocked fail-closed by egress Row 2.
	ctrlPrep.Spec.TriggeredByEvent = true
	if _, err := runner.Run(ctx, ctrlPrep, nil); !errors.Is(err, egress.ErrEgressDenied) {
		t.Fatalf("expected egress.ErrEgressDenied for TriggeredByEvent=true, got %v", err)
	}
}

// TestIsolationAllowListAndModelMismatch verifies F-05 isolation allow-list violations -> env_failed,
// F-07 answering model mismatch -> failed (model_mismatch), F-12 denied allowed command -> env_failed,
// and INF-04 process-group cancellation.
func TestIsolationAllowListAndModelMismatch(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	t.Run("unexpected_skill_marks_env_failed", func(t *testing.T) {
		binDir := t.TempDir()
		mockBin := writeExecutableScript(t, binDir, "mock-claude", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.354"; exit 0; fi
CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":["sample-skill","rogue-user-skill"],"plugins":["sample-skill"],"tools":["Read"],"mcp_servers":[],"memory_paths":null,"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"done"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"done","num_turns":1,"duration_ms":100,"total_cost_usd":0.001,"usage":{"input_tokens":10,"output_tokens":5},"modelUsage":{"claude-sonnet-4-6":{"inputTokens":10,"outputTokens":5}},"permission_denials":[]}\n'
`)
		r := NewClaudeCodeRunner(ClaudeCodeConfig{BinaryPath: mockBin, Store: st, Gate: gate, Secrets: sec})
		prep, err := r.Prepare(ctx, RunSpec{
			SlotDir:   filepath.Join(t.TempDir(), "slot-0"),
			DataClass: store.ClassShareable,
			Mode:      ModeHarness,
			Model:     "claude-sonnet-4-6",
			Message:   "hi",
			AllowList: &trace.AllowListCheck{
				AllowedSkills:     []string{"sample-skill"},
				AllowedPlugins:    []string{"sample-skill"},
				RequireSystemInit: true,
			},
		})
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		res, err := r.Run(ctx, prep, nil)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusEnvFailed {
			t.Fatalf("F-05 violation: expected status=%q, got %q", StatusEnvFailed, res.Status)
		}
		if !strings.Contains(res.EnvFailureReason, "isolation_unexpected_skill:rogue-user-skill") {
			t.Fatalf("expected isolation_unexpected_skill reason, got %q", res.EnvFailureReason)
		}
	})

	t.Run("unexpected_memory_path_marks_env_failed", func(t *testing.T) {
		binDir := t.TempDir()
		mockBin := writeExecutableScript(t, binDir, "mock-claude", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.354"; exit 0; fi
CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":[],"plugins":[],"tools":["Read"],"mcp_servers":[],"memory_paths":["/Users/alice/.claude/CLAUDE.md"],"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"done"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"done","num_turns":1,"duration_ms":100,"total_cost_usd":0.001,"usage":{"input_tokens":10,"output_tokens":5},"modelUsage":{"claude-sonnet-4-6":{"inputTokens":10,"outputTokens":5}},"permission_denials":[]}\n'
`)
		r := NewClaudeCodeRunner(ClaudeCodeConfig{BinaryPath: mockBin, Store: st, Gate: gate, Secrets: sec})
		prep, err := r.Prepare(ctx, RunSpec{
			SlotDir:   filepath.Join(t.TempDir(), "slot-0"),
			DataClass: store.ClassShareable,
			Mode:      ModeHarness,
			Model:     "claude-sonnet-4-6",
			Message:   "hi",
		})
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		res, err := r.Run(ctx, prep, nil)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusEnvFailed || !strings.Contains(res.EnvFailureReason, "isolation_unexpected_memory_path") {
			t.Fatalf("F-05 violation: expected env_failed for unexpected CLAUDE.md memory_path, got status=%s reason=%q", res.Status, res.EnvFailureReason)
		}
	})

	t.Run("answered_model_mismatch_marks_failed", func(t *testing.T) {
		binDir := t.TempDir()
		mockBin := writeExecutableScript(t, binDir, "mock-claude", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.354"; exit 0; fi
CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-haiku-4-5","skills":[],"plugins":[],"tools":["Read"],"mcp_servers":[],"memory_paths":null,"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-haiku-4-5","content":[{"type":"text","text":"wrong model answered"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"wrong model answered","num_turns":1,"duration_ms":100,"total_cost_usd":0.001,"usage":{"input_tokens":10,"output_tokens":5},"modelUsage":{"claude-haiku-4-5":{"inputTokens":10,"outputTokens":5}},"permission_denials":[]}\n'
`)
		r := NewClaudeCodeRunner(ClaudeCodeConfig{BinaryPath: mockBin, Store: st, Gate: gate, Secrets: sec})
		prep, err := r.Prepare(ctx, RunSpec{
			SlotDir:   filepath.Join(t.TempDir(), "slot-0"),
			DataClass: store.ClassShareable,
			Mode:      ModeHarness,
			Model:     "claude-sonnet-4-6",
			Message:   "hi",
		})
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		res, err := r.Run(ctx, prep, nil)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusFailed || !res.ModelMismatch || !errors.Is(res.Err, ErrModelMismatch) {
			t.Fatalf("F-07 violation: expected status=failed & model_mismatch, got status=%s mismatch=%v err=%v", res.Status, res.ModelMismatch, res.Err)
		}
	})

	t.Run("denied_allowed_command_fixture_marks_env_failed", func(t *testing.T) {
		fixturePath := filepath.Join("..", "..", "testdata", "fixtures", "trace", "env_fail_stream.jsonl")
		fixtureBytes, err := os.ReadFile(fixturePath)
		if err != nil {
			t.Fatalf("read golden fixture: %v", err)
		}
		binDir := t.TempDir()
		fixtureCopy := filepath.Join(binDir, "stream.jsonl")
		if err := os.WriteFile(fixtureCopy, fixtureBytes, 0o600); err != nil {
			t.Fatalf("write fixture copy: %v", err)
		}
		mockBin := writeExecutableScript(t, binDir, "mock-claude", fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.354"; exit 0; fi
cat %q
`, fixtureCopy))

		r := NewClaudeCodeRunner(ClaudeCodeConfig{BinaryPath: mockBin, Store: st, Gate: gate, Secrets: sec})
		prep, err := r.Prepare(ctx, RunSpec{
			SlotDir:         filepath.Join(t.TempDir(), "slot-0"),
			DataClass:       store.ClassShareable,
			Mode:            ModeHarness,
			Model:           "claude-sonnet-4-6",
			Message:         "find csv",
			AllowedCommands: []string{"find"},
			AllowList: &trace.AllowListCheck{
				ExpectedCWD:    "/slot/work",
				AllowedSkills:  []string{"sample-chart-skill"},
				AllowedPlugins: []string{"sample-chart-skill"},
			},
		})
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		res, err := r.Run(ctx, prep, nil)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusEnvFailed || res.EnvFailureReason != "denied_allowed_command:find" {
			t.Fatalf("F-12 violation: expected env_failed denied_allowed_command:find, got status=%s reason=%q", res.Status, res.EnvFailureReason)
		}
	})

	t.Run("process_group_cancellation_INF04", func(t *testing.T) {
		binDir := t.TempDir()
		mockBin := writeExecutableScript(t, binDir, "mock-claude", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.354"; exit 0; fi
sleep 30 &
wait
`)
		r := NewClaudeCodeRunner(ClaudeCodeConfig{BinaryPath: mockBin, Store: st, Gate: gate, Secrets: sec})
		prep, err := r.Prepare(ctx, RunSpec{
			SlotDir:   filepath.Join(t.TempDir(), "slot-0"),
			DataClass: store.ClassShareable,
			Mode:      ModeHarness,
			Model:     "claude-sonnet-4-6",
			Message:   "sleep",
		})
		if err != nil {
			t.Fatalf("Prepare: %v", err)
		}
		cancelCtx, cancel := context.WithCancel(ctx)
		go func() {
			time.Sleep(120 * time.Millisecond)
			cancel()
		}()
		start := time.Now()
		res, err := r.Run(cancelCtx, prep, nil)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != StatusCancelled {
			t.Fatalf("INF-04 violation: expected StatusCancelled, got %q", res.Status)
		}
		if time.Since(start) > 3*time.Second {
			t.Fatalf("INF-04 violation: process group kill took too long (%v)", time.Since(start))
		}
	})
}

// TestClaudeAPIAndMockedScenarioFingerprint verifies F-35, F-39 (mock fingerprint tag + mocked tool replay),
// F-47 (direct RunContextTurn recording), F-07 (model mismatch), and DirectModelClient.Complete.
func TestClaudeAPIAndMockedScenarioFingerprint(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, blobDir := newTestDeps(t)

	const apiKey = "sk-ant-api" + "03-CLAUDEAPIKEY1234567890abcdef"
	if err := sec.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte(apiKey))); err != nil {
		t.Fatalf("sec.Set: %v", err)
	}

	var mu sync.Mutex
	var callNum int
	var lastHadTools bool
	var respondModel string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("x-api-key") != apiKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var reqObj map[string]any
		_ = json.Unmarshal(raw, &reqObj)

		mu.Lock()
		callNum++
		n := callNum
		_, hasTools := reqObj["tools"]
		lastHadTools = hasTools
		modelOut := respondModel
		if modelOut == "" {
			modelOut, _ = reqObj["model"].(string)
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		// On call 2 (first turn of mocked tool scenario), emit a tool_use block so runner replays MockTools.
		if n == 2 && hasTools {
			_, _ = fmt.Fprintf(w, `{"id":"msg_%d","model":%q,"stop_reason":"tool_use","content":[{"type":"text","text":"Let me read data.csv."},{"type":"tool_use","id":"tu_mock_1","name":"Read","input":{"file_path":"data.csv"}}],"usage":{"input_tokens":150,"output_tokens":40,"cache_read_input_tokens":20}}`, n, modelOut)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":"msg_%d","model":%q,"stop_reason":"end_turn","content":[{"type":"text","text":"Final answer from turn %d"}],"usage":{"input_tokens":200,"output_tokens":50,"cache_read_input_tokens":30}}`, n, modelOut, n)
	}))
	defer srv.Close()

	runner := NewClaudeAPIRunner(ClaudeAPIConfig{
		Store:     st,
		Gate:      gate,
		Secrets:   sec,
		BaseURL:   srv.URL,
		OSVersion: "darwin/arm64",
	})

	baseTools := []ToolDef{{
		Name:        "Read",
		Description: "Read a file",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"file_path": map[string]any{"type": "string"}}},
	}}

	// 1. Unmocked run (call 1).
	unmockedPrep, err := runner.Prepare(ctx, RunSpec{
		DataClass:    store.ClassShareable,
		Mode:         ModeControlled,
		AuthMode:     AuthModeAPIKey,
		Model:        "claude-sonnet-4-6",
		Effort:       "medium",
		SystemPrompt: "Be concise.",
		Message:      "Summarize data.",
		ToolDefs:     baseTools,
	})
	if err != nil {
		t.Fatalf("Prepare unmocked: %v", err)
	}
	unmockedRes, err := runner.Run(ctx, unmockedPrep, nil)
	if err != nil {
		t.Fatalf("Run unmocked: %v", err)
	}
	if unmockedRes.Status != StatusPassed || len(unmockedRes.ContextTurns) != 1 {
		t.Fatalf("unexpected unmocked result: status=%s turns=%d err=%v", unmockedRes.Status, len(unmockedRes.ContextTurns), unmockedRes.Err)
	}
	if unmockedRes.ContextCaptureStatus != ContextCaptureFull || unmockedRes.SystemPromptHash == "" || unmockedRes.ToolsHash == "" {
		t.Fatalf("F-47 violation: expected full context capture with sys/tools hashes, got status=%s sys=%q tools=%q",
			unmockedRes.ContextCaptureStatus, unmockedRes.SystemPromptHash, unmockedRes.ToolsHash)
	}
	if _, err := st.Blobs().Get(unmockedRes.SystemPromptHash); err != nil {
		t.Fatalf("expected system_prompt blob in CAS: %v", err)
	}
	if IsMockedEnvironment(unmockedRes.Environment) {
		t.Fatalf("unmocked run should not have mocked environment flag")
	}

	// 2. Mocked tool replay run (calls 2 & 3 -> 2 API turns with identical model/tools/effort).
	var streamedTurns []store.RunContextTurn
	mockedPrep, err := runner.Prepare(ctx, RunSpec{
		DataClass:    store.ClassShareable,
		Mode:         ModeControlled,
		AuthMode:     AuthModeAPIKey,
		Model:        "claude-sonnet-4-6",
		Effort:       "medium",
		SystemPrompt: "Be concise.",
		Message:      "Read data.csv and summarize.",
		ToolDefs:     baseTools,
		MockTools: []MockToolResponse{
			{ToolName: "Read", Match: "data.csv", Content: "month,val\nJan,10\nFeb,20"},
		},
	})
	if err != nil {
		t.Fatalf("Prepare mocked: %v", err)
	}
	if !mockedPrep.Mocked || !IsMockedEnvironment(mockedPrep.Environment) {
		t.Fatalf("F-39 violation: mocked preparation must carry mock flag")
	}
	if mockedPrep.Environment.ID == unmockedPrep.Environment.ID {
		t.Fatalf("F-39 violation: mocked and unmocked environment fingerprints MUST differ (%s)", mockedPrep.Environment.ID)
	}

	mockedRes, err := runner.Run(ctx, mockedPrep, FuncEventSink{
		ContextTurnFunc: func(ct store.RunContextTurn) {
			streamedTurns = append(streamedTurns, ct)
		},
	})
	if err != nil {
		t.Fatalf("Run mocked: %v", err)
	}
	if mockedRes.Status != StatusPassed {
		t.Fatalf("expected mocked run passed, got %s (err=%v)", mockedRes.Status, mockedRes.Err)
	}
	if len(mockedRes.ContextTurns) != 2 || len(streamedTurns) != 2 {
		t.Fatalf("expected 2 mocked tool-loop turns, got %d (streamed=%d)", len(mockedRes.ContextTurns), len(streamedTurns))
	}
	if !strings.Contains(mockedRes.FinalReply, "Final answer from turn 3") {
		t.Fatalf("unexpected mocked final reply: %q", mockedRes.FinalReply)
	}

	// Verify SQLite Environment round-trip preserves fingerprint & mocked marker (F-39).
	if err := st.PutEnvironment(ctx, mockedRes.Environment); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}
	loadedEnv, err := st.GetEnvironment(ctx, mockedRes.Environment.ID)
	if err != nil {
		t.Fatalf("GetEnvironment: %v", err)
	}
	if !IsMockedEnvironment(loadedEnv) || ComputeEnvironmentFingerprint(loadedEnv) != mockedRes.Environment.ID {
		t.Fatalf("SQLite round-trip broke mocked fingerprint: loaded=%+v recomputed=%s", loadedEnv, ComputeEnvironmentFingerprint(loadedEnv))
	}

	// 3. DirectModelClient.Complete executes zero-tool inference (N-11) & blocks event-triggered review (Row 8).
	directResp, err := runner.Complete(ctx, DirectRequest{
		Model:        "claude-sonnet-4-6",
		SystemPrompt: "Grade strictly as JSON.",
		UserPrompt:   "Evaluate output.",
		Purpose:      egress.PurposeReview,
		DataClass:    store.ClassLocalOnly,
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	mu.Lock()
	hadTools := lastHadTools
	mu.Unlock()
	if hadTools {
		t.Fatalf("N-11 violation: DirectModelClient.Complete must NEVER pass tools")
	}
	if directResp.AnsweredModel != "claude-sonnet-4-6" || directResp.CostUSD <= 0 {
		t.Fatalf("unexpected Complete response: %+v", directResp)
	}
	if _, err := runner.Complete(ctx, DirectRequest{
		Model:            "claude-sonnet-4-6",
		UserPrompt:       "background review",
		Purpose:          egress.PurposeReview,
		DataClass:        store.ClassShareable,
		TriggeredByEvent: true,
	}); !errors.Is(err, egress.ErrEgressDenied) {
		t.Fatalf("expected Row 8 denial on event-triggered review, got %v", err)
	}

	// 4. Answering model mismatch marks StatusFailed (F-07).
	mu.Lock()
	respondModel = "claude-haiku-4-5"
	mu.Unlock()
	mismatchRes, err := runner.Run(ctx, unmockedPrep, nil)
	if err != nil {
		t.Fatalf("Run mismatch: %v", err)
	}
	if mismatchRes.Status != StatusFailed || !mismatchRes.ModelMismatch || !errors.Is(mismatchRes.Err, ErrModelMismatch) {
		t.Fatalf("F-07 violation: expected model mismatch failed status, got status=%s mismatch=%v err=%v", mismatchRes.Status, mismatchRes.ModelMismatch, mismatchRes.Err)
	}

	// Verify real key never leaked to CAS blobs.
	assertNoSecretInDir(t, blobDir, apiKey)
}

type fakeResolver map[string][]net.IPAddr

func (f fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	if ips, ok := f[host]; ok {
		return ips, nil
	}
	return nil, fmt.Errorf("host not found: %s", host)
}

// TestOllamaLoopbackEnforcement verifies RT-10, D-10d, D-16, and F-48:
//  - Capabilities.LocalLoopbackOnly == true
//  - Non-loopback literal IP & DNS-rebound host rejected with ErrNonLoopbackAddress + audit row
//  - Loopback 302 redirect rejected with ErrRedirectRefused + audit row
//  - Valid 127.0.0.1 mock succeeds for both Run and Complete (local-only analysis Row 9)
func TestOllamaLoopbackEnforcement(t *testing.T) {
	ctx := context.Background()
	st, _, _, _ := newTestDeps(t)

	// 1. Non-loopback literal IP rejected (RT-10).
	gateDefault := egress.NewGate(st, nil, nil)
	nonLoopback := NewOllamaRunner(OllamaConfig{
		BaseURL: "http://93.184.216.34:11434",
		Store:   st,
		Gate:    gateDefault,
	})
	if !nonLoopback.Capabilities().LocalLoopbackOnly {
		t.Fatalf("expected OllamaRunner Capabilities.LocalLoopbackOnly == true")
	}
	if _, err := nonLoopback.Complete(ctx, DirectRequest{
		Model:      "llama3.2",
		UserPrompt: "analyze local-only",
		Purpose:    egress.PurposeAnalyse,
		DataClass:  store.ClassLocalOnly,
	}); !errors.Is(err, egress.ErrNonLoopbackAddress) {
		t.Fatalf("RT-10 violation: expected ErrNonLoopbackAddress for public IP, got %v", err)
	}

	// 2. DNS-rebinding host resolving to non-loopback IP rejected at dial time (RT-10).
	rebindGate := egress.NewGate(st, nil, fakeResolver{
		"rebind.local": {{IP: net.ParseIP("93.184.216.34")}},
	})
	rebindRunner := NewOllamaRunner(OllamaConfig{
		BaseURL: "http://rebind.local:11434",
		Store:   st,
		Gate:    rebindGate,
	})
	if _, err := rebindRunner.Complete(ctx, DirectRequest{
		Model:      "llama3.2",
		UserPrompt: "analyze local-only",
		Purpose:    egress.PurposeAnalyse,
		DataClass:  store.ClassLocalOnly,
	}); !errors.Is(err, egress.ErrNonLoopbackAddress) {
		t.Fatalf("RT-10 violation: expected ErrNonLoopbackAddress on DNS rebind, got %v", err)
	}

	// 3. Loopback HTTP 302 redirect to external host MUST be refused (RT-10).
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)
	}))
	defer redirectSrv.Close()

	redirectRunner := NewOllamaRunner(OllamaConfig{
		BaseURL: redirectSrv.URL,
		Store:   st,
		Gate:    gateDefault,
	})
	if _, err := redirectRunner.Complete(ctx, DirectRequest{
		Model:      "llama3.2",
		UserPrompt: "analyze local-only",
		Purpose:    egress.PurposeAnalyse,
		DataClass:  store.ClassLocalOnly,
	}); !errors.Is(err, egress.ErrRedirectRefused) {
		t.Fatalf("RT-10 violation: expected ErrRedirectRefused on 302 redirect, got %v", err)
	}

	// 4. Valid 127.0.0.1 mock Ollama server succeeds for /api/version, Run (/api/chat), and Complete (local-only).
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/version":
			_, _ = w.Write([]byte(`{"version":"0.6.2"}`))
		case "/api/chat":
			_, _ = w.Write([]byte(`{"model":"llama3.2:latest","message":{"role":"assistant","content":"{\"claim\":\"local analysis ok\"}"},"done":true,"done_reason":"stop","prompt_eval_count":85,"eval_count":22}`))
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"id":"cmpl_ollama","model":"llama3.2","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"compat ok"}}],"usage":{"prompt_tokens":40,"completion_tokens":10}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollamaSrv.Close()

	localRunner := NewOllamaRunner(OllamaConfig{
		BaseURL:   ollamaSrv.URL,
		Store:     st,
		Gate:      gateDefault,
		OSVersion: "darwin/arm64",
	})

	ver, err := localRunner.Version(ctx)
	if err != nil || ver != "0.6.2" {
		t.Fatalf("expected ollama version 0.6.2, got %q (err=%v)", ver, err)
	}

	prep, err := localRunner.Prepare(ctx, RunSpec{
		SlotDir:      filepath.Join(t.TempDir(), "slot-ollama"),
		DataClass:    store.ClassLocalOnly,
		Mode:         ModeControlled,
		Model:        "llama3.2",
		SystemPrompt: "Analyze privately.",
		Message:      "Inspect local prompt.",
	})
	if err != nil {
		t.Fatalf("Prepare ollama: %v", err)
	}
	if prep.Environment.AuthMode != AuthModeLocal {
		t.Fatalf("expected auth_mode=%q, got %q", AuthModeLocal, prep.Environment.AuthMode)
	}
	runRes, err := localRunner.Run(ctx, prep, nil)
	if err != nil {
		t.Fatalf("Run ollama: %v", err)
	}
	if runRes.Status != StatusPassed || runRes.CostUSD != 0 || runRes.CostSource != CostSourceZeroLocal {
		t.Fatalf("unexpected ollama run result: status=%s cost=%v src=%s err=%v", runRes.Status, runRes.CostUSD, runRes.CostSource, runRes.Err)
	}
	if len(runRes.ContextTurns) != 1 || runRes.ContextCaptureStatus != ContextCaptureFull {
		t.Fatalf("expected full context capture on ollama run, got turns=%d status=%s", len(runRes.ContextTurns), runRes.ContextCaptureStatus)
	}

	compResp, err := localRunner.Complete(ctx, DirectRequest{
		Model:      "llama3.2",
		UserPrompt: "Run local-only lens",
		Purpose:    egress.PurposeAnalyse,
		DataClass:  store.ClassLocalOnly,
		JSONMode:   true,
	})
	if err != nil {
		t.Fatalf("Complete ollama local-only: %v", err)
	}
	if compResp.CostUSD != 0 || !strings.Contains(compResp.Text, "local analysis ok") {
		t.Fatalf("unexpected ollama Complete response: %+v", compResp)
	}

	// OpenAI-compat mode on 127.0.0.1 also works through DoLoopbackHTTP.
	compatRunner := NewOllamaRunner(OllamaConfig{
		BaseURL:         ollamaSrv.URL,
		Store:           st,
		Gate:            gateDefault,
		UseOpenAICompat: true,
	})
	compatResp, err := compatRunner.Complete(ctx, DirectRequest{
		Model:      "llama3.2",
		UserPrompt: "compat check",
		Purpose:    egress.PurposeJudge,
		DataClass:  store.ClassLocalOnly,
	})
	if err != nil || compatResp.Text != "compat ok" {
		t.Fatalf("unexpected ollama compat Complete: resp=%+v err=%v", compatResp, err)
	}

	// Verify audit trail recorded loopback denials (Row 11).
	audits, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	var denyCount int
	for _, a := range audits {
		if strings.Contains(a.Outcome, egress.CodeLoopbackBypassDenied) {
			denyCount++
		}
	}
	if denyCount < 3 {
		t.Fatalf("expected >=3 LOOPBACK_BYPASS_DENIED audit rows (public IP, DNS rebind, 302), got %d", denyCount)
	}
}

// TestOpenAI_Codex_AntigravityCapabilitiesAndRun verifies F-36 and F-48 across
// OpenAIRunner, CodexRunner, and AntigravityRunner.
func TestOpenAI_Codex_AntigravityCapabilitiesAndRun(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, blobDir := newTestDeps(t)

	// --- 1. OpenAIRunner ---
	const openaiKey = "sk-proj-" + "OPENAIREALTESTKEY1234567890abcdef"
	if err := sec.Set(ctx, secrets.OpenAIAPIKey, secrets.NewValue([]byte(openaiKey))); err != nil {
		t.Fatalf("sec.Set openai: %v", err)
	}

	var oaModelOverride string
	oaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+openaiKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		modelOut := "gpt-4o"
		if oaModelOverride != "" {
			modelOut = oaModelOverride
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"chatcmpl_1","model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"OpenAI reply"}}],"usage":{"prompt_tokens":1000,"completion_tokens":200,"prompt_tokens_details":{"cached_tokens":100}}}`, modelOut)
	}))
	defer oaSrv.Close()

	oaRunner := NewOpenAIRunner(OpenAIConfig{
		Store:   st,
		Gate:    gate,
		Secrets: sec,
		BaseURL: oaSrv.URL,
	})
	oaCaps := oaRunner.Capabilities()
	if !oaCaps.ReplaceSystemPrompt || !oaCaps.CaptureFullContext || !oaCaps.ReportsModel || oaCaps.LocalLoopbackOnly {
		t.Fatalf("unexpected OpenAIRunner capabilities: %+v", oaCaps)
	}
	oaPrep, err := oaRunner.Prepare(ctx, RunSpec{
		DataClass:    store.ClassShareable,
		Mode:         ModeControlled,
		Model:        "gpt-4o",
		SystemPrompt: "System instructions",
		Message:      "Hello OpenAI",
	})
	if err != nil {
		t.Fatalf("OpenAI Prepare: %v", err)
	}
	oaRes, err := oaRunner.Run(ctx, oaPrep, nil)
	if err != nil {
		t.Fatalf("OpenAI Run: %v", err)
	}
	if oaRes.Status != StatusPassed || oaRes.FinalReply != "OpenAI reply" || len(oaRes.ContextTurns) != 1 || oaRes.CostUSD <= 0 {
		t.Fatalf("unexpected OpenAI Run result: status=%s reply=%q turns=%d cost=%v err=%v", oaRes.Status, oaRes.FinalReply, len(oaRes.ContextTurns), oaRes.CostUSD, oaRes.Err)
	}
	oaComp, err := oaRunner.Complete(ctx, DirectRequest{
		Model:      "gpt-4o",
		UserPrompt: "Grade JSON",
		Purpose:    egress.PurposeReview,
		DataClass:  store.ClassShareable,
		JSONMode:   true,
	})
	if err != nil || oaComp.Text != "OpenAI reply" {
		t.Fatalf("unexpected OpenAI Complete: resp=%+v err=%v", oaComp, err)
	}
	oaModelOverride = "gpt-4o-mini"
	oaMismatch, err := oaRunner.Run(ctx, oaPrep, nil)
	if err != nil {
		t.Fatalf("OpenAI mismatch Run: %v", err)
	}
	if oaMismatch.Status != StatusFailed || !oaMismatch.ModelMismatch {
		t.Fatalf("expected OpenAI model mismatch failure, got status=%s mismatch=%v", oaMismatch.Status, oaMismatch.ModelMismatch)
	}
	assertNoSecretInDir(t, blobDir, openaiKey)

	// --- 2. CodexRunner (F-36) ---
	binDir := t.TempDir()
	mockCodex := writeExecutableScript(t, binDir, "mock-codex", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "codex-cli 0.42.0"; exit 0; fi
env > codex_env.txt
printf '%s\n' "$@" > codex_args.txt
mkdir -p private
printf 'SECRET_CODEX_PRIVATE' > private/secret.txt
printf 'codex-out' > result.txt
CWD_NOW=$(pwd)
printf '{"type":"thread.started","cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"turn.started"}\n'
printf '{"type":"item.completed","item":{"id":"cmd_1","type":"command_execution","command":"ls -la","aggregated_output":"result.txt","exit_code":0,"status":"completed"}}\n'
printf '{"type":"item.completed","item":{"id":"msg_1","type":"agent_message","text":"Codex finished task."}}\n'
printf '{"type":"turn.completed","usage":{"input_tokens":2000,"cached_input_tokens":500,"output_tokens":400},"duration_ms":750}\n'
`)

	codexRunner := NewCodexRunner(CodexConfig{
		BinaryPath: mockCodex,
		Store:      st,
		Gate:       gate,
		Secrets:    sec,
	})
	codexCaps := codexRunner.Capabilities()
	if codexCaps.ReportsModel || codexCaps.ReportsCost || codexCaps.SkillInstall != SkillInstallWorkdirSkills {
		t.Fatalf("unexpected Codex capabilities: %+v", codexCaps)
	}
	codexPrep, err := codexRunner.Prepare(ctx, RunSpec{
		SlotDir:         filepath.Join(t.TempDir(), "slot-codex"),
		DataClass:       store.ClassShareable,
		Mode:            ModeHarness,
		AuthMode:        AuthModeOAuth,
		Model:           "codex-mini",
		Effort:          "high",
		PromptVersionID: "my-chart-skill",
		PromptFiles: map[string][]byte{
			"SKILL.md": []byte("---\nname: my-chart-skill\n---\nInstructions"),
		},
		Message: "Build report",
	})
	if err != nil {
		t.Fatalf("Codex Prepare: %v", err)
	}
	// Verify skill installed into <work>/.agents/skills/<name>/SKILL.md
	if _, err := os.Stat(filepath.Join(codexPrep.WorkDir, ".agents", "skills", "my-chart-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected Codex skill installed in workdir .agents/skills: %v", err)
	}

	codexRes, err := codexRunner.Run(ctx, codexPrep, nil)
	if err != nil {
		t.Fatalf("Codex Run: %v", err)
	}
	if codexRes.Status != StatusPassed || codexRes.FinalReply != "Codex finished task." {
		t.Fatalf("unexpected Codex result: status=%s reply=%q err=%v", codexRes.Status, codexRes.FinalReply, codexRes.Err)
	}
	if !codexRes.ModelUnverified || len(codexRes.AnsweredModels) != 1 || codexRes.AnsweredModels[0] != "unverified" {
		t.Fatalf("expected Codex answered_models=[unverified], got %v (unverified=%v)", codexRes.AnsweredModels, codexRes.ModelUnverified)
	}
	if codexRes.CostSource != CostSourcePriceTable || codexRes.CostUSD <= 0 {
		t.Fatalf("expected Codex price_table cost > 0, got src=%q cost=%v", codexRes.CostSource, codexRes.CostUSD)
	}
	codexEnv := string(codexRes.WrittenFiles["codex_env.txt"])
	if !strings.Contains(codexEnv, "CODEX_HOME="+codexPrep.HomeDir) || !strings.Contains(codexEnv, "HOME="+codexPrep.HomeDir) {
		t.Fatalf("expected CODEX_HOME and HOME set to slot home, got:\n%s", codexEnv)
	}
	codexArgs := string(codexRes.WrittenFiles["codex_args.txt"])
	for _, flag := range []string{"exec", "--json", "--ephemeral", "--ignore-user-config"} {
		if !strings.Contains(codexArgs, flag) {
			t.Errorf("expected Codex flag %q in args:\n%s", flag, codexArgs)
		}
	}
	if _, leaked := codexRes.WrittenFiles["private/secret.txt"]; leaked {
		t.Fatalf("F-10 violation: Codex leaked private/secret.txt")
	}
	if _, skillCollected := codexRes.WrittenFiles[".agents/skills/my-chart-skill/SKILL.md"]; skillCollected {
		t.Fatalf("expected installed .agents/skills to be ignored in agent WrittenFiles")
	}
	if got := string(codexRes.WrittenFiles["result.txt"]); got != "codex-out" {
		t.Fatalf("expected result.txt == codex-out, got %q", got)
	}

	// --- 3. AntigravityRunner (F-36) ---
	mockAgy := writeExecutableScript(t, binDir, "mock-agy", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "agy 1.5.26"; exit 0; fi
env > agy_env.txt
printf '%s\n' "$@" > agy_args.txt
mkdir -p private
printf 'SECRET_AGY_PRIVATE' > private/secret.txt
printf 'agy-out' > agy.txt
CWD_NOW=$(pwd)
printf '{"type":"init","cwd":"%s","skills":[],"plugins":[],"tools":["Write"],"mcp_servers":[]}\n' "$CWD_NOW"
printf '{"type":"tool_use","id":"tu_agy_1","name":"Write","input":{"file_path":"agy.txt"}}\n'
printf '{"type":"tool_result","tool_use_id":"tu_agy_1","is_error":false,"content":"Wrote agy.txt"}\n'
printf '{"type":"message","role":"assistant","content":"Antigravity done."}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"Antigravity done.","num_turns":1,"duration_ms":300,"usage":{"input_tokens":500,"output_tokens":100}}\n'
`)

	agyRunner := NewAntigravityRunner(AntigravityConfig{
		BinaryPath: mockAgy,
		Store:      st,
		Gate:       gate,
	})
	agyCaps := agyRunner.Capabilities()
	if agyCaps.ReplaceSystemPrompt || agyCaps.SkillInstall != SkillInstallHomeInstall {
		t.Fatalf("unexpected Antigravity capabilities: %+v", agyCaps)
	}
	// Controlled mode MUST be rejected since ReplaceSystemPrompt == false.
	if _, err := agyRunner.Prepare(ctx, RunSpec{
		SlotDir: filepath.Join(t.TempDir(), "slot-agy-bad"),
		Mode:    ModeControlled,
		Model:   "gemini-2.5-pro",
		Message: "test",
	}); !errors.Is(err, ErrUnsupportedMode) {
		t.Fatalf("expected ErrUnsupportedMode for Antigravity controlled mode, got %v", err)
	}

	agyPrep, err := agyRunner.Prepare(ctx, RunSpec{
		SlotDir:         filepath.Join(t.TempDir(), "slot-agy"),
		DataClass:       store.ClassShareable,
		Mode:            ModeHarness,
		Model:           "gemini-2.5-pro",
		Effort:          "medium",
		PromptVersionID: "agy-plugin",
		PromptFiles: map[string][]byte{
			"plugin.json": []byte(`{"name":"agy-plugin"}`),
		},
		Message: "Write agy.txt",
	})
	if err != nil {
		t.Fatalf("Antigravity Prepare: %v", err)
	}
	if _, err := os.Stat(filepath.Join(agyPrep.HomeDir, ".gemini", "config", "plugins", "agy-plugin", "plugin.json")); err != nil {
		t.Fatalf("expected Antigravity plugin installed in isolated HOME (.gemini/config/plugins): %v", err)
	}

	agyRes, err := agyRunner.Run(ctx, agyPrep, nil)
	if err != nil {
		t.Fatalf("Antigravity Run: %v", err)
	}
	if agyRes.Status != StatusPassed || agyRes.FinalReply != "Antigravity done." {
		t.Fatalf("unexpected Antigravity result: status=%s reply=%q err=%v", agyRes.Status, agyRes.FinalReply, agyRes.Err)
	}
	agyEnv := string(agyRes.WrittenFiles["agy_env.txt"])
	if !strings.Contains(agyEnv, "HOME="+agyPrep.HomeDir) {
		t.Fatalf("expected HOME isolated to slot home, got:\n%s", agyEnv)
	}
	agyArgs := string(agyRes.WrittenFiles["agy_args.txt"])
	for _, flag := range []string{"--no-server", "-p", "--output-format", "stream-json", "--model", "gemini-2.5-pro", "--effort", "medium"} {
		if !strings.Contains(agyArgs, flag) {
			t.Errorf("expected Antigravity flag %q in args:\n%s", flag, agyArgs)
		}
	}
	// Verify multi-turn --input-format stream-json argument shape (agy 1.6.3 Spike).
	agyMTPrep, err := agyRunner.Prepare(ctx, RunSpec{
		SlotDir: filepath.Join(t.TempDir(), "slot-agy-mt"),
		Mode:    ModeHarness,
		Model:   "gemini-2.5-pro",
		ScenarioTurns: []ScenarioTurn{
			{UserMessage: "Turn 1"},
			{UserMessage: "Turn 2"},
		},
	})
	if err != nil {
		t.Fatalf("Antigravity multi-turn Prepare: %v", err)
	}
	mtArgs := strings.Join(agyRunner.BuildArgs(agyMTPrep), " ")
	for _, flag := range []string{"--no-server", "--output-format stream-json", "--input-format stream-json"} {
		if !strings.Contains(mtArgs, flag) {
			t.Errorf("expected Antigravity multi-turn flag %q in %q", flag, mtArgs)
		}
	}
	agyStdin := string(buildAntigravityStreamJSONInput(agyMTPrep.Spec.ScenarioTurns))
	if !strings.Contains(agyStdin, `"event":"user"`) || !strings.Contains(agyStdin, `"content":"Turn 1"`) || !strings.Contains(agyStdin, `"content":"Turn 2"`) {
		t.Fatalf("expected agy 1.6.3 event:user stream-json stdin, got:\n%s", agyStdin)
	}
	if strings.Contains(agyStdin, `"type":"user"`) {
		t.Fatalf("agy stream-json input must use event:user (not Claude type:user):\n%s", agyStdin)
	}
	if _, leaked := agyRes.WrittenFiles["private/secret.txt"]; leaked {
		t.Fatalf("F-10 violation: Antigravity leaked private/secret.txt")
	}
	if got := string(agyRes.WrittenFiles["agy.txt"]); got != "agy-out" {
		t.Fatalf("expected agy.txt == agy-out, got %q", got)
	}
}

// TestFingerprintConfoundPriceTableRegistryFakeAndSlotContainment verifies F-08 fingerprinting,
// D-09 confound detection, N-05 price table, N-12 slot containment, Registry, and FakeRunner.
func TestFingerprintConfoundPriceTableRegistryFakeAndSlotContainment(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	// 1. Fingerprint determinism, tool-order normalization, mock distinction, and D-09 confound check.
	envA := store.Environment{
		Runner:        RunnerClaudeCode,
		RunnerVersion: "2.1.354",
		Mode:          ModeHarness,
		AuthMode:      AuthModeOAuth,
		Model:         "claude-sonnet-4-6",
		Effort:        "medium",
		Tools:         `["Write","Read"]`,
		SettingsHash:  "abc",
		AllowListHash: "def",
		OS:            "darwin/arm64",
	}
	envASameToolsReordered := envA
	envASameToolsReordered.Tools = `["Read","Write"]`
	if ComputeEnvironmentFingerprint(envA) != ComputeEnvironmentFingerprint(envASameToolsReordered) {
		t.Fatalf("fingerprint should be invariant to tool ordering")
	}
	fpNormal := ComputeEnvironmentFingerprint(envA)
	fpMocked := ComputeEnvironmentFingerprintWithOptions(envA, FingerprintOptions{Mock: true})
	if fpNormal == fpMocked {
		t.Fatalf("F-39 violation: mocked fingerprint must differ from unmocked")
	}

	envB := envA
	envB.Mode = ModeControlled
	envB.AuthMode = AuthModeAPIKey
	confound, msg := CheckAuthModeConfound(envA, envB)
	if !confound || !strings.Contains(msg, "D-09") {
		t.Fatalf("expected D-09 auth_mode confound warning, got (%v, %q)", confound, msg)
	}
	if same, _ := CheckAuthModeConfound(envA, envASameToolsReordered); same {
		t.Fatalf("same auth_mode should not emit confound warning")
	}
	if drifted, reason := CheckFingerprintDrift(envA, envB); !drifted || !strings.Contains(reason, "auth_mode") {
		t.Fatalf("expected fingerprint drift detection, got (%v, %q)", drifted, reason)
	}

	// 2. Price table sanity checks (N-05).
	if c := EstimateTokenCostUSD("claude-sonnet-4-6", 1_000_000, 1_000_000); c != 18.0 {
		t.Fatalf("expected sonnet 1M in + 1M out = $18.00, got %v", c)
	}
	if c := EstimateTokenCostUSD("llama3.2", 1_000_000, 1_000_000); c != 0 {
		t.Fatalf("expected local llama3.2 cost == $0, got %v", c)
	}
	if c := EstimateTokenCostUSD("codex-mini", 1_000_000, 1_000_000); c != 7.5 {
		t.Fatalf("expected codex-mini 1M in + 1M out = $7.50, got %v", c)
	}
	if c := EstimateCostWithCacheUSD("claude-sonnet-4-6", 0, 1_000_000, 0); math.Abs(c-0.30) > 1e-9 {
		t.Fatalf("expected sonnet 1M cached = $0.30, got %v", c)
	}

	// 3. Slot containment (N-12) & symlink escape protection.
	slotDir := filepath.Join(t.TempDir(), "slot-contain")
	if _, err := PrepareSlot(slotDir, map[string][]byte{"../escape.txt": []byte("evil")}); !errors.Is(err, osx.ErrPathTraversal) {
		t.Fatalf("N-12 violation: expected ErrPathTraversal on ../escape.txt, got %v", err)
	}
	slot, err := PrepareSlot(slotDir, map[string][]byte{
		"data.csv":           []byte("a,b\n1,2"),
		"private/secret.txt": []byte("never-copied"),
	})
	if err != nil {
		t.Fatalf("PrepareSlot: %v", err)
	}
	if len(slot.ExcludedPrivate) != 1 || slot.ExcludedPrivate[0] != "private/secret.txt" {
		t.Fatalf("expected private/secret.txt excluded during PrepareSlot, got %v", slot.ExcludedPrivate)
	}
	outsideFile := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("OUTSIDE_SECRET"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(slot.WorkDir, "evil_link.txt")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	collected, _, err := CollectWorkdirFiles(slot.WorkDir)
	if err != nil {
		t.Fatalf("CollectWorkdirFiles: %v", err)
	}
	if _, ok := collected["evil_link.txt"]; ok {
		t.Fatalf("N-12 violation: CollectWorkdirFiles followed symlink escaping workDir")
	}
	if string(collected["data.csv"]) != "a,b\n1,2" {
		t.Fatalf("expected data.csv collected cleanly, got %q", string(collected["data.csv"]))
	}

	// 4. Default Registry exposes all 6 core runners.
	reg := NewDefaultRegistry(DefaultRegistryConfig{
		Store:                 st,
		Gate:                  gate,
		Secrets:               sec,
		ClaudeBinaryPath:      "/nonexistent-claude-bin",
		CodexBinaryPath:       "/nonexistent-codex-bin",
		AntigravityBinaryPath: "/nonexistent-agy-bin",
		OllamaBaseURL:         "http://127.0.0.1:1",
	})
	names := reg.Names()
	wantNames := []string{RunnerClaudeCode, RunnerClaudeAPI, RunnerOllama, RunnerOpenAI, RunnerCodex, RunnerAntigravity}
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("unexpected default registry names: got %v want %v", names, wantNames)
	}
	infos := reg.ListInfo(ctx)
	if len(infos) != 6 {
		t.Fatalf("expected 6 RunnerInfo entries, got %d", len(infos))
	}
	if r, ok := reg.Get(RunnerClaudeAPI); !ok || r.Name() != RunnerClaudeAPI {
		t.Fatalf("Registry.Get(claudeapi) failed")
	}

	// 5. FakeRunner: golden stream-json fixture, private/ deletion, drift, latency cancel, and Complete.
	armABytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "trace", "arm_a_stream.jsonl"))
	if err != nil {
		t.Fatalf("read arm_a_stream.jsonl: %v", err)
	}
	fake := NewFakeRunner(
		FakeScript{
			StreamJSON: armABytes,
			WrittenFiles: map[string][]byte{
				"report.html":        []byte("<html>ok</html>"),
				"private/secret.txt": []byte("FAKE_PRIVATE"),
			},
			ContextTurns: []store.RunContextTurn{{TurnSeq: 1, SystemPromptHash: store.HashBytes([]byte("sys")), MessagesBlob: store.HashBytes([]byte("[]")), SegmentsJSON: "[]"}},
			PID:          4242,
		},
		FakeScript{
			Latency: 5 * time.Second,
		},
	)
	fake.Store = st
	fake.Gate = gate

	fakePrep, err := fake.Prepare(ctx, RunSpec{
		SlotDir:   filepath.Join(t.TempDir(), "slot-fake"),
		DataClass: store.ClassShareable,
		Model:     "claude-sonnet-4-6",
		Message:   "Generate report.html",
		AllowList: &trace.AllowListCheck{
			ExpectedCWD:    "/slot/work",
			AllowedSkills:  []string{"sample-chart-skill"},
			AllowedPlugins: []string{"sample-chart-skill"},
		},
	})
	if err != nil {
		t.Fatalf("FakeRunner Prepare: %v", err)
	}
	fakeRes, err := fake.Run(ctx, fakePrep, nil)
	if err != nil || fakeRes.Status != StatusPassed || len(fakeRes.Steps) != 8 {
		t.Fatalf("unexpected FakeRunner golden result: status=%s steps=%d err=%v", fakeRes.Status, len(fakeRes.Steps), err)
	}
	if _, leaked := fakeRes.WrittenFiles["private/secret.txt"]; leaked {
		t.Fatalf("FakeRunner leaked private/secret.txt")
	}
	if string(fakeRes.WrittenFiles["report.html"]) != "<html>ok</html>" {
		t.Fatalf("expected FakeRunner report.html")
	}

	// Version drift detection on FakeRunner.
	fake.SetVersion("fake-2.0.0")
	fakePrep2, err := fake.Prepare(ctx, RunSpec{
		SlotDir:   filepath.Join(t.TempDir(), "slot-fake-2"),
		DataClass: store.ClassShareable,
		Model:     "claude-sonnet-4-6",
		Message:   "slow",
	})
	if err != nil {
		t.Fatalf("FakeRunner Prepare 2: %v", err)
	}
	if drifted, _ := CheckFingerprintDrift(fakePrep.Environment, fakePrep2.Environment); !drifted {
		t.Fatalf("expected FakeRunner version bump to trigger fingerprint drift")
	}

	// Cancel latency script.
	cCtx, cCancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cCancel()
	cancelRes, err := fake.Run(cCtx, fakePrep2, nil)
	if err != nil || cancelRes.Status != StatusCancelled {
		t.Fatalf("expected FakeRunner cancelled status, got status=%s err=%v", cancelRes.Status, err)
	}

	// FakeRunner DirectModelClient.Complete.
	comp, err := fake.Complete(ctx, DirectRequest{Model: "fake-judge", UserPrompt: "judge this"})
	if err != nil || comp.AnsweredModel != "fake-judge" || len(fake.RecordedDirectCalls()) != 1 {
		t.Fatalf("unexpected FakeRunner Complete: %+v err=%v", comp, err)
	}
}

// TestPackageImportBoundary statically enforces F-18 and F-32:
// internal/runners may ONLY import stdlib + internal/{osx,secrets,store,egress,capture,trace}.
// It MUST NEVER import internal/review, internal/plugins, internal/engine, or internal/api.
func TestPackageImportBoundary(t *testing.T) {
	allowedInternal := map[string]bool{
		"github.com/0xmhha/zoorompt/internal/osx":     true,
		"github.com/0xmhha/zoorompt/internal/secrets": true,
		"github.com/0xmhha/zoorompt/internal/store":   true,
		"github.com/0xmhha/zoorompt/internal/egress":  true,
		"github.com/0xmhha/zoorompt/internal/capture": true,
		"github.com/0xmhha/zoorompt/internal/trace":   true,
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("ParseFile %s: %v", e.Name(), err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(path, "github.com/0xmhha/zoorompt/") {
				if !allowedInternal[path] {
					t.Errorf("IMPORT BOUNDARY VIOLATION (F-18/F-32): %s imports forbidden package %q", e.Name(), path)
				}
			}
		}
	}
}

type runnerRoundTripFunc func(*http.Request) (*http.Response, error)

func (f runnerRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestClaudeCodePermissionPromptsAPIKeyHelperAndSpikeABaseline verifies:
//   - --permission-prompts none is emitted alongside --permission-mode dontAsk (02-design.md §5.2)
//   - controlled auth_mode=api_key_helper works without Keychain AnthropicAPIKey, writes 0600 settings.json,
//     passes --settings, rejects empty helper (D-09), and rejects embedded live secrets (N-08)
//   - Spike A built-in baseline (DefaultClaudeBuiltinBaseline) prevents false-positive isolation_unexpected_skill
//     while rogue user skills still fail as env_failed (F-05)
func TestClaudeCodePermissionPromptsAPIKeyHelperAndSpikeABaseline(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	// Verify DefaultClaudeBuiltinBaseline returns fresh copies of the 28 skills & 14 cc-plugin-* entries (Claude Code 2.1.357).
	base1 := DefaultClaudeBuiltinBaseline()
	if base1.CLIVersion != "2.1.357" || len(base1.Skills) != 28 || len(base1.Plugins) != 14 {
		t.Fatalf("unexpected DefaultClaudeBuiltinBaseline: version=%q skills=%d plugins=%d", base1.CLIVersion, len(base1.Skills), len(base1.Plugins))
	}
	base1.Skills[0] = "MUTATED"
	base2 := DefaultClaudeBuiltinBaseline()
	if base2.Skills[0] == "MUTATED" {
		t.Fatalf("DefaultClaudeBuiltinBaseline returned shared backing slice")
	}

	binDir := t.TempDir()
	mockBin := writeExecutableScript(t, binDir, "mock-claude-helper", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.354 (Claude Code)"; exit 0; fi
env > env_dump.txt
printf '%s\n' "$@" > args_dump.txt
CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":["sample-skill","deep-research","dataviz","code-review"],"plugins":["sample-skill","cc-plugin-builtin","cc-plugin-dataviz"],"tools":["Read"],"mcp_servers":[],"memory_paths":null,"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"helper ok"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"helper ok","num_turns":1,"duration_ms":100,"total_cost_usd":0.001,"usage":{"input_tokens":20,"output_tokens":10},"modelUsage":{"claude-sonnet-4-6":{"inputTokens":20,"outputTokens":10}},"permission_denials":[]}\n'
`)

	// Intentionally leave Keychain EMPTY (zero secrets.AnthropicAPIKey).
	r := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath: mockBin,
		Store:      st,
		Gate:       gate,
		Secrets:    sec,
	})

	// 1. Controlled api_key_helper with EMPTY helper MUST fail with ErrAPIKeyRequiredForControlled (D-09).
	if _, err := r.Prepare(ctx, RunSpec{
		SlotDir:  filepath.Join(t.TempDir(), "slot-empty-helper"),
		Mode:     ModeControlled,
		AuthMode: AuthModeAPIKeyHelper,
		Model:    "claude-sonnet-4-6",
		Message:  "hi",
	}); !errors.Is(err, ErrAPIKeyRequiredForControlled) {
		t.Fatalf("D-09 violation: expected ErrAPIKeyRequiredForControlled for empty api_key_helper, got %v", err)
	}

	// 2. Reject raw live API key mistakenly provided as apiKeyHelper (N-08).
	if _, err := r.Prepare(ctx, RunSpec{
		SlotDir:      filepath.Join(t.TempDir(), "slot-secret-helper"),
		Mode:         ModeControlled,
		AuthMode:     AuthModeAPIKeyHelper,
		APIKeyHelper: "sk-ant-api" + "03-LEAKEDKEYVALUE1234567890abcdef",
		Model:        "claude-sonnet-4-6",
		Message:      "hi",
	}); !errors.Is(err, egress.ErrSecretDetected) {
		t.Fatalf("N-08 violation: expected ErrSecretDetected for raw key in APIKeyHelper, got %v", err)
	}

	// 3. Controlled api_key_helper with non-empty helper path succeeds WITHOUT Keychain AnthropicAPIKey!
	helperCmd := filepath.Join(binDir, "my-key-helper.sh")
	prep, err := r.Prepare(ctx, RunSpec{
		SlotDir:      filepath.Join(t.TempDir(), "slot-ok-helper"),
		DataClass:    store.ClassShareable,
		Mode:         ModeControlled,
		AuthMode:     AuthModeAPIKeyHelper,
		APIKeyHelper: helperCmd,
		Model:        "claude-sonnet-4-6",
		SystemPrompt: "Be terse.",
		Message:      "hello",
		PromptFiles: map[string][]byte{
			"SKILL.md": []byte("---\nname: sample-skill\n---\nInstructions\n"),
		},
	})
	if err != nil {
		t.Fatalf("Prepare controlled api_key_helper failed without Keychain key: %v", err)
	}

	wantSettingsPath := filepath.Join(prep.HomeDir, ".claude", "settings.json")
	if prep.SettingsFile != wantSettingsPath {
		t.Fatalf("expected SettingsFile=%q, got %q", wantSettingsPath, prep.SettingsFile)
	}
	settingsRaw, err := os.ReadFile(prep.SettingsFile)
	if err != nil {
		t.Fatalf("read generated settings.json: %v", err)
	}
	var settingsObj map[string]string
	if err := json.Unmarshal(settingsRaw, &settingsObj); err != nil {
		t.Fatalf("unmarshal settings.json: %v", err)
	}
	if settingsObj["apiKeyHelper"] != helperCmd {
		t.Fatalf("expected settings.json apiKeyHelper=%q, got %+v", helperCmd, settingsObj)
	}
	info, err := os.Stat(prep.SettingsFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected settings.json mode 0600, got %v (err=%v)", info.Mode().Perm(), err)
	}

	// Verify BuildArgs includes --permission-prompts none, --bare, and --settings <settings.json>.
	args := r.BuildArgs(prep)
	joinedArgs := strings.Join(args, " ")
	for _, pair := range []string{
		"--permission-mode dontAsk",
		"--permission-prompts none",
		"--settings " + prep.SettingsFile,
		"--bare",
	} {
		if !strings.Contains(joinedArgs, pair) {
			t.Errorf("BuildArgs missing %q: %s", pair, joinedArgs)
		}
	}

	// Verify BuildEnv does NOT inject ANTHROPIC_API_KEY when auth_mode == api_key_helper.
	for _, kv := range r.BuildEnv(prep, "") {
		if strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			t.Fatalf("unexpected ANTHROPIC_API_KEY in api_key_helper env: %s", kv)
		}
	}

	// Run end-to-end: Spike A built-in skills/plugins + auto-discovered sample-skill MUST PASS!
	res, err := r.Run(ctx, prep, nil)
	if err != nil {
		t.Fatalf("Run controlled api_key_helper: %v", err)
	}
	if res.Status != StatusPassed || res.FinalReply != "helper ok" {
		t.Fatalf("expected StatusPassed with Spike A built-in baseline + api_key_helper, got status=%s envFail=%q err=%v",
			res.Status, res.EnvFailureReason, res.Err)
	}

	// 4. Default helper on ClaudeCodeConfig also works without RunSpec.APIKeyHelper.
	rCfgHelper := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath:   mockBin,
		APIKeyHelper: helperCmd,
		Store:        st,
		Gate:         gate,
		Secrets:      sec,
	})
	prepCfg, err := rCfgHelper.Prepare(ctx, RunSpec{
		SlotDir:  filepath.Join(t.TempDir(), "slot-cfg-helper"),
		Mode:     ModeControlled,
		AuthMode: AuthModeAPIKeyHelper,
		Model:    "claude-sonnet-4-6",
		Message:  "hi",
	})
	if err != nil || prepCfg.SettingsFile == "" {
		t.Fatalf("expected ClaudeCodeConfig.APIKeyHelper fallback to work, err=%v settings=%q", err, prepCfg.SettingsFile)
	}

	// 5. ExcludeBuiltinBaseline: true rejects even Spike A built-in skills as env_failed.
	strictPrep, err := r.Prepare(ctx, RunSpec{
		SlotDir:                filepath.Join(t.TempDir(), "slot-no-baseline"),
		DataClass:              store.ClassShareable,
		Mode:                   ModeHarness,
		Model:                  "claude-sonnet-4-6",
		Message:                "hi",
		ExcludeBuiltinBaseline: true,
		AllowList: &trace.AllowListCheck{
			AllowedSkills:  []string{"sample-skill"},
			AllowedPlugins: []string{"sample-skill"},
		},
	})
	if err != nil {
		t.Fatalf("Prepare strict no-baseline: %v", err)
	}
	strictRes, err := r.Run(ctx, strictPrep, nil)
	if err != nil {
		t.Fatalf("Run strict no-baseline: %v", err)
	}
	if strictRes.Status != StatusEnvFailed || !strings.Contains(strictRes.EnvFailureReason, "isolation_unexpected_skill:") {
		t.Fatalf("expected env_failed when ExcludeBuiltinBaseline=true, got status=%s reason=%q", strictRes.Status, strictRes.EnvFailureReason)
	}
}

// TestOpenAIReasoningEffortSerialization verifies that OpenAIRunner sends "reasoning_effort"
// in both Run and Complete when Effort is non-empty and omits it when empty (F-07, F-48).
func TestOpenAIReasoningEffortSerialization(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	const openaiKey = "sk-proj-" + "EFFORTTESTKEY1234567890abcdefghij"
	if err := sec.Set(ctx, secrets.OpenAIAPIKey, secrets.NewValue([]byte(openaiKey))); err != nil {
		t.Fatalf("sec.Set openai: %v", err)
	}

	var mu sync.Mutex
	var capturedBodies []map[string]any
	httpClient := &http.Client{
		Transport: runnerRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			var obj map[string]any
			if err := json.Unmarshal(raw, &obj); err != nil {
				t.Errorf("unmarshal openai request body: %v", err)
			}
			mu.Lock()
			capturedBodies = append(capturedBodies, obj)
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"chatcmpl_eff","model":"o3-mini","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)),
			}, nil
		}),
	}

	oa := NewOpenAIRunner(OpenAIConfig{
		Store:      st,
		Gate:       gate,
		Secrets:    sec,
		BaseURL:    "https://api.openai.example",
		HTTPClient: httpClient,
	})

	// 1. Run with Effort="high" -> reasoning_effort present.
	prepHigh, err := oa.Prepare(ctx, RunSpec{
		DataClass: store.ClassShareable,
		Mode:      ModeControlled,
		Model:     "o3-mini",
		Effort:    "high",
		Message:   "Solve puzzle",
	})
	if err != nil {
		t.Fatalf("Prepare high: %v", err)
	}
	if res, err := oa.Run(ctx, prepHigh, nil); err != nil || res.Status != StatusPassed {
		t.Fatalf("Run high: status=%s err=%v resErr=%v", res.Status, err, res.Err)
	}

	// 2. Run with Effort="" -> reasoning_effort omitted.
	prepEmpty, err := oa.Prepare(ctx, RunSpec{
		DataClass: store.ClassShareable,
		Mode:      ModeControlled,
		Model:     "o3-mini",
		Effort:    "",
		Message:   "Simple hello",
	})
	if err != nil {
		t.Fatalf("Prepare empty: %v", err)
	}
	if res, err := oa.Run(ctx, prepEmpty, nil); err != nil || res.Status != StatusPassed {
		t.Fatalf("Run empty: status=%s err=%v resErr=%v", res.Status, err, res.Err)
	}

	// 3. Complete with Effort="low" -> reasoning_effort present.
	if _, err := oa.Complete(ctx, DirectRequest{
		Model:      "o3-mini",
		Effort:     "low",
		UserPrompt: "Review briefly",
		Purpose:    egress.PurposeReview,
		DataClass:  store.ClassShareable,
	}); err != nil {
		t.Fatalf("Complete low: %v", err)
	}

	// 4. Complete with Effort="" -> reasoning_effort omitted.
	if _, err := oa.Complete(ctx, DirectRequest{
		Model:      "o3-mini",
		Effort:     "   ",
		UserPrompt: "Review default",
		Purpose:    egress.PurposeReview,
		DataClass:  store.ClassShareable,
	}); err != nil {
		t.Fatalf("Complete empty: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedBodies) != 4 {
		t.Fatalf("expected 4 captured OpenAI requests, got %d", len(capturedBodies))
	}
	if got := capturedBodies[0]["reasoning_effort"]; got != "high" {
		t.Errorf("Run(Effort=high): reasoning_effort=%v, want \"high\"", got)
	}
	if _, exists := capturedBodies[1]["reasoning_effort"]; exists {
		t.Errorf("Run(Effort=\"\"): expected reasoning_effort omitted, got %v", capturedBodies[1]["reasoning_effort"])
	}
	if got := capturedBodies[2]["reasoning_effort"]; got != "low" {
		t.Errorf("Complete(Effort=low): reasoning_effort=%v, want \"low\"", got)
	}
	if _, exists := capturedBodies[3]["reasoning_effort"]; exists {
		t.Errorf("Complete(Effort=\"   \"): expected reasoning_effort omitted, got %v", capturedBodies[3]["reasoning_effort"])
	}
}

// TestOllamaListLocalModels verifies OllamaRunner.ListLocalModels queries GET /api/tags
// strictly through Gate.DoLoopbackHTTP (D-10d) and returns arbitrary local models cleanly.
func TestOllamaListLocalModels(t *testing.T) {
	ctx := context.Background()
	st, _, _, _ := newTestDeps(t)

	// 1. Non-loopback host is rejected fail-closed before dialing (D-10d).
	gateDefault := egress.NewGate(st, nil, nil)
	nonLoopback := NewOllamaRunner(OllamaConfig{
		BaseURL: "http://93.184.216.34:11434",
		Store:   st,
		Gate:    gateDefault,
	})
	if _, err := nonLoopback.ListLocalModels(ctx); !errors.Is(err, egress.ErrNonLoopbackAddress) {
		t.Fatalf("D-10d violation: expected ErrNonLoopbackAddress on public IP, got %v", err)
	}

	// 2. Deterministic parser & Gate.DoLoopbackHTTP wiring via in-memory Transport (sandbox-safe).
	gateRT := egress.NewGate(st, nil, nil)
	var sawMethod, sawPath string
	gateRT.LoopbackClient.Transport = runnerRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		sawMethod = r.Method
		sawPath = r.URL.Path
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{
				"models": [
					{"name": "gemma3:latest", "model": "gemma3:latest"},
					{"name": "phi4:14b", "model": "phi4:14b"},
					{"name": "", "model": "my-custom-modelfile:v2"},
					{"name": "gemma3:latest", "model": "gemma3:latest"}
				]
			}`)),
		}, nil
	})
	rtRunner := NewOllamaRunner(OllamaConfig{
		BaseURL: "http://127.0.0.1:11434",
		Store:   st,
		Gate:    gateRT,
	})
	models, err := rtRunner.ListLocalModels(ctx)
	if err != nil {
		t.Fatalf("ListLocalModels via RoundTripper: %v", err)
	}
	if sawMethod != http.MethodGet || sawPath != "/api/tags" {
		t.Fatalf("expected GET /api/tags, got %s %s", sawMethod, sawPath)
	}
	want := []string{"gemma3:latest", "phi4:14b", "my-custom-modelfile:v2"}
	if strings.Join(models, ",") != strings.Join(want, ",") {
		t.Fatalf("ListLocalModels = %v, want %v", models, want)
	}

	// 3. Invalid JSON and empty models array handling in parser.
	if empty, err := parseOllamaTagsResponse([]byte(`{"models":[]}`)); err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice on empty models, got %v (err=%v)", empty, err)
	}
	if _, err := parseOllamaTagsResponse([]byte(`{bad json`)); err == nil {
		t.Fatalf("expected error on invalid /api/tags JSON")
	}

	// 4. Live loopback httptest.NewServer check (skips cleanly if sandbox forbids loopback bind/connect).
	t.Run("live_loopback_httptest", func(t *testing.T) {
		ln, listenErr := net.Listen("tcp4", "127.0.0.1:0")
		if listenErr != nil {
			t.Skipf("skipping live loopback httptest check in sandboxed environment: %v", listenErr)
		}
		srv := &httptest.Server{
			Listener: ln,
			Config: &http.Server{
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.Path != "/api/tags" {
						http.NotFound(w, r)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"models":[{"name":"gemma3:4b"},{"name":"phi4:latest"},{"name":"acme-prompt-eval:dev"}]}`))
				}),
			},
		}
		srv.Start()
		defer srv.Close()

		liveRunner := NewOllamaRunner(OllamaConfig{
			BaseURL: srv.URL,
			Store:   st,
			Gate:    gateDefault,
		})
		liveModels, err := liveRunner.ListLocalModels(ctx)
		if err != nil {
			if strings.Contains(err.Error(), "operation not permitted") {
				t.Skipf("skipping live loopback connect in sandboxed environment: %v", err)
			}
			t.Fatalf("ListLocalModels via live loopback server: %v", err)
		}
		wantLive := []string{"gemma3:4b", "phi4:latest", "acme-prompt-eval:dev"}
		if strings.Join(liveModels, ",") != strings.Join(wantLive, ",") {
			t.Fatalf("live ListLocalModels = %v, want %v", liveModels, wantLive)
		}
	})
}

func TestResolveBinaryPathAndSafeDefaultPATH(t *testing.T) {
	tmp := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	localBin := filepath.Join(fakeHome, ".local", "bin")
	shimDir := filepath.Join(tmp, "cmux-cli-shims")
	cmuxAppDir := filepath.Join(tmp, "cmux.app", "Contents", "Resources", "bin")
	for _, d := range []string{localBin, shimDir, cmuxAppDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	shimAgy := writeExecutableScript(t, shimDir, "agy", "#!/bin/sh\necho shim\n")
	_ = writeExecutableScript(t, cmuxAppDir, "agy", "#!/bin/sh\necho cmux\n")
	realAgy := writeExecutableScript(t, localBin, "agy", "#!/bin/sh\necho 1.6.3\n")
	realClaude := writeExecutableScript(t, localBin, "claude", "#!/bin/sh\necho 2.1.357\n")

	t.Setenv("HOME", fakeHome)
	t.Setenv("PATH", cmuxAppDir+string(os.PathListSeparator)+shimDir+string(os.PathListSeparator)+"/usr/bin:/bin")

	// 1. Prefers real ~/.local/bin/agy over cmux.app & cmux-cli-shims ahead on PATH.
	if got := ResolveBinaryPath("agy", ""); got != realAgy {
		t.Fatalf("ResolveBinaryPath(agy) = %q, want real %q (not shim %q)", got, realAgy, shimAgy)
	}
	// 2. Finds ~/.local/bin/claude even when ~/.local/bin is absent from PATH.
	if got := ResolveBinaryPath("claude", ""); got != realClaude {
		t.Fatalf("ResolveBinaryPath(claude) = %q, want %q", got, realClaude)
	}
	// 3. Explicit path override is honored verbatim even if nonexistent.
	if got := ResolveBinaryPath("claude", "/custom/explicit/claude"); got != "/custom/explicit/claude" {
		t.Fatalf("ResolveBinaryPath(explicit override) = %q", got)
	}
	// 4. Falls back to shim if ONLY a shim exists.
	shimOnly := writeExecutableScript(t, shimDir, "shimonlytool", "#!/bin/sh\necho ok\n")
	if got := ResolveBinaryPath("shimonlytool", ""); got != shimOnly {
		t.Fatalf("ResolveBinaryPath(shimonlytool) = %q, want %q", got, shimOnly)
	}
	// 5. safeDefaultPATH appends $HOME/.local/bin, /opt/homebrew/bin, /usr/local/bin when absent.
	p := safeDefaultPATH()
	for _, want := range []string{localBin, "/opt/homebrew/bin", "/usr/local/bin"} {
		if !strings.Contains(p, want) {
			t.Errorf("safeDefaultPATH missing %q: %s", want, p)
		}
	}
}

func TestVerifyAnsweredModelsAliasFamilies(t *testing.T) {
	cases := []struct {
		name     string
		req      string
		answered []string
		mismatch bool
	}{
		{"exact_match", "claude-sonnet-4-6", []string{"claude-sonnet-4-6"}, false},
		{"sonnet_alias_5_6", "sonnet", []string{"claude-sonnet-5-6"}, false},
		{"opus_alias_5_0", "opus", []string{"claude-opus-5-0"}, false},
		{"haiku_alias_4_5", "haiku", []string{"claude-haiku-4-5"}, false},
		{"sonnet_legacy_3_7", "sonnet", []string{"claude-3-7-sonnet-20250219"}, false},
		{"neon_alias", "neon", []string{"gemini-4-neon-high"}, false},
		{"hydrogen_alias", "hydrogen", []string{"gemini-4-hydrogen-low"}, false},
		{"carbon_alias", "carbon", []string{"gemini-4-carbon-high"}, false},
		{"family_prefix_neon", "gemini-4-neon", []string{"gemini-4-neon-xhigh"}, false},
		{"date_pinned_snapshot", "claude-sonnet-4-6", []string{"claude-sonnet-4-6-20260501"}, false},
		{"mismatch_opus_vs_sonnet", "opus", []string{"claude-sonnet-5-6"}, true},
		{"mismatch_sonnet_vs_haiku", "sonnet", []string{"claude-haiku-4-5"}, true},
		{"mismatch_neon_vs_hydrogen", "neon", []string{"gemini-4-hydrogen-low"}, true},
		{"mismatch_gpt4o_vs_mini", "gpt-4o", []string{"gpt-4o-mini"}, true},
		{"mismatch_concrete_claude", "claude-sonnet-4-6", []string{"claude-haiku-4-5"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := verifyAnsweredModels(tc.req, tc.answered)
			if got != tc.mismatch {
				t.Errorf("verifyAnsweredModels(%q, %v) = %v, want %v", tc.req, tc.answered, got, tc.mismatch)
			}
		})
	}
}

func TestClaudeCodeSkillAutoWrapPlainPromptAndOAuthHome(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	binDir := t.TempDir()
	mockClaude := writeExecutableScript(t, binDir, "mock-claude-21357", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.357 (Claude Code)"; exit 0; fi
printf '%s\n' "$@" > args_dump.txt
CWD_NOW=$(pwd)
printf '{"type":"system","subtype":"init","claude_code_version":"2.1.357","model":"claude-sonnet-5-6","skills":["my-bare-skill","design-sync","verify","eval-builder"],"plugins":[{"name":"cc-plugin-agents-md","path":"builtin","source":"cc-plugin-agents-md@builtin"},{"name":"cc-plugin-verbs","path":"builtin","source":"cc-plugin-verbs@builtin"},{"name":"my-bare-skill","path":"/slot/plugin","source":"local"}],"tools":["Read"],"mcp_servers":[],"memory_paths":null,"cwd":"%s"}\n' "$CWD_NOW"
printf '{"type":"assistant","message":{"model":"claude-sonnet-5-6","content":[{"type":"text","text":"wrapped ok"}]}}\n'
printf '{"type":"result","subtype":"success","is_error":false,"result":"wrapped ok","num_turns":1,"duration_ms":120,"total_cost_usd":0.001,"usage":{"input_tokens":50,"output_tokens":10},"modelUsage":{"claude-sonnet-5-6":{"inputTokens":50,"outputTokens":10}},"permission_denials":[]}\n'
`)

	runner := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath: mockClaude,
		Store:      st,
		Gate:       gate,
		Secrets:    sec,
	})

	// 1. Bare SKILL.md WITHOUT YAML frontmatter and WITHOUT .claude-plugin/plugin.json is auto-wrapped!
	skillPrep, err := runner.Prepare(ctx, RunSpec{
		SlotDir:         filepath.Join(t.TempDir(), "slot-bare-skill"),
		DataClass:       store.ClassShareable,
		Mode:            ModeHarness,
		AuthMode:        AuthModeOAuth,
		Model:           "sonnet",
		PromptVersionID: "my-bare-skill",
		PromptFiles: map[string][]byte{
			"SKILL.md": []byte("# Bare Skill\nAlways answer concisely.\n"),
		},
		Message: "Run skill",
	})
	if err != nil {
		t.Fatalf("Prepare bare SKILL.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(skillPrep.PluginDir, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatalf("expected auto-wrapped .claude-plugin/plugin.json: %v", err)
	}
	wrappedSkillBytes, err := os.ReadFile(filepath.Join(skillPrep.PluginDir, "skills", "my-bare-skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("expected auto-wrapped skills/my-bare-skill/SKILL.md: %v", err)
	}
	if !strings.Contains(string(wrappedSkillBytes), "name: my-bare-skill") {
		t.Fatalf("expected auto-prepended frontmatter in wrapped SKILL.md, got:\n%s", string(wrappedSkillBytes))
	}

	// Live 2.1.357 alias model "sonnet" -> "claude-sonnet-5-6" + @builtin plugins + 2.1.357 built-in skills PASS!
	skillRes, err := runner.Run(ctx, skillPrep, nil)
	if err != nil {
		t.Fatalf("Run bare SKILL.md: %v", err)
	}
	if skillRes.Status != StatusPassed || skillRes.ModelMismatch {
		t.Fatalf("expected StatusPassed & ModelMismatch=false, got status=%s mismatch=%v envFail=%q err=%v",
			skillRes.Status, skillRes.ModelMismatch, skillRes.EnvFailureReason, skillRes.Err)
	}

	// 2. Plain prompt.md (no SKILL.md, no plugin manifest) uses --append-system-prompt-file and omits --plugin-dir!
	plainPrep, err := runner.Prepare(ctx, RunSpec{
		SlotDir:   filepath.Join(t.TempDir(), "slot-plain-prompt"),
		DataClass: store.ClassShareable,
		Mode:      ModeHarness,
		AuthMode:  AuthModeOAuth,
		Model:     "sonnet",
		PromptFiles: map[string][]byte{
			"prompt.md": []byte("You are a strict SQL reviewer."),
		},
		Message: "Review SELECT 1;",
	})
	if err != nil {
		t.Fatalf("Prepare plain prompt.md: %v", err)
	}
	if plainPrep.PluginDir != "" {
		t.Fatalf("expected empty PluginDir for plain prompt.md, got %q", plainPrep.PluginDir)
	}
	if plainPrep.AppendSystemPromptFile == "" {
		t.Fatalf("expected AppendSystemPromptFile to be written for plain prompt.md")
	}
	plainArgs := strings.Join(runner.BuildArgs(plainPrep), " ")
	if strings.Contains(plainArgs, "--plugin-dir") {
		t.Errorf("plain prompt.md should not pass --plugin-dir: %s", plainArgs)
	}
	if !strings.Contains(plainArgs, "--append-system-prompt-file "+plainPrep.AppendSystemPromptFile) {
		t.Errorf("plain prompt.md missing --append-system-prompt-file: %s", plainArgs)
	}

	// 3. BuildEnv OAuth real-HOME detection vs IsolateOAuthHome vs api_key isolation.
	fakeRealHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeRealHome, ".claude.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatalf("write fake .claude.json: %v", err)
	}
	t.Setenv("HOME", fakeRealHome)
	t.Setenv("USER", "testuser")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-api"+"03-MUSTNOTLEAKINTOOAUTHENV00000")

	oauthEnv := strings.Join(runner.BuildEnv(plainPrep, ""), "\n")
	if !strings.Contains(oauthEnv, "HOME="+fakeRealHome) || !strings.Contains(oauthEnv, "USER=testuser") {
		t.Fatalf("expected OAuth BuildEnv to pass real HOME + USER, got:\n%s", oauthEnv)
	}
	if strings.Contains(oauthEnv, "CLAUDE_CONFIG_DIR=") || strings.Contains(oauthEnv, "MUSTNOTLEAK") {
		t.Fatalf("OAuth BuildEnv should omit CLAUDE_CONFIG_DIR and never inherit parent secrets:\n%s", oauthEnv)
	}

	isolatedRunner := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath:       mockClaude,
		IsolateOAuthHome: true,
		Gate:             gate,
	})
	isoEnv := strings.Join(isolatedRunner.BuildEnv(plainPrep, ""), "\n")
	if !strings.Contains(isoEnv, "HOME="+plainPrep.HomeDir) || !strings.Contains(isoEnv, "CLAUDE_CONFIG_DIR="+filepath.Join(plainPrep.HomeDir, ".claude")) {
		t.Fatalf("IsolateOAuthHome=true should force isolated slot HOME & CLAUDE_CONFIG_DIR, got:\n%s", isoEnv)
	}
}

func TestAntigravityOAuthSymlinkSkillWrapAndLive163Run(t *testing.T) {
	ctx := context.Background()
	st, gate, _, _ := newTestDeps(t)

	// Set up a synthetic REAL HOME with an antigravity-oauth-token file (and verify it is symlinked, never copied/logged).
	fakeRealHome := t.TempDir()
	tokenDir := filepath.Join(fakeRealHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(tokenDir, 0o700); err != nil {
		t.Fatalf("mkdir tokenDir: %v", err)
	}
	srcToken := filepath.Join(tokenDir, "antigravity-oauth-token")
	if err := os.WriteFile(srcToken, []byte("synthetic-oauth-marker-not-read"), 0o600); err != nil {
		t.Fatalf("write synthetic token: %v", err)
	}
	t.Setenv("HOME", fakeRealHome)

	binDir := t.TempDir()
	mockAgy163 := writeExecutableScript(t, binDir, "mock-agy-163", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "agy 1.6.3"; exit 0; fi
CWD_NOW=$(pwd)
printf '{"event":"init","conversation_id":"conv-live-1","init":{"model":"gemini-4-hydrogen-low","cwd":"%s","tools":["Read"]}}\n' "$CWD_NOW"
cat <<'EOF'
{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"OK","duration_seconds":1.9,"usage":{"input_tokens":13405,"output_tokens":12,"thinking_tokens":10,"cache_read_tokens":0,"total_tokens":13417}}}
{"event":"result","result":{"status":"SUCCESS","response":"OK\n","duration_seconds":1.95,"num_turns":1,"usage":{"input_tokens":13405,"output_tokens":12,"thinking_tokens":10,"cache_read_tokens":0,"total_tokens":13417}}}
EOF
`)

	runner := NewAntigravityRunner(AntigravityConfig{
		BinaryPath: mockAgy163,
		Store:      st,
		Gate:       gate,
	})

	prep, err := runner.Prepare(ctx, RunSpec{
		SlotDir:         filepath.Join(t.TempDir(), "slot-agy-163"),
		DataClass:       store.ClassShareable,
		Mode:            ModeHarness,
		AuthMode:        AuthModeOAuth,
		Model:           "hydrogen",
		PromptVersionID: "my-agy-skill",
		PromptFiles: map[string][]byte{
			"SKILL.md": []byte("Always reply OK."),
		},
		Message: "Reply OK",
	})
	if err != nil {
		t.Fatalf("Antigravity Prepare: %v", err)
	}

	// Verify OAuth token was symlinked into isolated slot HOME.
	dstToken := filepath.Join(prep.HomeDir, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	linfo, err := os.Lstat(dstToken)
	if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink at %s, got info=%v err=%v", dstToken, linfo, err)
	}
	target, err := os.Readlink(dstToken)
	if err != nil || target != srcToken {
		t.Fatalf("expected symlink target %q, got %q (err=%v)", srcToken, target, err)
	}

	// Verify bare SKILL.md was auto-wrapped into .antigravity-plugin/plugin.json + skills/<name>/SKILL.md.
	pluginRoot := filepath.Join(prep.HomeDir, ".gemini", "config", "plugins", "my-agy-skill")
	if _, err := os.Stat(filepath.Join(pluginRoot, ".antigravity-plugin", "plugin.json")); err != nil {
		t.Fatalf("expected wrapped .antigravity-plugin/plugin.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginRoot, "skills", "my-agy-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected wrapped skills/my-agy-skill/SKILL.md: %v", err)
	}

	// Verify end-to-end live 1.6.3 NDJSON normalization & alias verification ("hydrogen" <-> "gemini-4-hydrogen-low").
	res, err := runner.Run(ctx, prep, nil)
	if err != nil {
		t.Fatalf("Antigravity Run: %v", err)
	}
	if res.Status != StatusPassed || res.ModelMismatch || res.ModelUnverified {
		t.Fatalf("unexpected 1.6.3 Run result: status=%s mismatch=%v unverified=%v envFail=%q err=%v",
			res.Status, res.ModelMismatch, res.ModelUnverified, res.EnvFailureReason, res.Err)
	}
	if res.FinalReply != "OK" || res.TokensIn != 13405 || res.TokensOut != 12 || res.DurationMS != 1950 {
		t.Fatalf("unexpected 1.6.3 metrics: reply=%q in=%d out=%d dur=%d", res.FinalReply, res.TokensIn, res.TokensOut, res.DurationMS)
	}
}

func TestCLIDirectModelClientComplete(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)
	binDir := t.TempDir()

	// 1. ClaudeCodeRunner.Complete (zero-tool --tools "", --append-system-prompt-file, OAuth, zero API keys).
	ccArgsCapture := filepath.Join(binDir, "cc_direct_args.txt")
	mockCC := writeExecutableScript(t, binDir, "mock-cc-direct", fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then echo "2.1.357"; exit 0; fi
printf '%%s\n' "$@" > %q
cat <<'EOF'
{"type":"system","subtype":"init","claude_code_version":"2.1.357","model":"claude-opus-5-0","skills":[],"plugins":[],"tools":[],"mcp_servers":[],"cwd":"/tmp"}
{"type":"assistant","message":{"model":"claude-opus-5-0","content":[{"type":"text","text":"{\"verdict\":\"pass\"}"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"{\"verdict\":\"pass\"}","num_turns":1,"duration_ms":420,"total_cost_usd":0.005,"usage":{"input_tokens":100,"output_tokens":20},"modelUsage":{"claude-opus-5-0":{"inputTokens":100,"outputTokens":20}},"permission_denials":[]}
EOF
`, ccArgsCapture))

	ccRunner := NewClaudeCodeRunner(ClaudeCodeConfig{
		BinaryPath:       mockCC,
		IsolateOAuthHome: true,
		Store:            st,
		Gate:             gate,
		Secrets:          sec, // intentionally EMPTY keychain -> proves zero API keys needed!
	})

	ccResp, err := ccRunner.Complete(ctx, DirectRequest{
		Model:        "opus",
		Effort:       "high",
		SystemPrompt: "Return strict JSON verdict.",
		UserPrompt:   "Evaluate response quality.",
		Purpose:      egress.PurposeReview,
		DataClass:    store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("ClaudeCodeRunner.Complete: %v", err)
	}
	if ccResp.Text != `{"verdict":"pass"}` || ccResp.AnsweredModel != "claude-opus-5-0" || ccResp.TokensIn != 100 {
		t.Fatalf("unexpected ClaudeCode Complete response: %+v", ccResp)
	}
	rawCCArgs, err := os.ReadFile(ccArgsCapture)
	if err != nil {
		t.Fatalf("read captured cc args: %v", err)
	}
	ccArgsStr := string(rawCCArgs)
	for _, want := range []string{"--tools", "--output-format", "stream-json", "--append-system-prompt-file", "--strict-mcp-config", "--no-session-persistence", "--model", "opus"} {
		if !strings.Contains(ccArgsStr, want) {
			t.Errorf("ClaudeCode.Complete missing arg %q:\n%s", want, ccArgsStr)
		}
	}

	// Event-triggered review MUST be blocked by egress.Gate.Prepare!
	if _, err := ccRunner.Complete(ctx, DirectRequest{
		Model:            "opus",
		UserPrompt:       "auto review",
		Purpose:          egress.PurposeReview,
		DataClass:        store.ClassShareable,
		TriggeredByEvent: true,
	}); !errors.Is(err, egress.ErrEgressDenied) {
		t.Fatalf("expected egress.ErrEgressDenied on event-triggered ClaudeCode.Complete, got %v", err)
	}

	// PreAuthorized request with embedded secret MUST still be blocked by INF-15 scan!
	if _, err := ccRunner.Complete(ctx, DirectRequest{
		Model:         "opus",
		UserPrompt:    "leaked key sk-ant-api" + "03-SECRETVALUE1234567890abcdef",
		PreAuthorized: true,
	}); !errors.Is(err, egress.ErrSecretDetected) {
		t.Fatalf("expected egress.ErrSecretDetected on PreAuthorized secret in ClaudeCode.Complete, got %v", err)
	}

	// 2. AntigravityRunner.Complete (agy --no-server --output-format stream-json -p <combined>).
	agyArgsCapture := filepath.Join(binDir, "agy_direct_args.txt")
	mockAgy := writeExecutableScript(t, binDir, "mock-agy-direct", fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then echo "agy 1.6.3"; exit 0; fi
printf '%%s\n' "$@" > %q
cat <<'EOF'
{"event":"init","conversation_id":"conv-d1","init":{"model":"gemini-4-neon-high","cwd":"/tmp","tools":[]}}
{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"{\"score\":9}","duration_seconds":0.8,"usage":{"input_tokens":200,"output_tokens":15,"cache_read_tokens":0,"total_tokens":215}}}
{"event":"result","result":{"status":"SUCCESS","response":"{\"score\":9}\n","duration_seconds":0.85,"num_turns":1,"usage":{"input_tokens":200,"output_tokens":15,"cache_read_tokens":0,"total_tokens":215}}}
EOF
`, agyArgsCapture))

	agyRunner := NewAntigravityRunner(AntigravityConfig{
		BinaryPath: mockAgy,
		Store:      st,
		Gate:       gate,
	})
	agyResp, err := agyRunner.Complete(ctx, DirectRequest{
		Model:        "gemini-4-neon-high",
		Effort:       "medium",
		SystemPrompt: "Score 1-10 as JSON.",
		UserPrompt:   "Grade this output.",
		Purpose:      egress.PurposeJudge,
		DataClass:    store.ClassShareable,
	})
	if err != nil {
		t.Fatalf("AntigravityRunner.Complete: %v", err)
	}
	if agyResp.Text != `{"score":9}` || agyResp.AnsweredModel != "gemini-4-neon-high" || agyResp.TokensIn != 200 || agyResp.DurationMS != 850 {
		t.Fatalf("unexpected Antigravity Complete response: %+v", agyResp)
	}
	rawAgyArgs, err := os.ReadFile(agyArgsCapture)
	if err != nil {
		t.Fatalf("read captured agy args: %v", err)
	}
	agyArgsStr := string(rawAgyArgs)
	for _, want := range []string{"--no-server", "--output-format", "stream-json", "-p", "Score 1-10 as JSON.", "Grade this output.", "--model", "gemini-4-neon-high"} {
		if !strings.Contains(agyArgsStr, want) {
			t.Errorf("Antigravity.Complete missing %q:\n%s", want, agyArgsStr)
		}
	}
	if strings.Contains(agyArgsStr, "--effort") {
		t.Errorf("Antigravity.Complete must omit --effort when model already has effort suffix (gemini-4-neon-high), got:\n%s", agyArgsStr)
	}
	// Row 5: cross-provider judge on local-only data MUST be denied by egress.Gate.Prepare!
	if _, err := agyRunner.Complete(ctx, DirectRequest{
		Model:        "gemini-4-neon-high",
		UserPrompt:   "cross-provider judge on local-only",
		Purpose:      egress.PurposeJudge,
		DataClass:    store.ClassLocalOnly,
		SameProvider: false,
	}); !errors.Is(err, egress.ErrEgressDenied) {
		t.Fatalf("expected egress.ErrEgressDenied on cross-provider local-only judge in Antigravity.Complete, got %v", err)
	}
	// Row 8: event-triggered review MUST be denied by egress.Gate.Prepare!
	if _, err := agyRunner.Complete(ctx, DirectRequest{
		Model:            "gemini-4-neon-high",
		UserPrompt:       "auto review",
		Purpose:          egress.PurposeReview,
		DataClass:        store.ClassShareable,
		TriggeredByEvent: true,
	}); !errors.Is(err, egress.ErrEgressDenied) {
		t.Fatalf("expected egress.ErrEgressDenied on event-triggered review in Antigravity.Complete, got %v", err)
	}
}

func TestRegistryListModelsAndLiveSetBinaryOverride(t *testing.T) {
	ctx := context.Background()
	st, gate, sec, _ := newTestDeps(t)

	binDir := t.TempDir()
	probeCountFile := filepath.Join(binDir, "agy_models_probe_count.txt")
	mockAgyV1 := writeExecutableScript(t, binDir, "mock-agy-v1", fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then echo "agy 1.6.3-v1"; exit 0; fi
echo "1" >> %q
echo "gemini-4-neon-high"
echo "gemini-4-neon-xhigh"
echo "gemini-4-hydrogen-low"
`, probeCountFile))

	mockAgyV2 := writeExecutableScript(t, binDir, "mock-agy-v2", `#!/bin/sh
if [ "$1" = "--version" ]; then echo "agy 1.6.3-v2"; exit 0; fi
echo '["gemini-4-carbon-high","gemini-4-neon-medium"]'
`)

	mockClaudeV1 := writeExecutableScript(t, binDir, "mock-claude-v1", "#!/bin/sh\necho 2.1.357-v1\n")
	mockClaudeV2 := writeExecutableScript(t, binDir, "mock-claude-v2", "#!/bin/sh\necho 2.1.357-v2\n")
	mockCodexV2 := writeExecutableScript(t, binDir, "mock-codex-v2", "#!/bin/sh\necho codex-0.99.0\n")

	// Wire Ollama local models via in-memory Gate transport (sandbox-safe).
	gateRT := egress.NewGate(st, nil, nil)
	gateRT.LoopbackClient.Transport = runnerRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/tags" {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"models":[{"name":"qwen3:8b"},{"name":"gemma3:latest"}]}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"version":"0.6.5"}`)),
		}, nil
	})

	reg := NewDefaultRegistry(DefaultRegistryConfig{
		Store:                 st,
		Gate:                  gateRT,
		Secrets:               sec,
		ClaudeBinaryPath:      mockClaudeV1,
		CodexBinaryPath:       "/nonexistent-codex",
		AntigravityBinaryPath: mockAgyV1,
		OllamaBaseURL:         "http://127.0.0.1:11434",
	})

	// 1. ListInfo includes ResolvedPath for CLI runners.
	infos := reg.ListInfo(ctx)
	infoByName := make(map[string]RunnerInfo, len(infos))
	for _, inf := range infos {
		infoByName[inf.Name] = inf
	}
	if infoByName[RunnerClaudeCode].ResolvedPath != mockClaudeV1 || !infoByName[RunnerClaudeCode].Available {
		t.Fatalf("unexpected claudecode RunnerInfo: %+v", infoByName[RunnerClaudeCode])
	}
	if infoByName[RunnerAntigravity].ResolvedPath != mockAgyV1 || !infoByName[RunnerAntigravity].Available {
		t.Fatalf("unexpected antigravity RunnerInfo: %+v", infoByName[RunnerAntigravity])
	}

	// 2. ListModels: ClaudeCode presets.
	ccModels := reg.ListModels(ctx, RunnerClaudeCode)
	if len(ccModels) < 4 || ccModels[0].ID != "opus" || ccModels[1].ID != "sonnet" {
		t.Fatalf("unexpected claudecode models: %+v", ccModels)
	}

	// 3. ListModels: Antigravity live probe + 60s cache.
	agyModels1 := reg.ListModels(ctx, RunnerAntigravity)
	if len(agyModels1) != 3 || agyModels1[0].ID != "gemini-4-neon-high" || !agyModels1[0].Recommended {
		t.Fatalf("unexpected antigravity live models: %+v", agyModels1)
	}
	agyModels2 := reg.ListModels(ctx, RunnerAntigravity)
	if len(agyModels2) != 3 {
		t.Fatalf("unexpected cached antigravity models: %+v", agyModels2)
	}
	countRaw, _ := os.ReadFile(probeCountFile)
	if lines := strings.Split(strings.TrimSpace(string(countRaw)), "\n"); len(lines) != 1 {
		t.Fatalf("expected agy models probe to be cached for 60s (1 invocation), got %d", len(lines))
	}

	// 4. ListModels: Ollama local discovery.
	ollamaModels := reg.ListModels(ctx, RunnerOllama)
	if len(ollamaModels) != 2 || ollamaModels[0].ID != "qwen3:8b" || ollamaModels[0].Tier != "local" {
		t.Fatalf("unexpected ollama models: %+v", ollamaModels)
	}

	// 5. SetBinaryOverride updates ClaudeCode, Antigravity (invalidating model cache!), and Codex live without restart.
	if err := reg.SetBinaryOverride(RunnerClaudeCode, mockClaudeV2); err != nil {
		t.Fatalf("SetBinaryOverride claudecode: %v", err)
	}
	if err := reg.SetBinaryOverride(RunnerAntigravity, mockAgyV2); err != nil {
		t.Fatalf("SetBinaryOverride antigravity: %v", err)
	}
	if err := reg.SetBinaryOverride(RunnerCodex, mockCodexV2); err != nil {
		t.Fatalf("SetBinaryOverride codex: %v", err)
	}
	if err := reg.SetBinaryOverride("nonexistent-runner", "/bin/true"); !errors.Is(err, ErrRunnerNotFound) {
		t.Fatalf("expected ErrRunnerNotFound, got %v", err)
	}

	infos2 := reg.ListInfo(ctx)
	infoByName2 := make(map[string]RunnerInfo, len(infos2))
	for _, inf := range infos2 {
		infoByName2[inf.Name] = inf
	}
	if infoByName2[RunnerClaudeCode].Version != "2.1.357-v2" || infoByName2[RunnerClaudeCode].ResolvedPath != mockClaudeV2 {
		t.Fatalf("expected live updated claudecode v2, got %+v", infoByName2[RunnerClaudeCode])
	}
	if infoByName2[RunnerAntigravity].Version != "agy 1.6.3-v2" || infoByName2[RunnerAntigravity].ResolvedPath != mockAgyV2 {
		t.Fatalf("expected live updated antigravity v2, got %+v", infoByName2[RunnerAntigravity])
	}
	if infoByName2[RunnerCodex].Version != "codex-0.99.0" || infoByName2[RunnerCodex].ResolvedPath != mockCodexV2 {
		t.Fatalf("expected live updated codex v2, got %+v", infoByName2[RunnerCodex])
	}

	// Antigravity model cache was invalidated by SetBinaryOverride -> probes v2 JSON output!
	agyModelsV2 := reg.ListModels(ctx, RunnerAntigravity)
	if len(agyModelsV2) != 2 || agyModelsV2[0].ID != "gemini-4-carbon-high" {
		t.Fatalf("expected invalidated cache to pick up v2 models, got %+v", agyModelsV2)
	}

	// 6. Antigravity fallback presets when binary fails.
	_ = reg.SetBinaryOverride(RunnerAntigravity, "/nonexistent-agy-fallback")
	agyFallback := reg.ListModels(ctx, RunnerAntigravity)
	if len(agyFallback) != 21 || agyFallback[0].ID != "gemini-4-neon-high" {
		t.Fatalf("expected 21 fallback antigravity presets, got len=%d: %+v", len(agyFallback), agyFallback)
	}

	// Silence unused var warning for default gate in this test.
	_ = gate
}

func TestAntigravityEffortSuffixOmission(t *testing.T) {
	ctx := context.Background()
	st, gate, _, _ := newTestDeps(t)

	binDir := t.TempDir()
	argsCapture := filepath.Join(binDir, "agy_effort_args.txt")
	mockAgy := writeExecutableScript(t, binDir, "mock-agy-effort", fmt.Sprintf(`#!/bin/sh
if [ "$1" = "--version" ]; then echo "agy 1.6.3"; exit 0; fi
printf '%%s\n' "$@" > %q
cat <<'EOF'
{"event":"init","conversation_id":"conv-eff","init":{"model":"gemini-4-neon","cwd":"/tmp","tools":[]}}
{"event":"result","result":{"status":"SUCCESS","response":"OK\n","duration_seconds":0.2,"num_turns":1,"usage":{"input_tokens":10,"output_tokens":2,"cache_read_tokens":0,"total_tokens":12}}}
EOF
`, argsCapture))

	agy := NewAntigravityRunner(AntigravityConfig{
		BinaryPath: mockAgy,
		Store:      st,
		Gate:       gate,
	})

	// 1. BuildArgs: models with effort suffixes MUST omit --effort.
	suffixedModels := []string{
		"gemini-4-neon-minimal",
		"gemini-4-neon-high",
		"gemini-4-hydrogen-low",
		"gemini-4-hydrogen-medium",
		"gemini-4-neon-xhigh",
		"gemini-4-neon-max",
		"gemini-4-neon-none",
		"GEMINI-4-NEON-HIGH",
	}
	for _, m := range suffixedModels {
		args := agy.BuildArgs(Prepared{
			Spec: RunSpec{
				Model:   m,
				Effort:  "medium",
				Message: "hello",
			},
		})
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "--model "+m) {
			t.Errorf("BuildArgs(%q) missing --model: %v", m, args)
		}
		if strings.Contains(joined, "--effort") {
			t.Errorf("BuildArgs(%q) must omit --effort when model encodes effort suffix: %v", m, args)
		}
	}

	// 2. BuildArgs: model without effort suffix MUST include --effort high.
	plainArgs := agy.BuildArgs(Prepared{
		Spec: RunSpec{
			Model:   "gemini-4-neon",
			Effort:  "high",
			Message: "hello",
		},
	})
	plainJoined := strings.Join(plainArgs, " ")
	if !strings.Contains(plainJoined, "--model gemini-4-neon") || !strings.Contains(plainJoined, "--effort high") {
		t.Fatalf("BuildArgs(gemini-4-neon, high) expected --model and --effort high, got: %v", plainArgs)
	}

	// 3. Complete: suffixed model omits --effort.
	if _, err := agy.Complete(ctx, DirectRequest{
		Model:      "gemini-4-neon-high",
		Effort:     "medium",
		UserPrompt: "Ping",
		Purpose:    egress.PurposeReview,
		DataClass:  store.ClassShareable,
	}); err != nil {
		t.Fatalf("Complete(gemini-4-neon-high): %v", err)
	}
	rawSuffixed, err := os.ReadFile(argsCapture)
	if err != nil {
		t.Fatalf("read captured suffixed args: %v", err)
	}
	if strings.Contains(string(rawSuffixed), "--effort") {
		t.Errorf("Complete(gemini-4-neon-high, medium) must omit --effort, got:\n%s", string(rawSuffixed))
	}

	// 4. Complete: unsuffixed model includes --effort high.
	if _, err := agy.Complete(ctx, DirectRequest{
		Model:      "gemini-4-neon",
		Effort:     "high",
		UserPrompt: "Ping",
		Purpose:    egress.PurposeReview,
		DataClass:  store.ClassShareable,
	}); err != nil {
		t.Fatalf("Complete(gemini-4-neon): %v", err)
	}
	rawPlain, err := os.ReadFile(argsCapture)
	if err != nil {
		t.Fatalf("read captured plain args: %v", err)
	}
	plainLines := strings.Split(strings.TrimSpace(string(rawPlain)), "\n")
	foundEffortHigh := false
	for i := 0; i+1 < len(plainLines); i++ {
		if plainLines[i] == "--effort" && plainLines[i+1] == "high" {
			foundEffortHigh = true
			break
		}
	}
	if !foundEffortHigh {
		t.Errorf("Complete(gemini-4-neon, high) expected --effort high, got:\n%s", string(rawPlain))
	}

	// 5. Verify ClaudeCodeRunner, CodexRunner, and AntigravityRunner (unsuffixed) forward minimal, xhigh, and max cleanly.
	ccRunner := NewClaudeCodeRunner(ClaudeCodeConfig{BinaryPath: "claude"})
	cxRunner := NewCodexRunner(CodexConfig{BinaryPath: "codex"})
	for _, eff := range []string{"minimal", "low", "medium", "high", "xhigh", "max"} {
		ccJoined := strings.Join(ccRunner.BuildArgs(Prepared{
			MCPConfigFile: "/tmp/mcp.json",
			Spec:          RunSpec{Model: "opus", Effort: eff, Message: "hi"},
		}), " ")
		if !strings.Contains(ccJoined, "--effort "+eff) {
			t.Errorf("ClaudeCodeRunner.BuildArgs failed to forward effort %q: %s", eff, ccJoined)
		}

		cxJoined := strings.Join(cxRunner.BuildArgs(Prepared{
			Spec: RunSpec{Model: "gpt-5.4", Effort: eff, Message: "hi"},
		}), " ")
		if !strings.Contains(cxJoined, "model_reasoning_effort="+eff) {
			t.Errorf("CodexRunner.BuildArgs failed to forward effort %q: %s", eff, cxJoined)
		}

		agJoined := strings.Join(agy.BuildArgs(Prepared{
			Spec: RunSpec{Model: "gemini-4-neon", Effort: eff, Message: "hi"},
		}), " ")
		if !strings.Contains(agJoined, "--effort "+eff) {
			t.Errorf("AntigravityRunner.BuildArgs failed to forward effort %q on base alias: %s", eff, agJoined)
		}
	}
}

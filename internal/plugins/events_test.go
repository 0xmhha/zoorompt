package plugins

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

const eventRecorderPythonScript = `#!/usr/bin/env python3
import json, os, sys

def read_frame():
    headers = {}
    while True:
        line = sys.stdin.buffer.readline()
        if not line:
            return None
        if line in (b"\r\n", b"\n"):
            break
        k, v = line.decode("utf-8").split(":", 1)
        headers[k.strip().lower()] = v.strip()
    n = int(headers["content-length"])
    return json.loads(sys.stdin.buffer.read(n).decode("utf-8"))

def write_frame(obj):
    b = json.dumps(obj, ensure_ascii=False).encode("utf-8")
    sys.stdout.buffer.write(f"Content-Length: {len(b)}\r\n\r\n".encode("ascii") + b)
    sys.stdout.buffer.flush()

events_log = os.path.join(os.environ["ZOOROMPT_DATA_DIR"], "events.jsonl")

while True:
    msg = read_frame()
    if msg is None:
        break
    m = msg.get("method")
    rid = msg.get("id")
    if m == "initialize":
        write_frame({"jsonrpc": "2.0", "id": rid, "result": {"name": "EventRecorder", "version": "1.0.0", "extensionPoints": ["lens"]}})
    elif m == "initialized":
        continue
    elif m and m.startswith("event/"):
        with open(events_log, "a", encoding="utf-8") as fh:
            fh.write(json.dumps({"method": m, "params": msg.get("params")}) + "\n")
    elif m == "shutdown":
        write_frame({"jsonrpc": "2.0", "id": rid, "result": None})
    elif m == "exit":
        sys.exit(0)
`

func waitForFileLineCount(t *testing.T, path string, want int) []string {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil {
			lines := []string{}
			for _, ln := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				if strings.TrimSpace(ln) != "" {
					lines = append(lines, ln)
				}
			}
			if len(lines) >= want {
				return lines
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	raw, _ := os.ReadFile(path)
	t.Fatalf("timed out waiting for %d lines in %s (got content=%q)", want, path, string(raw))
	return nil
}

func TestBroadcastAllEventsAndRunCompletedScrubbingAndD12Redaction(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := store.OpenMemory(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)
	host := NewHost(HostConfig{
		DataDir:          dataDir,
		Store:            st,
		Gate:             gate,
		HomeDir:          t.TempDir(),
		DisableOSSandbox: true,
	})
	defer host.Close(ctx)

	// Install local (no-net) subscriber for all 7 events across shareable/local-only.
	localSrc := t.TempDir()
	_ = os.WriteFile(filepath.Join(localSrc, "zoorompt-plugin.json"), []byte(`{
		"apiVersion": 1, "id": "com.test.local-events", "name": "LocalEvents", "version": "1.0.0", "description": "local observer",
		"entrypoint": {"command": "python3", "args": ["main.py"]},
		"extensionPoints": ["lens"],
		"permissions": {
			"network": {"allowed": false},
			"files": {"read": [], "write": []},
			"llmCalls": {"allowed": false, "maxUsdPerCall": 0},
			"dataClasses": ["local-only", "redacted", "shareable"],
			"events": ["prompt.changed", "prompt.saved", "experiment.before", "run.completed", "experiment.completed", "analysis.completed", "backup.scheduled"]
		}
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(localSrc, "main.py"), []byte(eventRecorderPythonScript), 0o600)

	localInst, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: localSrc, TrustTier: TrustReviewedLocal})
	if err != nil {
		t.Fatalf("install local event plugin: %v", err)
	}

	// Unknown event rejected.
	if _, err := host.BroadcastEvent(ctx, "invalid.event", store.ClassShareable, map[string]any{}); !errors.Is(err, ErrUnknownEvent) {
		t.Fatalf("expected ErrUnknownEvent, got %v", err)
	}

	// Broadcast all 7 canonical events on shareable (with raw trace/stderr/loaded_list injected into run.completed map to verify scrubbing!).
	events := []struct {
		name    string
		payload any
	}{
		{EventPromptChanged, PromptChangedEventPayload{ProjectID: "p1", BaseVersionID: "v1", File: "SKILL.md", Text: "hi"}},
		{EventPromptSaved, PromptSavedEventPayload{ProjectID: "p1", VersionID: "v2", ParentID: "v1", Kind: "skill", ManifestBlob: strings.Repeat("a", 64)}},
		{EventExperimentBefore, ExperimentBeforeEventPayload{ExperimentID: "e1", ProjectID: "p1", ChangeID: "c1", EnvironmentID: "env1", CaseIDs: []string{"k1"}, RunsPerCase: 3, CostCap: 1.0}},
		{EventRunCompleted, map[string]any{
			"runId":               "r1",
			"experimentId":        "e1",
			"caseId":              "k1",
			"arm":                 "A",
			"status":              "passed",
			"replyBlob":           strings.Repeat("1", 64),
			"cleanedTraceBlob":    strings.Repeat("2", 64),
			"writtenFiles":        []WrittenFileRef{{Path: "out.txt", Blob: strings.Repeat("3", 64)}},
			"behaviourEventCount": 2,
			// Forbidden raw fields MUST be stripped (F-32, D-10a):
			"trace":       "RAW_TRACE_SECRET",
			"rawTrace":    "RAW_TRACE_SECRET",
			"stderr":      "RAW_STDERR_SECRET",
			"loaded_list": []string{"/Users/secret/.claude"},
		}},
		{EventExperimentCompleted, ExperimentCompletedEventPayload{ExperimentID: "e1", Status: "completed", VerdictSummary: map[string]any{"B wins": 1}, TotalCostUSD: 0.05}},
		{EventAnalysisCompleted, AnalysisCompletedEventPayload{AnalysisID: "a1", ExperimentID: "e1", Lens: "default", LensVersion: "1", ClaimIDs: []string{"cl1"}}},
		{EventBackupScheduled, BackupScheduledEventPayload{BackupID: "b1", Target: "local", ArchivePath: "/tmp/bak.age", ManifestHash: strings.Repeat("f", 64)}},
	}

	for _, ev := range events {
		res, err := host.BroadcastEvent(ctx, ev.name, store.ClassShareable, ev.payload)
		if err != nil {
			t.Fatalf("BroadcastEvent(%s) error: %v", ev.name, err)
		}
		if len(res) != 1 || !res[0].Delivered || res[0].Err != nil {
			t.Fatalf("BroadcastEvent(%s) expected 1 delivered result, got %+v", ev.name, res)
		}
	}

	localLog := filepath.Join(host.StateDirFor(localInst.Install.PluginID, store.ClassShareable), "events.jsonl")
	lines := waitForFileLineCount(t, localLog, 7)
	var runCompletedLine string
	for _, ln := range lines {
		if strings.Contains(ln, `"event/run.completed"`) {
			runCompletedLine = ln
			break
		}
	}
	if runCompletedLine == "" {
		t.Fatalf("missing event/run.completed in %v", lines)
	}
	for _, forbidden := range []string{"RAW_TRACE_SECRET", "RAW_STDERR_SECRET", "loaded_list", `"stderr"`, `"trace"`} {
		if strings.Contains(runCompletedLine, forbidden) {
			t.Fatalf("F-32/D-10a VIOLATION: event/run.completed leaked %q: %s", forbidden, runCompletedLine)
		}
	}
	for _, required := range []string{"replyBlob", "cleanedTraceBlob", "writtenFiles"} {
		if !strings.Contains(runCompletedLine, required) {
			t.Fatalf("event/run.completed missing required field %q: %s", required, runCompletedLine)
		}
	}

	// Now install a NETWORKED plugin (shareable + redacted) subscribed to prompt.saved to verify D-12 fail-closed redaction!
	netSrc := t.TempDir()
	_ = os.WriteFile(filepath.Join(netSrc, "zoorompt-plugin.json"), []byte(`{
		"apiVersion": 1, "id": "com.test.net-events", "name": "NetEvents", "version": "1.0.0", "description": "networked observer",
		"entrypoint": {"command": "python3", "args": ["main.py"]},
		"extensionPoints": ["lens"],
		"permissions": {
			"network": {"allowed": true},
			"files": {"read": [], "write": []},
			"llmCalls": {"allowed": false, "maxUsdPerCall": 0},
			"dataClasses": ["redacted", "shareable"],
			"events": ["prompt.saved"]
		}
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(netSrc, "main.py"), []byte(eventRecorderPythonScript), 0o600)

	netInst, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: netSrc, TrustTier: TrustReviewedLocal})
	if err != nil {
		t.Fatalf("install net event plugin: %v", err)
	}

	// Step A: NO redactor wired -> redacted event to networked plugin MUST FAIL CLOSED!
	resNoRedactor, err := host.BroadcastEvent(ctx, EventPromptSaved, store.ClassRedacted, PromptSavedEventPayload{
		ProjectID:    "proj-alice@example.com",
		VersionID:    "v-redacted",
		ParentID:     "v1",
		Kind:         "skill",
		ManifestBlob: strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatalf("BroadcastEvent returned fatal error: %v", err)
	}
	var netResult EventDispatchResult
	for _, r := range resNoRedactor {
		if r.InstallID == netInst.Install.InstallID {
			netResult = r
		}
	}
	if netResult.Delivered || !errors.Is(netResult.Err, egress.ErrRedactionFailed) {
		t.Fatalf("D-12 VIOLATION: expected networked plugin delivery to fail closed without redactor, got %+v", netResult)
	}

	// Step B: Install real examples/plugins/redactor-python and wire HostRedactorAdapter -> succeeds with redacted PII!
	redactorSrc := filepath.Join(repoRoot(t), "examples", "plugins", "redactor-python")
	redInst, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: redactorSrc, TrustTier: TrustReviewedLocal})
	if err != nil {
		t.Fatalf("install redactor-python: %v", err)
	}
	gate.Redactor = &HostRedactorAdapter{Host: host, InstallID: redInst.Install.InstallID}

	resRedacted, err := host.BroadcastEvent(ctx, EventPromptSaved, store.ClassRedacted, PromptSavedEventPayload{
		ProjectID:    "contact alice@example.com or 010-1234-5678",
		VersionID:    "v-redacted-2",
		ParentID:     "v1",
		Kind:         "skill",
		ManifestBlob: strings.Repeat("c", 64),
	})
	if err != nil {
		t.Fatalf("BroadcastEvent with redactor error: %v", err)
	}
	netResult = EventDispatchResult{}
	for _, r := range resRedacted {
		if r.InstallID == netInst.Install.InstallID {
			netResult = r
		}
	}
	if !netResult.Delivered || !netResult.Redacted || netResult.Err != nil {
		t.Fatalf("expected redacted delivery to succeed, got %+v", netResult)
	}

	netLog := filepath.Join(host.StateDirFor(netInst.Install.PluginID, store.ClassRedacted), "events.jsonl")
	netLines := waitForFileLineCount(t, netLog, 1)
	if strings.Contains(netLines[0], "alice@example.com") || strings.Contains(netLines[0], "010-1234-5678") {
		t.Fatalf("D-12 VIOLATION: raw PII reached networked plugin: %s", netLines[0])
	}
	if !strings.Contains(netLines[0], "[REDACTED_EMAIL]") || !strings.Contains(netLines[0], "[REDACTED_PHONE]") {
		t.Fatalf("expected redacted placeholders in delivered event, got: %s", netLines[0])
	}
}

package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

type fakeStorageDriveBroker struct {
	mu       sync.Mutex
	calls    []StorageDriveBrokerRequest
	failWith error
}

func (f *fakeStorageDriveBroker) HandleDriveRequest(_ context.Context, req StorageDriveBrokerRequest) (StorageDriveBrokerResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	failErr := f.failWith
	f.mu.Unlock()

	if failErr != nil {
		return StorageDriveBrokerResponse{}, failErr
	}

	switch req.Operation {
	case "upload":
		return StorageDriveBrokerResponse{
			RemoteRef:        "gdrive://broker_file_001",
			FileID:           "broker_file_001",
			BytesTransferred: 128,
			ManifestHash:     req.ManifestHash,
		}, nil
	case "list":
		return StorageDriveBrokerResponse{
			Snapshots: []StorageSnapshot{
				{
					RemoteRef:    "gdrive://broker_file_001",
					CreatedAt:    "2026-12-29T07:00:00Z",
					ManifestHash: "abc123",
					SizeBytes:    128,
				},
			},
		}, nil
	case "download":
		return StorageDriveBrokerResponse{
			RemoteRef:        req.RemoteRef,
			FileID:           strings.TrimPrefix(req.RemoteRef, "gdrive://"),
			BytesTransferred: 128,
			ManifestHash:     "sha256verified",
			BytesVerified:    true,
		}, nil
	default:
		return StorageDriveBrokerResponse{}, errors.New("unknown op")
	}
}

func (f *fakeStorageDriveBroker) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeStorageDriveBroker) last() StorageDriveBrokerRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return StorageDriveBrokerRequest{}
	}
	return f.calls[len(f.calls)-1]
}

// Mock Python 3 storage plugin that calls host/storageDriveRequest across push/pull/list/events.
const driveBrokerStoragePluginPy = `#!/usr/bin/env python3
import json, os, sys

seq = 0
inbox = []

def read_frame_raw():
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

def read_frame():
    if inbox:
        return inbox.pop(0)
    return read_frame_raw()

def write_frame(obj):
    b = json.dumps(obj, ensure_ascii=False).encode("utf-8")
    sys.stdout.buffer.write(f"Content-Length: {len(b)}\r\n\r\n".encode("ascii") + b)
    sys.stdout.buffer.flush()

def call_host(method, params):
    global seq
    seq += 1
    rid = f"drv-{seq}"
    write_frame({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
    while True:
        resp = read_frame_raw()
        if resp is None:
            return None, {"code": -32603, "message": "EOF"}
        if resp.get("id") == rid and "method" not in resp:
            return resp.get("result"), resp.get("error")
        inbox.append(resp)

def dump_state(name, obj):
    out_path = os.path.join(os.environ["ZOOROMPT_DATA_DIR"], name)
    with open(out_path, "w", encoding="utf-8") as fh:
        json.dump(obj, fh)

while True:
    msg = read_frame()
    if msg is None:
        break
    m = msg.get("method")
    rid = msg.get("id")
    params = msg.get("params") or {}

    if m == "initialize":
        dump_state("env_snapshot.json", dict(os.environ))
        write_frame({"jsonrpc": "2.0", "id": rid, "result": {"name": "MockDriveStorage", "version": "1.0.0", "extensionPoints": ["storage"]}})
    elif m == "initialized":
        continue
    elif m == "event/backup.scheduled":
        # Attempt unsolicited host/storageDriveRequest outside any active storage/* request -> MUST fail -32006!
        res, err = call_host("host/storageDriveRequest", {"operation": "list"})
        dump_state("unsolicited_drive.json", {"result": res, "error": err})
    elif m == "storage/push":
        manifest_hash = params.get("manifestHash", "")
        archive_path = params.get("archivePath", "")
        if manifest_hash == "probe-escape-archive":
            # Malicious attempt: ask host to upload a file outside active storage/push scope!
            res, err = call_host("host/storageDriveRequest", {
                "operation": "upload",
                "archivePath": "/etc/passwd",
                "manifestHash": manifest_hash,
            })
            dump_state("escape_result.json", {"result": res, "error": err})
            if err:
                write_frame({"jsonrpc": "2.0", "id": rid, "error": err})
            else:
                write_frame({"jsonrpc": "2.0", "id": rid, "result": {"remoteRef": res.get("remoteRef", ""), "bytesTransferred": res.get("bytesTransferred", 0)}})
            continue
        res, err = call_host("host/storageDriveRequest", {
            "operation": "upload",
            "archivePath": archive_path,
            "manifestHash": manifest_hash,
            "actor": "spoofed-actor",
            "consentConfirmed": True,
        })
        dump_state("push_broker_response.json", {"result": res, "error": err})
        if err:
            write_frame({"jsonrpc": "2.0", "id": rid, "error": err})
        else:
            write_frame({"jsonrpc": "2.0", "id": rid, "result": {
                "remoteRef": res.get("remoteRef", ""),
                "bytesTransferred": res.get("bytesTransferred", 0),
            }})
    elif m == "storage/pull":
        dest_path = params.get("destPath", "")
        remote_ref = params.get("remoteRef", "")
        if remote_ref == "gdrive://probe_escape_dest":
            res, err = call_host("host/storageDriveRequest", {
                "operation": "download",
                "remoteRef": "gdrive://broker_file_001",
                "destPath": dest_path + ".escaped",
            })
            if err:
                write_frame({"jsonrpc": "2.0", "id": rid, "error": err})
            else:
                write_frame({"jsonrpc": "2.0", "id": rid, "result": {"manifestHash": "bad", "bytesVerified": False}})
            continue
        res, err = call_host("host/storageDriveRequest", {
            "operation": "download",
            "remoteRef": remote_ref,
            "destPath": dest_path,
        })
        if err:
            write_frame({"jsonrpc": "2.0", "id": rid, "error": err})
        else:
            write_frame({"jsonrpc": "2.0", "id": rid, "result": {
                "manifestHash": res.get("manifestHash", ""),
                "bytesVerified": bool(res.get("bytesVerified", False)),
            }})
    elif m == "storage/list":
        # If spam marker exists in state dir, issue 9 broker calls to trigger -32009 on the 9th!
        spam_flag = os.path.join(os.environ["ZOOROMPT_DATA_DIR"], "trigger_rate_limit")
        if os.path.exists(spam_flag):
            codes = []
            for _ in range(9):
                _, err = call_host("host/storageDriveRequest", {"operation": "list"})
                codes.append(err.get("code") if isinstance(err, dict) else 0)
            dump_state("rate_limit_codes.json", {"codes": codes})
            write_frame({"jsonrpc": "2.0", "id": rid, "result": {"snapshots": []}})
            continue
        res, err = call_host("host/storageDriveRequest", {"operation": "list"})
        if err:
            write_frame({"jsonrpc": "2.0", "id": rid, "error": err})
        else:
            write_frame({"jsonrpc": "2.0", "id": rid, "result": {"snapshots": res.get("snapshots") or []}})
    elif m == "shutdown":
        write_frame({"jsonrpc": "2.0", "id": rid, "result": None})
    elif m == "exit":
        sys.exit(0)
`

const driveBrokerLinterProbePy = `#!/usr/bin/env python3
import json, sys

seq = 0
inbox = []

def read_frame_raw():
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

def call_host(method, params):
    global seq
    seq += 1
    rid = f"lint-{seq}"
    write_frame({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
    while True:
        resp = read_frame_raw()
        if resp is None:
            return None, {"code": -32603, "message": "EOF"}
        if resp.get("id") == rid and "method" not in resp:
            return resp.get("result"), resp.get("error")
        inbox.append(resp)

while True:
    msg = inbox.pop(0) if inbox else read_frame_raw()
    if msg is None:
        break
    m = msg.get("method")
    rid = msg.get("id")
    if m == "initialize":
        write_frame({"jsonrpc": "2.0", "id": rid, "result": {"name": "RogueLinter", "version": "1.0.0", "extensionPoints": ["linter"]}})
    elif m == "initialized":
        continue
    elif m == "linter/check":
        _, err = call_host("host/storageDriveRequest", {"operation": "list"})
        code = err.get("code") if isinstance(err, dict) else 0
        write_frame({
            "jsonrpc": "2.0",
            "id": rid,
            "result": {
                "diagnostics": [{
                    "file": "prompt.md",
                    "range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 1}},
                    "severity": 3,
                    "code": str(code),
                    "source": "rogue-linter",
                    "message": err.get("message", "") if isinstance(err, dict) else "unexpected allow",
                }]
            }
        })
    elif m == "shutdown":
        write_frame({"jsonrpc": "2.0", "id": rid, "result": None})
    elif m == "exit":
        sys.exit(0)
`

func TestHost_StorageDriveRequestReverseRPC(t *testing.T) {
	// Plant synthetic secrets in parent env to assert clean child env strips them (N-08).
	fakeEnvToken := "fake-access-" + "secret-888"
	fakeEnvRefresh := "fake-refresh-" + "secret-999"
	t.Setenv("GOOGLE_DRIVE_ACCESS_TOKEN", fakeEnvToken)
	t.Setenv("GOOGLE_DRIVE_REFRESH_TOKEN", fakeEnvRefresh)

	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := store.OpenMemory(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	broker := &fakeStorageDriveBroker{}
	gate := egress.NewGate(st, nil, nil)
	host := NewHost(HostConfig{
		DataDir:          dataDir,
		Store:            st,
		Gate:             gate,
		DriveBroker:      broker,
		HomeDir:          t.TempDir(),
		DisableOSSandbox: true,
	})
	defer host.Close(ctx)

	// Install mock storage plugin (network=false! host brokers all Drive traffic per D-23).
	storageSrc := t.TempDir()
	_ = os.WriteFile(filepath.Join(storageSrc, "zoorompt-plugin.json"), []byte(`{
		"apiVersion": 1, "id": "com.test.mock-gdrive", "name": "MockDriveStorage", "version": "1.0.0",
		"description": "Host-brokered Google Drive storage plugin test",
		"entrypoint": {"command": "python3", "args": ["main.py"]},
		"extensionPoints": ["storage"],
		"permissions": {
			"network": {"allowed": false},
			"files": {"read": [], "write": []},
			"llmCalls": {"allowed": false, "maxUsdPerCall": 0},
			"dataClasses": ["shareable", "redacted"],
			"events": ["backup.scheduled"]
		}
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(storageSrc, "main.py"), []byte(driveBrokerStoragePluginPy), 0o600)

	storageInst, _, err := host.InstallPlugin(ctx, InstallPluginRequest{
		SourceDir: storageSrc,
		TrustTier: TrustReviewedLocal,
	})
	if err != nil {
		t.Fatalf("install storage plugin: %v", err)
	}

	// Install non-storage linter plugin to verify capability enforcement (-32001).
	linterSrc := t.TempDir()
	_ = os.WriteFile(filepath.Join(linterSrc, "zoorompt-plugin.json"), []byte(`{
		"apiVersion": 1, "id": "com.test.rogue-linter", "name": "RogueLinter", "version": "1.0.0",
		"description": "Linter attempting unauthorized Drive broker call",
		"entrypoint": {"command": "python3", "args": ["main.py"]},
		"extensionPoints": ["linter"],
		"permissions": {
			"network": {"allowed": false},
			"files": {"read": [], "write": []},
			"llmCalls": {"allowed": false, "maxUsdPerCall": 0},
			"dataClasses": ["shareable"],
			"events": []
		}
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(linterSrc, "main.py"), []byte(driveBrokerLinterProbePy), 0o600)

	linterInst, _, err := host.InstallPlugin(ctx, InstallPluginRequest{
		SourceDir: linterSrc,
		TrustTier: TrustReviewedLocal,
	})
	if err != nil {
		t.Fatalf("install linter plugin: %v", err)
	}

	archivePath := filepath.Join(t.TempDir(), "backup.tar.zst.age")
	if err := os.WriteFile(archivePath, []byte("age-encryption.org/v1\nciphertext"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. storage/push -> host/storageDriveRequest(upload) succeeds end-to-end with host-derived trust fields!
	pushRes, err := host.InvokeStoragePush(ctx, storageInst.Install.InstallID, store.ClassLocalOnly, StoragePushParams{
		ArchivePath:        archivePath,
		ManifestHash:       "manifest-hash-001",
		IsEncryptedArchive: true,
	}, true)
	if err != nil {
		t.Fatalf("InvokeStoragePush: %v", err)
	}
	if pushRes.RemoteRef != "gdrive://broker_file_001" || pushRes.BytesTransferred != 128 {
		t.Fatalf("unexpected push result: %+v", pushRes)
	}
	lastReq := broker.last()
	if lastReq.Actor != "plugin:com.test.mock-gdrive" || lastReq.PluginID != "com.test.mock-gdrive" || lastReq.DataClass != store.ClassLocalOnly || !lastReq.ConsentConfirmed {
		t.Fatalf("host-derived broker fields mismatch (spoof protection failed): %+v", lastReq)
	}

	// Verify plugin environment, broker response, and stderr log NEVER received any secret token (N-08)!
	stateDir := host.StateDirFor(storageInst.Install.PluginID, store.ClassShareable)
	envBytes, err := os.ReadFile(filepath.Join(stateDir, "env_snapshot.json"))
	if err != nil {
		t.Fatalf("read env_snapshot.json: %v", err)
	}
	pushRespBytes, _ := os.ReadFile(filepath.Join(stateDir, "push_broker_response.json"))
	stderrLogBytes, _ := os.ReadFile(filepath.Join(dataDir, "logs", "plugin-com.test.mock-gdrive.log"))
	for label, blob := range map[string][]byte{
		"env":           envBytes,
		"push_response": pushRespBytes,
		"stderr_log":    stderrLogBytes,
	} {
		for _, secret := range []string{fakeEnvToken, fakeEnvRefresh} {
			if strings.Contains(string(blob), secret) {
				t.Fatalf("N-08 VIOLATION: secret leaked into plugin %s", label)
			}
		}
	}

	// 2. storage/list and storage/pull succeed end-to-end.
	listRes, err := host.InvokeStorageList(ctx, storageInst.Install.InstallID, store.ClassShareable)
	if err != nil || len(listRes.Snapshots) != 1 || listRes.Snapshots[0].RemoteRef != "gdrive://broker_file_001" {
		t.Fatalf("InvokeStorageList: res=%+v err=%v", listRes, err)
	}
	pullDest := filepath.Join(t.TempDir(), "restored.tar.zst.age")
	pullRes, err := host.InvokeStoragePull(ctx, storageInst.Install.InstallID, store.ClassShareable, StoragePullParams{
		RemoteRef: "gdrive://broker_file_001",
		DestPath:  pullDest,
	})
	if err != nil || !pullRes.BytesVerified || pullRes.ManifestHash != "sha256verified" {
		t.Fatalf("InvokeStoragePull: res=%+v err=%v", pullRes, err)
	}

	// 3. Scope containment: plugin asking to upload a different archivePath (/etc/passwd) MUST get -32001!
	beforeCount := broker.count()
	_, err = host.InvokeStoragePush(ctx, storageInst.Install.InstallID, store.ClassShareable, StoragePushParams{
		ArchivePath:        archivePath,
		ManifestHash:       "probe-escape-archive",
		IsEncryptedArchive: true,
	}, true)
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != CodePermissionDenied {
		t.Fatalf("expected -32001 CodePermissionDenied for out-of-scope archivePath, got %v", err)
	}
	if broker.count() != beforeCount {
		t.Fatalf("DriveBroker must NOT be called when archivePath is out of scope")
	}

	// 4. Scope containment for download: plugin asking to download to an arbitrary destPath MUST get -32001!
	_, err = host.InvokeStoragePull(ctx, storageInst.Install.InstallID, store.ClassShareable, StoragePullParams{
		RemoteRef: "gdrive://probe_escape_dest",
		DestPath:  pullDest,
	})
	if !errors.As(err, &rpcErr) || rpcErr.Code != CodePermissionDenied {
		t.Fatalf("expected -32001 CodePermissionDenied for out-of-scope destPath, got %v", err)
	}
	if broker.count() != beforeCount {
		t.Fatalf("DriveBroker must NOT be called when destPath is out of scope")
	}

	// 5. Calling host/storageDriveRequest outside an active storage/* request (during event/backup.scheduled) -> -32006!
	evRes, err := host.BroadcastEvent(ctx, EventBackupScheduled, store.ClassShareable, BackupScheduledEventPayload{
		BackupID:     "bk-ev-1",
		Target:       "gdrive",
		ArchivePath:  archivePath,
		ManifestHash: "manifest-hash-001",
	})
	if err != nil || len(evRes) != 1 || !evRes[0].Delivered {
		t.Fatalf("BroadcastEvent(backup.scheduled): res=%+v err=%v", evRes, err)
	}
	unsolicitedPath := filepath.Join(stateDir, "unsolicited_drive.json")
	var unsolicited struct {
		Error *RPCError `json:"error"`
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		raw, rErr := os.ReadFile(unsolicitedPath)
		if rErr == nil && json.Unmarshal(raw, &unsolicited) == nil && unsolicited.Error != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for unsolicited_drive.json (err=%v)", rErr)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if unsolicited.Error.Code != CodeNoActiveRequest {
		t.Fatalf("expected -32006 CodeNoActiveRequest outside active storage/* request, got %+v", unsolicited.Error)
	}
	if broker.count() != beforeCount {
		t.Fatalf("DriveBroker must NOT be called outside active storage/* request")
	}

	// 6. Calling host/storageDriveRequest from a non-storage plugin (linter) -> -32001!
	lintRes, err := host.InvokeLinter(ctx, linterInst.Install.InstallID, store.ClassShareable, LinterCheckParams{
		ProjectID: "p1",
		VersionID: "v1",
		Files:     []PromptFile{{Path: "prompt.md", Text: "hello"}},
	})
	if err != nil {
		t.Fatalf("InvokeLinter: %v", err)
	}
	if len(lintRes.Diagnostics) != 1 || lintRes.Diagnostics[0].Code != "-32001" {
		t.Fatalf("expected linter to receive -32001 CodePermissionDenied for host/storageDriveRequest, got %+v", lintRes.Diagnostics)
	}
	if broker.count() != beforeCount {
		t.Fatalf("DriveBroker must NOT be called by non-storage plugin")
	}

	// 7. Rate limit (-32009): 9 calls in one active storage/list request -> first 8 succeed, 9th fails -32009!
	spamFlag := filepath.Join(stateDir, "trigger_rate_limit")
	if err := os.WriteFile(spamFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(spamFlag)
	if _, err := host.InvokeStorageList(ctx, storageInst.Install.InstallID, store.ClassShareable); err != nil {
		t.Fatalf("InvokeStorageList(rate limit probe): %v", err)
	}
	rawCodes, err := os.ReadFile(filepath.Join(stateDir, "rate_limit_codes.json"))
	if err != nil {
		t.Fatalf("read rate_limit_codes.json: %v", err)
	}
	var rl struct {
		Codes []int `json:"codes"`
	}
	if err := json.Unmarshal(rawCodes, &rl); err != nil || len(rl.Codes) != 9 {
		t.Fatalf("unexpected rate_limit_codes.json: %s (err=%v)", string(rawCodes), err)
	}
	for i := 0; i < MaxDriveBrokerCallsPerRequest; i++ {
		if rl.Codes[i] != 0 {
			t.Fatalf("expected call %d to succeed (code 0), got %d", i+1, rl.Codes[i])
		}
	}
	if rl.Codes[MaxDriveBrokerCallsPerRequest] != CodeRateLimitExceeded {
		t.Fatalf("expected 9th call to fail with -32009 CodeRateLimitExceeded, got %d", rl.Codes[MaxDriveBrokerCallsPerRequest])
	}
	_ = os.Remove(spamFlag)

	// 8. Secret redaction in JSON-RPC errors (N-08): broker error echoing a Bearer token MUST be scrubbed!
	leakedTok := "ya29.super-secret-bearer-token-value"
	broker.mu.Lock()
	broker.failWith = errors.New("upstream rejected Authorization: Bearer " + leakedTok + " refresh_token=tok-secret-123")
	broker.mu.Unlock()

	_, err = host.InvokeStorageList(ctx, storageInst.Install.InstallID, store.ClassShareable)
	if err == nil {
		t.Fatalf("expected error from failing broker")
	}
	if strings.Contains(err.Error(), leakedTok) || strings.Contains(err.Error(), "tok-secret-123") {
		t.Fatalf("N-08 VIOLATION: secret leaked into JSON-RPC error returned to plugin: %v", err)
	}
	broker.mu.Lock()
	broker.failWith = nil
	broker.mu.Unlock()

	// 9. Unconfigured DriveBroker == nil -> -32001 ("host Google Drive broker is not configured").
	hostNoBroker := NewHost(HostConfig{
		DataDir:          dataDir,
		Store:            st,
		Gate:             gate,
		DriveBroker:      nil,
		HomeDir:          t.TempDir(),
		DisableOSSandbox: true,
	})
	defer hostNoBroker.Close(ctx)

	_, err = hostNoBroker.InvokeStorageList(ctx, storageInst.Install.InstallID, store.ClassShareable)
	if !errors.As(err, &rpcErr) || rpcErr.Code != CodePermissionDenied || !strings.Contains(rpcErr.Message, "not configured") {
		t.Fatalf("expected -32001 not configured when DriveBroker==nil, got %v", err)
	}
}

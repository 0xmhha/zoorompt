package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/secrets"
)

func TestCLI_Version(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"version"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("version exit code = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "zoorompt ") {
		t.Fatalf("unexpected version output: %q", out.String())
	}
}

func TestCLI_DoctorCleanDirAndOrphanCleanup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "zoorompt-data")
	if err := os.MkdirAll(filepath.Join(dir, "runs", "slot-crashed", "work", "private"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs", "slot-crashed", "work", "private", "secret.txt"), []byte("do-not-read"), 0o600); err != nil {
		t.Fatalf("writeFile: %v", err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"doctor", "--data-dir", dir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("doctor exit code = %d, out=%s stderr=%s", code, out.String(), errBuf.String())
	}
	var rep doctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal report: %v (raw=%s)", err, out.String())
	}
	if !rep.OK {
		t.Fatalf("expected report.OK=true, got %+v", rep)
	}
	foundWarn := false
	for _, c := range rep.Checks {
		if c.Name == "orphan_slots" && c.Status == statusWarn {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected WARN on orphan_slots before cleanup, got %+v", rep.Checks)
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"doctor", "--data-dir", dir, "--clean-slots", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("doctor --clean-slots exit code = %d, stderr=%s", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", "slot-crashed")); !os.IsNotExist(err) {
		t.Fatalf("expected orphan slot to be removed, stat err=%v", err)
	}
}

func TestCLI_DoctorFailsInsideGitRepo(t *testing.T) {
	fakeRepo := t.TempDir()
	if err := os.Mkdir(filepath.Join(fakeRepo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	badDataDir := filepath.Join(fakeRepo, "nested-data")

	var out, errBuf bytes.Buffer
	code := run([]string{"doctor", "--data-dir", badDataDir, "--json"}, &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit code when data-dir is inside git repo (N-07), output=%s", out.String())
	}
	var rep doctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if rep.OK {
		t.Fatalf("expected report.OK=false for git-tracked data dir")
	}
}

func TestCLI_ImportStatusAndUnifiedRuntimeEmbeddedWebUI(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "zoorompt-e2e")
	skillFixture := filepath.Join("..", "..", "testdata", "fixtures", "diff", "v1")

	// 1. CLI import command creates project + immutable prompt_version.
	var out, errBuf bytes.Buffer
	code := run([]string{
		"import",
		"--data-dir", dataDir,
		"--project", "demo-chart",
		"--class", "shareable",
		"--path", skillFixture,
		"--label", "v1",
		"--json",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("import failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var impResp struct {
		ProjectID string `json:"projectId"`
		Report    struct {
			VersionID string `json:"VersionID"`
		} `json:"report"`
	}
	if err := json.Unmarshal(out.Bytes(), &impResp); err != nil {
		t.Fatalf("decode import JSON: %v (raw=%s)", err, out.String())
	}
	if impResp.ProjectID == "" || impResp.Report.VersionID == "" {
		t.Fatalf("expected non-empty projectId and versionId, got %+v", impResp)
	}

	// 2. CLI status command lists the imported project.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"status", "--data-dir", dataDir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("status failed (code=%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "demo-chart") {
		t.Fatalf("expected demo-chart in status output: %s", out.String())
	}

	// 3. Boot unified AppRuntime + API Server mounting embedded React SPA (V-21).
	ctx := context.Background()
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:          dataDir,
		Concurrency:      2,
		Keychain:         secrets.NewMemoryKeychain(),
		DisableOSSandbox: true,
		StartProxy:       true,
	})
	if err != nil {
		t.Fatalf("NewAppRuntime: %v", err)
	}
	addr, bootstrapURL, err := rt.Server.Start(ctx)
	if err != nil {
		_ = rt.Close(ctx)
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() {
		if err := rt.Close(ctx); err != nil {
			t.Errorf("runtime close: %v", err)
		}
		// Verify session.json was cleaned up on close.
		if _, err := os.Stat(filepath.Join(dataDir, "session.json")); !os.IsNotExist(err) {
			t.Errorf("expected session.json removed on close, stat err=%v", err)
		}
	}()

	// Verify session.json is mode 0600 (N-03, RT-01).
	sessInfo, err := os.Stat(filepath.Join(dataDir, "session.json"))
	if err != nil {
		t.Fatalf("stat session.json: %v", err)
	}
	if perm := sessInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected session.json mode 0600, got %#o", perm)
	}

	// Extract #code from bootstrapURL.
	idx := strings.Index(bootstrapURL, "#code=")
	if idx < 0 {
		t.Fatalf("expected #code= in bootstrapURL %q", bootstrapURL)
	}
	oneTimeCode := bootstrapURL[idx+len("#code="):]

	client := &http.Client{}

	// 3a. GET / serves embedded Vite React SPA with strict CSP and zero CORS.
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d", resp.StatusCode)
	}
	if !strings.Contains(strings.ToLower(string(body)), "<!doctype html>") || !strings.Contains(string(body), "zoorompt") {
		t.Fatalf("expected embedded React HTML, got: %s", string(body))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("missing strict CSP on /: %q", csp)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("CORS header must never be sent")
	}

	// 3b. Exchange single-use #code for HttpOnly cookie, then query /api/health & /api/projects.
	exBody := strings.NewReader(`{"code":"` + oneTimeCode + `"}`)
	exReq, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/api/auth/exchange", exBody)
	exReq.Header.Set("Content-Type", "application/json")
	exReq.Header.Set("Origin", "http://"+addr)
	exReq.Header.Set("Sec-Fetch-Site", "same-origin")
	exResp, err := client.Do(exReq)
	if err != nil {
		t.Fatalf("POST /api/auth/exchange: %v", err)
	}
	_ = exResp.Body.Close()
	if exResp.StatusCode != http.StatusOK {
		t.Fatalf("exchange status = %d", exResp.StatusCode)
	}
	cookies := exResp.Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected HttpOnly session cookie")
	}

	hReq, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/api/health", nil)
	hReq.AddCookie(cookies[0])
	hResp, err := client.Do(hReq)
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	hBody, _ := io.ReadAll(hResp.Body)
	_ = hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK || !strings.Contains(string(hBody), `"ok":true`) {
		t.Fatalf("unexpected /api/health response (%d): %s", hResp.StatusCode, string(hBody))
	}

	pReq, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/api/projects", nil)
	pReq.AddCookie(cookies[0])
	pResp, err := client.Do(pReq)
	if err != nil {
		t.Fatalf("GET /api/projects: %v", err)
	}
	pBody, _ := io.ReadAll(pResp.Body)
	_ = pResp.Body.Close()
	if pResp.StatusCode != http.StatusOK || !strings.Contains(string(pBody), "demo-chart") {
		t.Fatalf("unexpected /api/projects response (%d): %s", pResp.StatusCode, string(pBody))
	}
}

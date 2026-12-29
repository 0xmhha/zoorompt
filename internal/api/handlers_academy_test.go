package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

func newAcademyTestMux(t *testing.T) (*http.ServeMux, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	srv := &Server{
		deps: Dependencies{
			Store: st,
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/academy/tracks", srv.handleListAcademyTracks)
	mux.HandleFunc("POST /api/academy/modules/{moduleId}/steps/{stepId}/check", srv.handleCheckAcademyStep)
	return mux, st
}

func doAcademyRequest(t *testing.T, mux *http.ServeMux, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch v := body.(type) {
		case string:
			buf.WriteString(v)
		default:
			if err := json.NewEncoder(&buf).Encode(v); err != nil {
				t.Fatalf("encode request body: %v", err)
			}
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestAcademyHandlers_ListTracksAndFilterByProvider(t *testing.T) {
	mux, _ := newAcademyTestMux(t)

	// 1. Unfiltered GET /api/academy/tracks returns all 3 tracks, 9 modules, 18 steps.
	rec := doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/academy/tracks status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	var allResp AcademyTracksResponseDTO
	decodeStrict(t, rec.Body.Bytes(), &allResp)

	if len(allResp.Tracks) != 3 {
		t.Fatalf("len(Tracks) = %d, want 3", len(allResp.Tracks))
	}
	gotProviders := []string{
		allResp.Tracks[0].ProviderTrack,
		allResp.Tracks[1].ProviderTrack,
		allResp.Tracks[2].ProviderTrack,
	}
	wantProviders := []string{"anthropic", "openai", "google"}
	for i := range wantProviders {
		if gotProviders[i] != wantProviders[i] {
			t.Fatalf("Tracks[%d].ProviderTrack = %q, want %q", i, gotProviders[i], wantProviders[i])
		}
	}
	if allResp.TotalModules != 9 {
		t.Fatalf("TotalModules = %d, want 9", allResp.TotalModules)
	}
	if allResp.TotalSteps != 18 {
		t.Fatalf("TotalSteps = %d, want 18", allResp.TotalSteps)
	}
	if allResp.CompletedCount != 0 {
		t.Fatalf("CompletedCount = %d, want 0", allResp.CompletedCount)
	}
	if allResp.CompletedSteps == nil || len(allResp.CompletedSteps) != 0 {
		t.Fatalf("CompletedSteps = %#v, want empty non-nil map", allResp.CompletedSteps)
	}

	// 2. ?provider=anthropic|openai|google filters cleanly to 1 track (3 modules, 6 steps).
	for _, provider := range []string{"anthropic", "openai", "google"} {
		rec = doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks?provider="+provider, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/academy/tracks?provider=%s status = %d, want 200; body=%s", provider, rec.Code, rec.Body.String())
		}
		var filtered AcademyTracksResponseDTO
		decodeStrict(t, rec.Body.Bytes(), &filtered)
		if len(filtered.Tracks) != 1 || filtered.Tracks[0].ProviderTrack != provider {
			t.Fatalf("provider=%s returned unexpected tracks: %+v", provider, filtered.Tracks)
		}
		if filtered.TotalModules != 3 {
			t.Fatalf("provider=%s TotalModules = %d, want 3", provider, filtered.TotalModules)
		}
		if filtered.TotalSteps != 6 {
			t.Fatalf("provider=%s TotalSteps = %d, want 6", provider, filtered.TotalSteps)
		}
		if filtered.CompletedSteps == nil {
			t.Fatalf("provider=%s CompletedSteps is nil, want non-nil map", provider)
		}
	}

	// 3. Unknown provider is rejected with 400.
	rec = doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks?provider=unknown", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/academy/tracks?provider=unknown status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	var errEnv ErrorEnvelope
	decodeStrict(t, rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeValidationError {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodeValidationError)
	}
}

func TestAcademyHandlers_CheckStepFailPassAndPersistProgress(t *testing.T) {
	mux, _ := newAcademyTestMux(t)

	// Fetch curriculum to obtain the starter & reference prompts for a real step.
	listRec := doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks?provider=anthropic", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("initial list status = %d; body=%s", listRec.Code, listRec.Body.String())
	}
	var initial AcademyTracksResponseDTO
	decodeStrict(t, listRec.Body.Bytes(), &initial)
	mod := initial.Tracks[0].Modules[0]
	step := mod.Steps[0]
	stepPath := "/api/academy/modules/" + mod.ModuleID + "/steps/" + step.StepID + "/check"
	stepKey := mod.ModuleID + ":" + step.StepID

	// 1. Starter prompt fails deterministic assertions (200 OK, Passed: false, Score < 100).
	failRec := doAcademyRequest(t, mux, http.MethodPost, stepPath, AcademyCheckStepRequest{
		Prompt: step.StarterPrompt,
	})
	if failRec.Code != http.StatusOK {
		t.Fatalf("starter check status = %d, want 200; body=%s", failRec.Code, failRec.Body.String())
	}
	var failRes tutorial.AcademyCheckResult
	decodeStrict(t, failRec.Body.Bytes(), &failRes)
	if failRes.Passed {
		t.Fatalf("expected starter prompt to fail, got Passed=true (score=%.2f)", failRes.Score)
	}
	if failRes.Score >= 100 {
		t.Fatalf("expected starter prompt Score < 100, got %.2f", failRes.Score)
	}
	if failRes.ProgressID == "" {
		t.Fatalf("expected non-empty ProgressID for recorded checked_fail event")
	}
	if len(failRes.Checks) == 0 {
		t.Fatalf("expected non-empty Checks breakdown")
	}

	// Verify failed check does not mark step completed.
	afterFailRec := doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks", nil)
	if afterFailRec.Code != http.StatusOK {
		t.Fatalf("list after fail status = %d", afterFailRec.Code)
	}
	var afterFail AcademyTracksResponseDTO
	decodeStrict(t, afterFailRec.Body.Bytes(), &afterFail)
	if afterFail.CompletedCount != 0 || afterFail.CompletedSteps[stepKey] {
		t.Fatalf("expected failed step not to count as completed, got count=%d map=%v", afterFail.CompletedCount, afterFail.CompletedSteps)
	}

	// 2. Reference prompt passes (200 OK, Passed: true, Score == 100, non-empty ProgressID).
	passRec := doAcademyRequest(t, mux, http.MethodPost, stepPath, AcademyCheckStepRequest{
		Prompt: step.ReferencePrompt,
	})
	if passRec.Code != http.StatusOK {
		t.Fatalf("reference check status = %d, want 200; body=%s", passRec.Code, passRec.Body.String())
	}
	var passRes tutorial.AcademyCheckResult
	decodeStrict(t, passRec.Body.Bytes(), &passRes)
	if !passRes.Passed {
		t.Fatalf("expected reference prompt to pass, got Passed=false (score=%.2f, checks=%+v)", passRes.Score, passRes.Checks)
	}
	if passRes.Score != 100 {
		t.Fatalf("expected reference prompt Score == 100, got %.2f", passRes.Score)
	}
	if passRes.ProgressID == "" {
		t.Fatalf("expected non-empty ProgressID for recorded checked_pass event")
	}
	if passRes.ModuleID != mod.ModuleID || passRes.StepID != step.StepID || passRes.ProviderTrack != "anthropic" {
		t.Fatalf("unexpected result identity: %+v", passRes)
	}

	// 3. Subsequent GET /api/academy/tracks reflects persisted completion progress.
	afterPassRec := doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks", nil)
	if afterPassRec.Code != http.StatusOK {
		t.Fatalf("list after pass status = %d", afterPassRec.Code)
	}
	var afterPass AcademyTracksResponseDTO
	decodeStrict(t, afterPassRec.Body.Bytes(), &afterPass)
	if afterPass.CompletedCount != 1 {
		t.Fatalf("CompletedCount = %d, want 1", afterPass.CompletedCount)
	}
	if !afterPass.CompletedSteps[stepKey] {
		t.Fatalf("expected completedSteps[%q] == true, got %v", stepKey, afterPass.CompletedSteps)
	}
	if afterPass.Tracks[0].CompletedSteps != 1 {
		t.Fatalf("anthropic track CompletedSteps = %d, want 1", afterPass.Tracks[0].CompletedSteps)
	}

	// Provider-filtered view scopes CompletedCount and CompletedSteps to the selected provider.
	openaiRec := doAcademyRequest(t, mux, http.MethodGet, "/api/academy/tracks?provider=openai", nil)
	if openaiRec.Code != http.StatusOK {
		t.Fatalf("list openai after anthropic pass status = %d", openaiRec.Code)
	}
	var openaiResp AcademyTracksResponseDTO
	decodeStrict(t, openaiRec.Body.Bytes(), &openaiResp)
	if openaiResp.CompletedCount != 0 || len(openaiResp.CompletedSteps) != 0 {
		t.Fatalf("expected 0 completed steps for openai track, got count=%d map=%v", openaiResp.CompletedCount, openaiResp.CompletedSteps)
	}

	// 4. Unknown module and unknown step return 404 NOT_FOUND.
	unknownModRec := doAcademyRequest(t, mux, http.MethodPost, "/api/academy/modules/no-such-module/steps/"+step.StepID+"/check", AcademyCheckStepRequest{
		Prompt: step.ReferencePrompt,
	})
	if unknownModRec.Code != http.StatusNotFound {
		t.Fatalf("unknown module status = %d, want 404; body=%s", unknownModRec.Code, unknownModRec.Body.String())
	}
	var errEnv ErrorEnvelope
	decodeStrict(t, unknownModRec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeNotFound {
		t.Fatalf("unknown module error code = %q, want %q", errEnv.Error.Code, CodeNotFound)
	}

	unknownStepRec := doAcademyRequest(t, mux, http.MethodPost, "/api/academy/modules/"+mod.ModuleID+"/steps/no-such-step/check", AcademyCheckStepRequest{
		Prompt: step.ReferencePrompt,
	})
	if unknownStepRec.Code != http.StatusNotFound {
		t.Fatalf("unknown step status = %d, want 404; body=%s", unknownStepRec.Code, unknownStepRec.Body.String())
	}
	decodeStrict(t, unknownStepRec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeNotFound {
		t.Fatalf("unknown step error code = %q, want %q", errEnv.Error.Code, CodeNotFound)
	}

	// 5. Empty, whitespace-only, and invalid JSON payloads return 400.
	for _, tc := range []struct {
		name string
		body any
	}{
		{name: "empty prompt", body: AcademyCheckStepRequest{Prompt: ""}},
		{name: "whitespace prompt", body: AcademyCheckStepRequest{Prompt: "   \n\t  "}},
		{name: "unknown runId", body: AcademyCheckStepRequest{Prompt: step.ReferencePrompt, RunID: "run-does-not-exist"}},
		{name: "malformed json", body: "{not-json"},
	} {
		rec := doAcademyRequest(t, mux, http.MethodPost, stepPath, tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400; body=%s", tc.name, rec.Code, rec.Body.String())
		}
		var env ErrorEnvelope
		decodeStrict(t, rec.Body.Bytes(), &env)
		if env.Error.Code != CodeValidationError {
			t.Fatalf("%s: error code = %q, want %q", tc.name, env.Error.Code, CodeValidationError)
		}
	}
}

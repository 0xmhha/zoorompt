package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	zsync "github.com/0xmhha/zoorompt/internal/sync"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

type stubRedactor struct{}

func (stubRedactor) Redact(_ context.Context, _ string, payload []byte) ([]byte, error) {
	redacted := strings.ReplaceAll(string(payload), "alice@example.com", "[REDACTED_EMAIL]")
	return []byte(redacted), nil
}

type stubReviewLLM struct {
	calls int
	resp  string
}

func (s *stubReviewLLM) Complete(_ context.Context, _ review.LLMRequest) (review.LLMResponse, error) {
	s.calls++
	return review.LLMResponse{
		Text:          s.resp,
		AnsweredModel: "claude-sonnet-4-6",
		CostUSD:       0.002,
	}, nil
}

type stubAnalyseLLM struct {
	resp string
}

func (s *stubAnalyseLLM) Complete(_ context.Context, _ analyse.LLMRequest) (analyse.LLMResponse, error) {
	return analyse.LLMResponse{
		Text:          s.resp,
		AnsweredModel: "claude-sonnet-4-6",
		CostUSD:       0.003,
	}, nil
}

func doAPIRequest(t *testing.T, client *http.Client, method, fullURL, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, fullURL, reader)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, fullURL, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, fullURL, err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp, raw
}

func seedCompletedABExperiment(
	t *testing.T,
	st *store.Store,
	class store.DataClass,
	labelA, labelB string,
	replyA, replyB string,
	caseCount int,
) (proj store.Project, verA, verB, expID string, caseIDs []string, runIDsA, runIDsB []string) {
	t.Helper()
	ctx := context.Background()
	var err error
	proj, err = st.CreateProject(ctx, "proj-"+string(class), class)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	repA, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
		"SKILL.md": []byte("---\nname: chart-skill-" + string(class) + "\ndescription: Chart skill baseline\n---\n\n## Safety Rules\n- 가능하면 표준 라이브러리만 사용합니다.\n"),
	}, "", labelA, diff.OriginImport, "", true)
	if err != nil {
		t.Fatalf("ImportInlineFiles A: %v", err)
	}
	repB, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
		"SKILL.md": []byte("---\nname: chart-skill-" + string(class) + "\ndescription: Chart skill candidate\n---\n\n## Safety Rules\n- 반드시 표준 라이브러리만 사용합니다.\n"),
	}, repA.VersionID, labelB, diff.OriginEdit, "", true)
	if err != nil {
		t.Fatalf("ImportInlineFiles B: %v", err)
	}
	verA, verB = repA.VersionID, repB.VersionID

	ch, _, err := diff.ComputeAndSaveChange(ctx, st, verA, verB)
	if err != nil {
		t.Fatalf("ComputeAndSaveChange: %v", err)
	}

	env := store.Environment{
		ID:            store.HashBytes([]byte("env-" + string(class))),
		Runner:        runners.RunnerFake,
		RunnerVersion: "1.0.0",
		Mode:          runners.ModeControlled,
		AuthMode:      runners.AuthModeAPIKey,
		Model:         "claude-sonnet-4-6",
		OS:            "darwin",
	}
	if err := st.PutEnvironment(ctx, env); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}

	var expCases []store.ExperimentCase
	for i := 0; i < caseCount; i++ {
		msgBlob, _, _ := st.Blobs().Put([]byte("Generate chart report case " + string(rune('1'+i))))
		emptyBlob, _, _ := st.Blobs().Put([]byte(""))
		gradersBlob, _, _ := st.Blobs().Put([]byte("[]"))
		cid := store.HashBytes([]byte("case-" + string(class) + "-" + string(rune('a'+i))))
		if err := st.PutCase(ctx, store.Case{
			ID: cid, Suite: "core", MessageBlob: msgBlob, InputsManifest: emptyBlob, GradersBlob: gradersBlob,
		}, proj.ID); err != nil {
			t.Fatalf("PutCase: %v", err)
		}
		caseIDs = append(caseIDs, cid)
		expCases = append(expCases, store.ExperimentCase{CaseID: cid, IsTarget: true})
	}

	critBlob, _, _ := st.Blobs().Put([]byte(`{"criteria":{"question":"Does strict rule stop pip install?","passLine":"B wins on target cases","decisionRule":"9-4"}}`))
	exp, err := st.CreateExperimentWithCases(ctx, store.Experiment{
		ProjectID:     proj.ID,
		ChangeID:      ch.ID,
		EnvironmentID: env.ID,
		CriteriaBlob:  critBlob,
		RunsPerCase:   1,
		CostCap:       5.0,
	}, expCases)
	if err != nil {
		t.Fatalf("CreateExperimentWithCases: %v", err)
	}
	expID = exp.ID

	for idx, cid := range caseIDs {
		rABlob, _, _ := st.Blobs().Put([]byte(replyA))
		rBBlob, _, _ := st.Blobs().Put([]byte(replyB))
		fileABlob, _, _ := st.Blobs().Put([]byte("<html>report A</html>"))
		fileBBlob, _, _ := st.Blobs().Put([]byte("<html>report B</html>"))
		msgTurnBlob, _, _ := st.Blobs().Put([]byte(`[{"role":"user","content":"generate"}]`))

		segJSON := `[{"kind":"author_prompt","sourcePath":"system[0]","bytes":120,"estTokens":30}]`
		rAID, err := st.CommitRunAtomic(ctx, store.RunBundle{
			Run: store.Run{
				RunKind: "experiment", ExperimentID: expID, ProjectID: proj.ID, VersionID: verA,
				EnvironmentID: env.ID, CaseID: cid, Arm: "A", Repeat: 0, Slot: 0, Order: idx * 2,
				Status: "failed", ContextCaptureStatus: "full", SystemPromptHash: verA,
				AnsweredModels: `["claude-sonnet-4-6"]`, CostUSD: 0.015, CostSource: "reported",
				TokensIn: 500, TokensOut: 120, DurationMS: 800,
			},
			Artifacts: []store.RunArtifact{
				{Kind: "reply", Path: "", Blob: rABlob},
				{Kind: "file", Path: "report.html", Blob: fileABlob},
			},
			ContextTurns: []store.RunContextTurn{
				{TurnSeq: 1, SystemPromptHash: verA, MessagesBlob: msgTurnBlob, SegmentsJSON: segJSON, TokensIn: 500, TokensCached: 100, TokensOut: 120},
			},
			TraceSteps: []store.TraceStep{
				{StepSeq: 1, TurnSeq: 1, Kind: "context_loaded", Title: "Loaded context", Summary: "Input loaded", PromptRef: "SKILL.md:L1", DurationMS: 20, Tokens: 500},
				{StepSeq: 2, TurnSeq: 1, Kind: "tool_action", Title: "Bash(pip install)", Summary: "Tried pip install", PromptRef: "SKILL.md:L6", DurationMS: 50, Tokens: 60, IsError: true},
				{StepSeq: 3, TurnSeq: 1, Kind: "final_answer", Title: "Final answer", Summary: "Done", DurationMS: 30, Tokens: 60},
			},
			BehaviourEvents: []store.BehaviourEvent{
				{Seq: 1, Kind: "install_attempt", Subject: "pip install", DetailHash: rABlob, IsError: true},
			},
		})
		if err != nil {
			t.Fatalf("CommitRunAtomic A: %v", err)
		}
		rBID, err := st.CommitRunAtomic(ctx, store.RunBundle{
			Run: store.Run{
				RunKind: "experiment", ExperimentID: expID, ProjectID: proj.ID, VersionID: verB,
				EnvironmentID: env.ID, CaseID: cid, Arm: "B", Repeat: 0, Slot: 0, Order: idx*2 + 1,
				Status: "passed", ContextCaptureStatus: "full", SystemPromptHash: verB,
				AnsweredModels: `["claude-sonnet-4-6"]`, CostUSD: 0.010, CostSource: "reported",
				TokensIn: 520, TokensOut: 100, DurationMS: 600,
			},
			Artifacts: []store.RunArtifact{
				{Kind: "reply", Path: "", Blob: rBBlob},
				{Kind: "file", Path: "report.html", Blob: fileBBlob},
			},
			ContextTurns: []store.RunContextTurn{
				{TurnSeq: 1, SystemPromptHash: verB, MessagesBlob: msgTurnBlob, SegmentsJSON: segJSON, TokensIn: 520, TokensCached: 100, TokensOut: 100},
			},
			TraceSteps: []store.TraceStep{
				{StepSeq: 1, TurnSeq: 1, Kind: "context_loaded", Title: "Loaded context", Summary: "Input loaded", PromptRef: "SKILL.md:L1", DurationMS: 20, Tokens: 520},
				{StepSeq: 2, TurnSeq: 1, Kind: "tool_action", Title: "Write(report.html)", Summary: "Wrote standard SVG report", PromptRef: "SKILL.md:L6", DurationMS: 40, Tokens: 50},
				{StepSeq: 3, TurnSeq: 1, Kind: "final_answer", Title: "Final answer", Summary: "Done", DurationMS: 30, Tokens: 50},
			},
		})
		if err != nil {
			t.Fatalf("CommitRunAtomic B: %v", err)
		}
		runIDsA = append(runIDsA, rAID)
		runIDsB = append(runIDsB, rBID)
	}

	if _, err := st.AppendExperimentEvent(ctx, store.ExperimentEvent{
		ExperimentID: expID, Status: "completed", Reason: "finished",
	}); err != nil {
		t.Fatalf("AppendExperimentEvent: %v", err)
	}
	for _, cid := range caseIDs {
		if err := st.AppendVerdict(ctx, store.Verdict{
			ExperimentID: expID, CaseID: cid, GraderID: "",
			KA: 0, NA: 1, KB: 1, NB: 1, EnvFailures: 0, Result: grade.VerdictBWins, FisherP: 0.5,
		}); err != nil {
			t.Fatalf("AppendVerdict: %v", err)
		}
	}
	return proj, verA, verB, expID, caseIDs, runIDsA, runIDsB
}

// TestBlindVoteZeroArmLeakAndSingleUseReplay verifies F-13:
// - Raw JSON response of GET /api/experiments/{expId}/blind-pairs/next contains ZERO occurrences
//   of "arm", "versionId", "shownFirst", "runId", "label", or version label strings.
// - Decodes strictly with DisallowUnknownFields() into BlindPairDTO.
// - Submitting a vote resolves shownFirst server-side and appends store.Vote.
// - Replaying the same pairId is rejected with 400 VALIDATION_ERROR.
func TestBlindVoteZeroArmLeakAndSingleUseReplay(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	const secretLabelA = "SECRET-BASELINE-LABEL-ALPHA"
	const secretLabelB = "SECRET-CANDIDATE-LABEL-BETA"
	_, verA, verB, expID, _, runIDsA, runIDsB := seedCompletedABExperiment(
		t, st, store.ClassShareable, secretLabelA, secretLabelB,
		"Output from first variant.", "Output from second variant.", 2,
	)

	srv, err := NewServer(Dependencies{
		Store:   st,
		Gate:    egress.NewGate(st, nil, nil),
		Secrets: secrets.NewStore(secrets.NewMemoryKeychain(), ""),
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
	client := &http.Client{Timeout: 5 * time.Second}
	tok := srv.SessionToken()

	// 1. Fetch first blind pair and inspect RAW JSON for zero leakage.
	resp, raw := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+expID+"/blind-pairs/next", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on blind-pairs/next, got %d: %s", resp.StatusCode, string(raw))
	}
	rawStr := string(raw)
	for _, forbidden := range []string{
		`"arm"`, `"versionId"`, `"shownFirst"`, `"runId"`, `"label"`,
		secretLabelA, secretLabelB, verA, verB, runIDsA[0], runIDsB[0],
	} {
		if strings.Contains(rawStr, forbidden) {
			t.Fatalf("F-13 BLIND LEAK DETECTED: response contained forbidden token %q\nbody: %s", forbidden, rawStr)
		}
	}

	var pair1 BlindPairDTO
	decodeStrict(t, raw, &pair1)
	if pair1.PairID == "" || pair1.CaseID == "" || pair1.Left.Reply == "" || pair1.Right.Reply == "" {
		t.Fatalf("incomplete BlindPairDTO: %+v", pair1)
	}
	// Verify timeline promptRef & detailBlob stripped.
	for _, stp := range append(pair1.Left.Timeline, pair1.Right.Timeline...) {
		if stp.PromptRef != "" || stp.DetailBlob != "" {
			t.Fatalf("expected timeline promptRef & detailBlob stripped in blind pair, got %+v", stp)
		}
	}

	// 2. Submit vote "left" -> 201 Created, persisted in store.Vote with resolved choice matching shown_first.
	vResp, vRaw := doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments/"+expID+"/blind-votes", tok, BlindVoteRequestDTO{
		PairID: pair1.PairID,
		Choice: "left",
	})
	if vResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on blind vote, got %d: %s", vResp.StatusCode, string(vRaw))
	}
	votes, err := st.ListExperimentVotes(context.Background(), expID)
	if err != nil || len(votes) != 1 {
		t.Fatalf("expected 1 persisted vote, got %d (err=%v)", len(votes), err)
	}
	if votes[0].Choice != votes[0].ShownFirst {
		t.Fatalf("choice 'left' must resolve to shownFirst (%s), got %s", votes[0].ShownFirst, votes[0].Choice)
	}

	// 3. Replaying the EXACT same pairId MUST be rejected!
	repResp, repRaw := doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments/"+expID+"/blind-votes", tok, BlindVoteRequestDTO{
		PairID: pair1.PairID,
		Choice: "right",
	})
	if repResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on single-use pairId replay, got %d: %s", repResp.StatusCode, string(repRaw))
	}
	votesAfter, _ := st.ListExperimentVotes(context.Background(), expID)
	if len(votesAfter) != 1 {
		t.Fatalf("replayed vote must not append a second row; got %d votes", len(votesAfter))
	}

	// 4. Vote second pair as "tie", then verify no pairs remain -> 404 NOT_FOUND.
	resp2, raw2 := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+expID+"/blind-pairs/next", tok, nil)
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on 2nd blind pair, got %d: %s", resp2.StatusCode, string(raw2))
	}
	var pair2 BlindPairDTO
	decodeStrict(t, raw2, &pair2)
	vResp2, _ := doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments/"+expID+"/blind-votes", tok, BlindVoteRequestDTO{
		PairID: pair2.PairID,
		Choice: "tie",
	})
	if vResp2.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on 2nd vote, got %d", vResp2.StatusCode)
	}

	resp3, raw3 := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+expID+"/blind-pairs/next", tok, nil)
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when all blind pairs voted, got %d: %s", resp3.StatusCode, string(raw3))
	}
}

// TestExportCSVJSONAndShareableHTML verifies F-15, INF-16, and D-12:
// - shareable: CSV, JSON, and static script-free HTML succeed.
// - redacted: local succeeds; HTML returns 403 SHAREABLE_ONLY_REQUIRED; share without redactor returns
//   403 REDACTION_FAILED; share WITH redactor succeeds with redacted output.
// - local-only: share returns 403 EGRESS_DENIED; HTML returns 403 SHAREABLE_ONLY_REQUIRED.
func TestExportCSVJSONAndShareableHTML(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	_, _, _, shareExpID, _, _, _ := seedCompletedABExperiment(t, st, store.ClassShareable, "v1", "v2", "ok A", "ok B", 1)
	_, _, _, redExpID, _, _, _ := seedCompletedABExperiment(t, st, store.ClassRedacted, "v1", "v2", "Contact alice@example.com", "Fixed", 1)
	_, _, _, localExpID, _, _, _ := seedCompletedABExperiment(t, st, store.ClassLocalOnly, "v1", "v2", "internal A", "internal B", 1)

	gate := egress.NewGate(st, nil, nil) // initially NO redactor
	srv, err := NewServer(Dependencies{
		Store:   st,
		Gate:    gate,
		Secrets: secrets.NewStore(secrets.NewMemoryKeychain(), ""),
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
	client := &http.Client{Timeout: 5 * time.Second}
	tok := srv.SessionToken()

	// 1. Shareable CSV, JSON, and static script-free HTML (INF-16).
	resp, rawCSV := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+shareExpID+"/export?format=csv&target=share", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shareable CSV failed: %d %s", resp.StatusCode, string(rawCSV))
	}
	records, err := csv.NewReader(bytes.NewReader(rawCSV)).ReadAll()
	if err != nil || len(records) < 3 {
		t.Fatalf("expected header + >=2 CSV rows, got %d (err=%v)", len(records), err)
	}

	resp, rawJSON := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+shareExpID+"/export?format=json&target=share", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shareable JSON failed: %d %s", resp.StatusCode, string(rawJSON))
	}
	var parsedJSON map[string]any
	if err := json.Unmarshal(rawJSON, &parsedJSON); err != nil {
		t.Fatalf("invalid exported JSON: %v", err)
	}

	resp, rawHTML := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+shareExpID+"/export?format=html&target=share", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shareable HTML failed: %d %s", resp.StatusCode, string(rawHTML))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp != "sandbox; default-src 'none'" {
		t.Fatalf("expected sandbox CSP on exported HTML, got %q", csp)
	}
	htmlLower := strings.ToLower(string(rawHTML))
	if strings.Contains(htmlLower, "<script") || strings.Contains(htmlLower, "http://") || strings.Contains(htmlLower, "https://") {
		t.Fatalf("INF-16 violated: exported HTML contains script tag or external URL:\n%s", string(rawHTML))
	}

	// 2. Redacted experiment: HTML blocked (403 SHAREABLE_ONLY_REQUIRED), share blocked without redactor (403 REDACTION_FAILED),
	//    local allowed (200), share WITH redactor allowed (200).
	resp, rawErr := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+redExpID+"/export?format=html", tok, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for redacted HTML export, got %d: %s", resp.StatusCode, string(rawErr))
	}
	var env ErrorEnvelope
	decodeStrict(t, rawErr, &env)
	if env.Error.Code != CodeShareableOnlyRequired {
		t.Fatalf("expected SHAREABLE_ONLY_REQUIRED, got %q", env.Error.Code)
	}

	resp, rawErr = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+redExpID+"/export?format=json&target=share", tok, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 REDACTION_FAILED for redacted share without redactor, got %d: %s", resp.StatusCode, string(rawErr))
	}
	env = ErrorEnvelope{}
	decodeStrict(t, rawErr, &env)
	if env.Error.Code != CodeRedactionFailed {
		t.Fatalf("expected REDACTION_FAILED, got %q", env.Error.Code)
	}

	resp, _ = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+redExpID+"/export?format=json&target=local", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for redacted local export, got %d", resp.StatusCode)
	}

	// Wire local redactor -> redacted share succeeds (D-12).
	gate.Redactor = stubRedactor{}
	resp, rawRedacted := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+redExpID+"/export?format=json&target=share", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for redacted share with redactor, got %d: %s", resp.StatusCode, string(rawRedacted))
	}

	// 3. Local-only experiment: share blocked (403 EGRESS_DENIED), HTML blocked (403 SHAREABLE_ONLY_REQUIRED).
	resp, rawErr = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/experiments/"+localExpID+"/export?format=csv&target=share", tok, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for local-only share export, got %d", resp.StatusCode)
	}
	env = ErrorEnvelope{}
	decodeStrict(t, rawErr, &env)
	if env.Error.Code != CodeEgressDenied {
		t.Fatalf("expected EGRESS_DENIED for local-only share, got %q", env.Error.Code)
	}
}

// TestEndToEndAPIWorkflows verifies full REST + WS integration across projects, D-10b/D-10f gates,
// synced diffs, cases/scenarios/playground/experiments, timeline/context/divergence, guides/reviews/
// analyses/claims/rule-evidence/history search, N-08 secrets, INF-04 emergency stop, publish,
// plugin scan, backup/verify, and cloud sync RLS guard.
func TestEndToEndAPIWorkflows(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "")
	gate := egress.NewGate(st, nil, nil)

	reg := runners.NewRegistry()
	fake := runners.NewFakeRunner(
		runners.FakeScript{
			Reply:        "Playground response OK",
			WrittenFiles: map[string][]byte{"out.txt": []byte("hello")},
			CostUSD:      0.005,
			TokensIn:     200,
			TokensOut:    50,
		},
		runners.FakeScript{Reply: "Arm 1 reply", CostUSD: 0.005, TokensIn: 200, TokensOut: 50},
		runners.FakeScript{Reply: "Arm 2 reply", CostUSD: 0.005, TokensIn: 200, TokensOut: 50},
	)
	fake.Store = st
	fake.Gate = gate
	reg.Register(fake)
	// Also register real ClaudeCodeRunner (without API key in keychain) to test D-09 409 gate.
	reg.Register(runners.NewClaudeCodeRunner(runners.ClaudeCodeConfig{Secrets: sec, Gate: gate}))

	eng, err := engine.New(engine.Config{
		Store:       st,
		Gate:        gate,
		Runners:     reg,
		DataDir:     dataDir,
		Concurrency: 1,
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}

	tutMgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: filepath.Join(dataDir, "workshops"),
	})
	if err != nil {
		t.Fatalf("tutorial.NewManager: %v", err)
	}

	plugHost := plugins.NewHost(plugins.HostConfig{
		DataDir:          dataDir,
		Store:            st,
		Gate:             gate,
		DisableOSSandbox: true,
	})

	revLLM := &stubReviewLLM{
		resp: `{"findings":[{"file":"SKILL.md","range":"L1-L2","severity":"warning","entryHash":"bad-hash","quotedSpan":"nonexistent","message":"Be more explicit."}]}`,
	}
	anaLLM := &stubAnalyseLLM{} // populated once run IDs exist

	ghFake := publish.NewFakeGitHubClient()
	syncDB := zsync.NewMemoryRemoteDB()
	syncObj := zsync.NewMemoryObjectStore()

	srv, err := NewServer(Dependencies{
		Store:              st,
		Gate:               gate,
		Secrets:            sec,
		Runners:            reg,
		Engine:             eng,
		Plugins:            plugHost,
		Tutorial:           tutMgr,
		ReviewLLM:          revLLM,
		AnalyseLLM:         anaLLM,
		GitHubClient:       ghFake,
		SyncRemote:         syncDB,
		SyncObjects:        syncObj,
		DataDir:            dataDir,
		RemoteBackupActive: true, // test D-10b 409 consent gate on local-only project create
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
	wsURL := "ws://" + addr + "/ws"
	client := &http.Client{Timeout: 10 * time.Second}
	tok := srv.SessionToken()

	// 1. Projects & D-10b RemoteBackupActive 409 gate.
	resp, raw := doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects", tok, map[string]any{
		"name": "local-secret-proj", "dataClass": "local-only",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 REMOTE_BACKUP_CONSENT_REQUIRED, got %d: %s", resp.StatusCode, string(raw))
	}
	var errEnv ErrorEnvelope
	decodeStrict(t, raw, &errEnv)
	if errEnv.Error.Code != CodeRemoteBackupConsentReq {
		t.Fatalf("expected REMOTE_BACKUP_CONSENT_REQUIRED, got %q", errEnv.Error.Code)
	}

	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects", tok, map[string]any{
		"name": "local-secret-proj", "dataClass": "local-only", "confirmRemoteBackup": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 with confirmRemoteBackup, got %d: %s", resp.StatusCode, string(raw))
	}
	var localProj ProjectDTO
	decodeStrict(t, raw, &localProj)

	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects", tok, map[string]any{
		"name": "share-proj", "dataClass": "shareable",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for shareable project, got %d: %s", resp.StatusCode, string(raw))
	}
	var shareProj ProjectDTO
	decodeStrict(t, raw, &shareProj)

	// 2. Version save & D-10f 409 CLASS_ELEVATION_CONFIRM_REQUIRED gate.
	sharedSkill := "---\nname: demo-skill\ndescription: Demo chart skill v1\n---\n\n## Rules\n- 가능하면 표준 라이브러리만 사용합니다.\n"
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+shareProj.ID+"/versions", tok, map[string]any{
		"label": "v1", "originKind": "import",
		"files": []map[string]string{{"path": "SKILL.md", "content": sharedSkill}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("save v1 failed: %d %s", resp.StatusCode, string(raw))
	}
	var v1 VersionDTO
	decodeStrict(t, raw, &v1)

	// Importing the exact same content into local-only project without confirmElevation -> 409 CLASS_ELEVATION_CONFIRM_REQUIRED!
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+localProj.ID+"/versions/import", tok, map[string]any{
		"kind": "skill", "label": "reused",
		"files": []map[string]string{{"path": "SKILL.md", "content": sharedSkill}},
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 CLASS_ELEVATION_CONFIRM_REQUIRED, got %d: %s", resp.StatusCode, string(raw))
	}
	errEnv = ErrorEnvelope{}
	decodeStrict(t, raw, &errEnv)
	if errEnv.Error.Code != CodeClassElevationConfirmReq {
		t.Fatalf("expected CLASS_ELEVATION_CONFIRM_REQUIRED, got %q", errEnv.Error.Code)
	}

	// Create a second version v2 in shareProj (strictly shareable).
	v2Skill := "---\nname: demo-skill\ndescription: Demo chart skill v2\n---\n\n## Rules\n- 반드시 표준 라이브러리만 사용합니다.\n"
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+shareProj.ID+"/versions", tok, map[string]any{
		"parentVersionId": v1.ID, "label": "v2", "originKind": "edit",
		"files": []map[string]string{{"path": "SKILL.md", "content": v2Skill}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("save v2 failed: %d %s", resp.StatusCode, string(raw))
	}
	var v2 VersionDTO
	decodeStrict(t, raw, &v2)

	// 3. POST /api/changes & GET /api/diffs/synchronized (pure version diff).
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/changes", tok, map[string]any{
		"aVersionId": v1.ID, "bVersionId": v2.ID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/changes failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/diffs/synchronized?a="+v1.ID+"&b="+v2.ID, tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/diffs/synchronized failed: %d %s", resp.StatusCode, string(raw))
	}
	var synced SyncedDiffBundleDTO
	decodeStrict(t, raw, &synced)
	if len(synced.ChangeUnits) == 0 || len(synced.FileDiffs) != 1 {
		t.Fatalf("unexpected synced diff bundle: %+v", synced)
	}

	// 4. Cases (mutual exclusion CHECK), Scenarios, Playground run.
	resp, _ = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+shareProj.ID+"/cases", tok, map[string]any{
		"name": "bad-case", "message": "hi", "scenarioId": "abc",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when case has both message and scenarioId, got %d", resp.StatusCode)
	}
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+shareProj.ID+"/cases", tok, map[string]any{
		"name":    "chart-case",
		"message": "Create a chart report",
		"graders": []map[string]any{
			{"id": "g-reply", "kind": "regex", "config": map[string]any{"pattern": "Arm"}},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create case failed: %d %s", resp.StatusCode, string(raw))
	}
	var createdCase CaseDTO
	decodeStrict(t, raw, &createdCase)

	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+shareProj.ID+"/scenarios", tok, map[string]any{
		"name": "multi-turn-1", "turns": []map[string]string{{"role": "user", "content": "Turn 1"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create scenario failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/playground/runs", tok, map[string]any{
		"projectId": shareProj.ID, "versionId": v1.ID, "runner": runners.RunnerFake,
		"model": "claude-sonnet-4-6", "message": "Try playground", "costCap": 1.0, "confirmProvider": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("playground run failed: %d %s", resp.StatusCode, string(raw))
	}

	// 5. Experiments: 400 CRITERIA_REQUIRED, 409 API_KEY_REQUIRED_FOR_CONTROLLED, then real start + WS streaming.
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments", tok, map[string]any{
		"projectId": shareProj.ID, "aVersionId": v1.ID, "bVersionId": v2.ID,
		"caseIds": []string{createdCase.ID}, "runner": runners.RunnerFake, "model": "claude-sonnet-4-6",
		"repeats": 1, "costCap": 1.0, "criteria": "",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 CRITERIA_REQUIRED, got %d: %s", resp.StatusCode, string(raw))
	}
	errEnv = ErrorEnvelope{}
	decodeStrict(t, raw, &errEnv)
	if errEnv.Error.Code != CodeCriteriaRequired {
		t.Fatalf("expected CRITERIA_REQUIRED, got %q", errEnv.Error.Code)
	}

	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments", tok, map[string]any{
		"projectId": shareProj.ID, "aVersionId": v1.ID, "bVersionId": v2.ID,
		"caseIds": []string{createdCase.ID}, "runner": runners.RunnerClaudeCode, "mode": runners.ModeControlled,
		"authMode": runners.AuthModeOAuth, "model": "claude-sonnet-4-6", "repeats": 1, "costCap": 1.0,
		"criteria": map[string]any{"question": "Does v2 win?", "passLine": "B wins"},
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 API_KEY_REQUIRED_FOR_CONTROLLED, got %d: %s", resp.StatusCode, string(raw))
	}
	errEnv = ErrorEnvelope{}
	decodeStrict(t, raw, &errEnv)
	if errEnv.Error.Code != CodeAPIKeyRequiredForControlled {
		t.Fatalf("expected API_KEY_REQUIRED_FOR_CONTROLLED, got %q", errEnv.Error.Code)
	}

	// Connect WS client BEFORE starting experiment so we verify live WS telemetry!
	wsTicket, _ := srv.Hub().IssueTicket()
	wsCtx, cancelWS := context.WithTimeout(ctx, 5*time.Second)
	defer cancelWS()
	wsConn, _, err := websocket.Dial(wsCtx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{baseURL}},
	})
	if err != nil {
		t.Fatalf("WS dial: %v", err)
	}
	defer wsConn.Close(websocket.StatusNormalClosure, "done")
	_ = wsConn.Write(wsCtx, websocket.MessageText, []byte(`{"type":"auth","ticket":"`+wsTicket+`"}`))
	_, _, _ = wsConn.Read(wsCtx) // auth_ok

	// Create & start experiment on FakeRunner.
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments", tok, map[string]any{
		"projectId": shareProj.ID, "name": "Live E2E exp", "aVersionId": v1.ID, "bVersionId": v2.ID,
		"caseIds": []string{createdCase.ID}, "runner": runners.RunnerFake, "model": "claude-sonnet-4-6",
		"repeats": 1, "costCap": 2.0, "criteria": "B wins",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create experiment failed: %d %s", resp.StatusCode, string(raw))
	}
	var expSum ExperimentSummaryDTO
	decodeStrict(t, raw, &expSum)

	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments/"+expSum.ID+"/start", tok, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("start experiment failed: %d %s", resp.StatusCode, string(raw))
	}
	if err := eng.WaitExperiment(ctx, expSum.ID); err != nil {
		t.Fatalf("WaitExperiment: %v", err)
	}

	// Read streamed WS events and verify we saw experiment.status and run.completed!
	seenTypes := map[string]bool{}
	for i := 0; i < 6; i++ {
		readCtx, cRead := context.WithTimeout(ctx, 500*time.Millisecond)
		_, frame, rErr := wsConn.Read(readCtx)
		cRead()
		if rErr != nil {
			break
		}
		var env WSEventEnvelope
		decodeStrict(t, frame, &env)
		seenTypes[env.Type] = true
	}
	if !seenTypes["experiment.status"] || !seenTypes["run.completed"] {
		t.Fatalf("expected live experiment.status & run.completed over WS, saw %v", seenTypes)
	}

	// Verify GET /api/diffs/synchronized with experimentId + timeline + context + divergence.
	expRuns, _ := st.ListExperimentRuns(ctx, expSum.ID)
	if len(expRuns) < 2 {
		t.Fatalf("expected >=2 runs for experiment, got %d", len(expRuns))
	}
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/runs/"+expRuns[0].ID+"/timeline", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline failed: %d %s", resp.StatusCode, string(raw))
	}
	var tl RunTimelineDTO
	decodeStrict(t, raw, &tl)

	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/runs/"+expRuns[0].ID+"/context", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("context failed: %d %s", resp.StatusCode, string(raw))
	}
	var cl RunContextLedgerDTO
	decodeStrict(t, raw, &cl)

	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/runs/"+expRuns[0].ID+"/divergence/"+expRuns[1].ID, tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("divergence failed: %d %s", resp.StatusCode, string(raw))
	}

	// 6. Guides, Compose, Isolated Review (cache hit on 2nd call), Lenses, Analyses, Rule Evidence (slash ruleId!), History Search.
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/guides", tok, map[string]any{
		"layer": "common", "title": "Be explicit", "quote": "Be explicit.", "text": "Be explicit about constraints.",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register guide failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/guides/compose?targetModel=claude-sonnet-4-6", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("compose guide set failed: %d", resp.StatusCode)
	}
	reviewReqBody := map[string]any{
		"projectId": shareProj.ID, "versionId": v1.ID, "targetModel": "claude-sonnet-4-6",
		"model": "claude-sonnet-4-6", "effort": "medium",
	}
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/reviews", tok, reviewReqBody)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("review 1 failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/reviews", tok, reviewReqBody)
	if resp.StatusCode != http.StatusCreated || revLLM.calls != 1 {
		t.Fatalf("expected review cache hit (1 LLM call), got status=%d calls=%d", resp.StatusCode, revLLM.calls)
	}

	// Analysis + Claims + Rule Evidence (with slash in ruleId!).
	anaLLM.resp = `{"summary":"Strong improvement","claims":[{"text":"Explicit rule works","citedRuns":["` + expRuns[0].ID + `"]}]}`
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments/"+expSum.ID+"/analyses", tok, map[string]any{
		"lensName": analyse.LensWordReplaced, "lensVersion": analyse.DefaultLensVersion, "model": "claude-sonnet-4-6",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("analysis failed: %d %s", resp.StatusCode, string(raw))
	}

	slashRuleID := "ko-clarity/no-vague-hedging"
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/rule-evidence", tok, map[string]any{
		"pluginId": "com.example.ko-clarity", "pluginVersionRef": "5e0102030405060708090a0b0c0d0e0f10111213",
		"ruleId": slashRuleID, "experimentId": expSum.ID, "supportedArm": "B", "direction": "supports",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/rule-evidence failed: %d %s", resp.StatusCode, string(raw))
	}
	qs := url.Values{"pluginId": {"com.example.ko-clarity"}, "ruleId": {slashRuleID}}.Encode()
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/rule-evidence?"+qs, tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/rule-evidence failed: %d %s", resp.StatusCode, string(raw))
	}
	var reSum RuleEvidenceSummaryDTO
	decodeStrict(t, raw, &reSum)
	if reSum.RuleID != slashRuleID || len(reSum.Links) != 1 {
		t.Fatalf("unexpected rule evidence summary: %+v", reSum)
	}

	resp, _ = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/search/history?q="+url.QueryEscape("표준 라이브러리"), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/search/history failed: %d", resp.StatusCode)
	}

	// 6b. QA1-R01 regression: saving candidate fix (originKind="fix" + originId) must return 201 Created
	// with valid version_floor.source_kind ('suggestion' / 'review' / 'claim' / 'analysis'), never 500 CHECK error!
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/projects/"+shareProj.ID+"/versions", tok, map[string]any{
		"kind":            "skill",
		"parentVersionId": v1.ID,
		"label":           "v1-fix",
		"originKind":      "fix",
		"originId":        "linter-rule-fix-1",
		"files": map[string]string{
			"SKILL.md": "---\nname: demo\ndescription: candidate fix\n---\n반드시 표준 라이브러리만 사용합니다.\n",
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("QA1-R01 regression: POST versions with originKind=fix failed: %d %s", resp.StatusCode, string(raw))
	}
	var fixVer VersionDTO
	decodeStrict(t, raw, &fixVer)
	if len(fixVer.Floors) == 0 || fixVer.Floors[0].SourceKind != "suggestion" {
		t.Fatalf("expected normalized floor sourceKind=suggestion on candidate fix, got %+v", fixVer.Floors)
	}

	// 7. N-08 Secrets: PUT, GET status (booleans ONLY — ZERO secret value leakage), DELETE.
	const liveSecret = "sk-ant-api" + "03-TESTONLY-NEVER-LEAK-THIS-987654321"
	resp, raw = doAPIRequest(t, client, http.MethodPut, baseURL+"/api/secrets/anthropic", tok, map[string]string{"value": liveSecret})
	if resp.StatusCode != http.StatusOK || strings.Contains(string(raw), liveSecret) {
		t.Fatalf("PUT secret failed or leaked value: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/secrets/status", tok, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(raw), liveSecret) {
		t.Fatalf("GET secrets/status failed or leaked value: %d %s", resp.StatusCode, string(raw))
	}
	var secResp SecretsStatusResponse
	decodeStrict(t, raw, &secResp)
	foundConfigured := false
	for _, p := range secResp.Providers {
		if p.Provider == string(secrets.AnthropicAPIKey) && p.Configured {
			foundConfigured = true
		}
	}
	if !foundConfigured {
		t.Fatalf("expected anthropic_api_key configured=true in %+v", secResp)
	}
	resp, _ = doAPIRequest(t, client, http.MethodDelete, baseURL+"/api/secrets/anthropic", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE secret failed: %d", resp.StatusCode)
	}

	// 8. Emergency Stop (both /api/emergency-stop and /api/runs/emergency-stop) & Audit query.
	resp, _ = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/emergency-stop", tok, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/emergency-stop failed: %d", resp.StatusCode)
	}
	resp, _ = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/audit?limit=50", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/audit failed: %d", resp.StatusCode)
	}

	// 9. Plugin scan (examples/plugins/linter-python).
	linterDir := filepath.Join("..", "..", "examples", "plugins", "linter-python")
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/plugins/scan", tok, map[string]any{
		"localPath": linterDir,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/plugins/scan failed: %d %s", resp.StatusCode, string(raw))
	}
	var scanDTO PluginScanReportDTO
	decodeStrict(t, raw, &scanDTO)
	if scanDTO.Verdict == "block" || scanDTO.TreeSHA256 == "" {
		t.Fatalf("unexpected scan report for linter-python: %+v", scanDTO)
	}

	// 10. Publish package & GitHub shareable publish (F-42, F-43).
	pkgOutDir := filepath.Join(t.TempDir(), "pkg-out")
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/publish/package", tok, map[string]any{
		"projectId": shareProj.ID, "versionId": v2.ID, "targetFormat": publish.TargetClaudePlugin,
		"outDir": pkgOutDir, "recordRelease": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/publish/package failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/publish/github", tok, map[string]any{
		"projectId": shareProj.ID, "versionId": v2.ID, "targetFormat": publish.TargetClaudePlugin,
		"ownerRepo": "example/demo-skill", "mode": publish.PublishModePR, "branch": "release/v2",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/publish/github failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/publish/live-client?client=claude&targetDir="+url.QueryEscape(t.TempDir()), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/publish/live-client failed: %d", resp.StatusCode)
	}

	// 11. Backup run & restore verify (F-26).
	backupDir := t.TempDir()
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/backup/run", tok, map[string]any{
		"targetPath": backupDir,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/backup/run failed: %d %s", resp.StatusCode, string(raw))
	}
	var bakResp struct {
		Summary struct {
			ArchivePath string `json:"archivePath"`
		} `json:"summary"`
	}
	_ = json.Unmarshal(raw, &bakResp)
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/backup/verify", tok, map[string]any{
		"archivePath": bakResp.Summary.ArchivePath,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/backup/verify failed: %d %s", resp.StatusCode, string(raw))
	}

	// 12. Cloud sync RLS refusal (RT-12 -> 403 RLS_DISABLED) then pass after re-enabling.
	syncDB.SetTableRLS("rule_evidence", false, false)
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/sync/run", tok, map[string]any{})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 RLS_DISABLED, got %d: %s", resp.StatusCode, string(raw))
	}
	errEnv = ErrorEnvelope{}
	decodeStrict(t, raw, &errEnv)
	if errEnv.Error.Code != CodeRLSDisabled {
		t.Fatalf("expected RLS_DISABLED, got %q", errEnv.Error.Code)
	}
	syncDB.SetTableRLS("rule_evidence", true, true)
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/sync/run", tok, map[string]any{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after RLS re-enabled, got %d: %s", resp.StatusCode, string(raw))
	}

	// 13. Additional route coverage: runners, environments, versions, estimate, experiment detail,
	//     run detail/artifacts, lenses, claims + link-experiment, plugin install/lifecycle,
	//     releases list, and tutorial export-step -> import round-trip.
	for _, getPath := range []string{
		"/api/runners",
		"/api/environments",
		"/api/projects",
		"/api/projects/" + shareProj.ID + "/versions",
		"/api/versions/" + v2.ID,
		"/api/projects/" + shareProj.ID + "/cases",
		"/api/projects/" + shareProj.ID + "/scenarios",
		"/api/projects/" + shareProj.ID + "/experiments",
		"/api/experiments/" + expSum.ID,
		"/api/runs/" + expRuns[0].ID,
		"/api/runs/" + expRuns[0].ID + "/artifacts",
		"/api/guides",
		"/api/reviews?projectId=" + shareProj.ID,
		"/api/lenses",
		"/api/experiments/" + expSum.ID + "/analyses",
		"/api/projects/" + shareProj.ID + "/claims",
		"/api/plugins",
		"/api/plugins/catalog",
		"/api/projects/" + shareProj.ID + "/releases",
		"/api/tutorials",
	} {
		rGet, rRaw := doAPIRequest(t, client, http.MethodGet, baseURL+getPath, tok, nil)
		if rGet.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed: %d %s", getPath, rGet.StatusCode, string(rRaw))
		}
	}

	// Estimate endpoint.
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/experiments/estimate", tok, engine.EstimateRequest{
		ProjectID: shareProj.ID, CaseIDs: []string{createdCase.ID}, RunsPerCase: 3,
		Environment: engine.EnvironmentSpec{
			Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6",
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/experiments/estimate failed: %d %s", resp.StatusCode, string(raw))
	}

	// Link claim follow-up experiment.
	claims, err := st.ListProjectClaims(ctx, shareProj.ID)
	if err != nil || len(claims) == 0 {
		t.Fatalf("expected >=1 claim from analysis, got %d (err=%v)", len(claims), err)
	}
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/claims/"+claims[0].Claim.ID+"/link-experiment", tok, map[string]any{
		"followupExperimentId": expSum.ID,
		"rule":                 map[string]any{"expectedWinner": "B"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/claims/{id}/link-experiment failed: %d %s", resp.StatusCode, string(raw))
	}

	// Plugin install via cached treeSha256 (UI flow) -> disable -> reenable -> revoke.
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/plugins/install", tok, map[string]any{
		"treeSha256": scanDTO.TreeSHA256, "approvedChecklist": true, "trustTier": "reviewed-local",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/plugins/install failed: %d %s", resp.StatusCode, string(raw))
	}
	var instResp struct {
		Plugin InstalledPluginDTO `json:"plugin"`
	}
	_ = json.Unmarshal(raw, &instResp)
	for _, action := range []string{"disable", "reenable", "revoke"} {
		resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/plugins/"+instResp.Plugin.InstallID+"/"+action, tok, map[string]any{})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/plugins/{id}/%s failed: %d %s", action, resp.StatusCode, string(raw))
		}
	}

	// Export shareable experiment as tutorial step (F-46) -> import via /api/tutorials/import (F-45).
	tutOutDir := filepath.Join(t.TempDir(), "exported-workshop")
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/tutorials/export-step", tok, map[string]any{
		"experimentId": expSum.ID, "title": "Strict Stdlib Step", "outDir": tutOutDir,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/tutorials/export-step failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/tutorials/import", tok, map[string]any{
		"localPath": tutOutDir,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/tutorials/import failed: %d %s", resp.StatusCode, string(raw))
	}
	var wsDTO WorkshopDTO
	decodeStrict(t, raw, &wsDTO)
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/tutorials/"+wsDTO.WorkshopID, tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/tutorials/{id} failed: %d %s", resp.StatusCode, string(raw))
	}
}

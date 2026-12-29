package store

import (
	"context"
	"strings"
	"testing"
)

func TestPhase2CChallengeAttemptsDAOAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// Seed a real prompt_version and experiment so we test both NULL and non-NULL FKs.
	proj, err := st.CreateProject(ctx, "arena-proj", ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	blobHash, _, err := st.Blobs().Put([]byte("arena prompt"))
	if err != nil {
		t.Fatal(err)
	}
	verID := HashBytes([]byte("arena-ver-1"))
	if err := st.PutPromptVersion(ctx, PromptVersion{ID: verID, Kind: "file", ManifestBlob: blobHash}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddProjectPrompt(ctx, proj.ID, verID); err != nil {
		t.Fatal(err)
	}
	chID := HashBytes([]byte(verID + verID))
	if err := st.PutChange(ctx, Change{ID: chID, AVersion: verID, BVersion: verID}); err != nil {
		t.Fatal(err)
	}
	envID := HashBytes([]byte("arena-env-1"))
	if err := st.PutEnvironment(ctx, Environment{
		ID: envID, Runner: "claude-api", RunnerVersion: "1.0",
		Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-6", OS: "darwin",
	}); err != nil {
		t.Fatal(err)
	}
	caseID := HashBytes([]byte("arena-case-1"))
	if err := st.PutCase(ctx, Case{ID: caseID, Suite: "arena", MessageBlob: blobHash, InputsManifest: blobHash, GradersBlob: blobHash}, proj.ID); err != nil {
		t.Fatal(err)
	}
	exp, err := st.CreateExperiment(ctx, Experiment{
		ProjectID:     proj.ID,
		ChangeID:      chID,
		EnvironmentID: envID,
		CriteriaBlob:  blobHash,
		RunsPerCase:   1,
		CostCap:       1.0,
	}, []string{caseID})
	if err != nil {
		t.Fatal(err)
	}

	// Empty DB returns empty non-nil best scores map.
	emptyBest, err := st.GetBestChallengeScores(ctx)
	if err != nil {
		t.Fatalf("GetBestChallengeScores (empty): %v", err)
	}
	if emptyBest == nil || len(emptyBest) != 0 {
		t.Fatalf("expected empty non-nil map, got %#v", emptyBest)
	}

	// 1. Attempt with NULL version_id & experiment_id and default environment_id/details_json.
	a1, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID:      "ch-bronze-01",
		Tier:             "bronze",
		RunnerKind:       "deterministic_local",
		Passed:           false,
		Score:            0.65,
		AccuracyScore:    0.70,
		ConsistencyScore: 0.60,
		EconomyScore:     0.65,
		TokenCount:       320,
		CILow:            0.55,
		CIHigh:           0.75,
		ReceiptHash:      HashBytes([]byte("rcpt-1")),
		CreatedAt:        "2026-12-29T01:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendChallengeAttempt 1: %v", err)
	}
	if a1.ID == "" || a1.EnvironmentID != "local:deterministic" || a1.DetailsJSON != "{}" || a1.VersionID != "" || a1.ExperimentID != "" {
		t.Fatalf("unexpected defaults on a1: %+v", a1)
	}

	// 2. Passing attempt for same challenge linked to real version_id & experiment_id.
	a2, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID:      "ch-bronze-01",
		Tier:             "bronze",
		VersionID:        verID,
		ExperimentID:     exp.ID,
		RunnerKind:       "real_provider",
		EnvironmentID:    envID,
		Passed:           true,
		Score:            0.91,
		AccuracyScore:    0.95,
		ConsistencyScore: 0.90,
		EconomyScore:     0.85,
		TokenCount:       210,
		CILow:            0.84,
		CIHigh:           0.97,
		ReceiptHash:      HashBytes([]byte("rcpt-2")),
		DetailsJSON:      `{"cases":5,"passed":5}`,
		CreatedAt:        "2026-12-29T02:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendChallengeAttempt 2: %v", err)
	}

	// 3. fake_runner attempt with score 1.0 MUST be excluded from GetBestChallengeScores!
	aFake, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID: "ch-bronze-01",
		Tier:        "bronze",
		RunnerKind:  "fake_runner",
		Passed:      true,
		Score:       1.0,
		ReceiptHash: HashBytes([]byte("rcpt-fake")),
		CreatedAt:   "2026-12-29T03:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendChallengeAttempt fake_runner: %v", err)
	}

	// 4. Another challenge with loopback attempt (non-fake_runner, counted in best scores).
	aSilver, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID:      "ch-silver-01",
		Tier:             "silver",
		VersionID:        verID,
		RunnerKind:       "loopback",
		EnvironmentID:    "loopback:test",
		Passed:           true,
		Score:            0.88,
		AccuracyScore:    0.90,
		ConsistencyScore: 0.88,
		EconomyScore:     0.82,
		TokenCount:       400,
		CILow:            0.80,
		CIHigh:           0.95,
		ReceiptHash:      HashBytes([]byte("rcpt-silver")),
		DetailsJSON:      `{"mode":"loopback"}`,
		CreatedAt:        "2026-12-29T04:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendChallengeAttempt silver: %v", err)
	}

	// 5. Challenge with ONLY fake_runner attempts must not appear in GetBestChallengeScores.
	if _, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID: "ch-gold-fake-only",
		Tier:        "gold",
		RunnerKind:  "fake_runner",
		Passed:      true,
		Score:       0.99,
		ReceiptHash: HashBytes([]byte("rcpt-gold-fake")),
		CreatedAt:   "2026-12-29T05:00:00Z",
	}); err != nil {
		t.Fatalf("AppendChallengeAttempt gold fake: %v", err)
	}

	// ListChallengeAttempts filtered by challengeID (newest first).
	bronzeList, err := st.ListChallengeAttempts(ctx, "ch-bronze-01", 10)
	if err != nil {
		t.Fatalf("ListChallengeAttempts(ch-bronze-01): %v", err)
	}
	if len(bronzeList) != 3 || bronzeList[0] != aFake || bronzeList[1] != a2 || bronzeList[2] != a1 {
		t.Fatalf("expected [aFake, a2, a1], got %+v", bronzeList)
	}

	// ListChallengeAttempts respects limit.
	bronzeLimited, err := st.ListChallengeAttempts(ctx, "ch-bronze-01", 1)
	if err != nil || len(bronzeLimited) != 1 || bronzeLimited[0] != aFake {
		t.Fatalf("expected limited [aFake], got %+v err=%v", bronzeLimited, err)
	}

	// ListChallengeAttempts unfiltered (limit <= 0 defaults to 100).
	allList, err := st.ListChallengeAttempts(ctx, "", 0)
	if err != nil || len(allList) != 5 {
		t.Fatalf("expected 5 total attempts, got %d err=%v", len(allList), err)
	}

	// GetBestChallengeScores derives personal best per challenge excluding fake_runner.
	best, err := st.GetBestChallengeScores(ctx)
	if err != nil {
		t.Fatalf("GetBestChallengeScores: %v", err)
	}
	if len(best) != 2 {
		t.Fatalf("expected 2 non-fake challenges in best map, got %d: %+v", len(best), best)
	}
	if best["ch-bronze-01"] != a2 {
		t.Fatalf("expected a2 as best for ch-bronze-01 (excluding fake_runner), got %+v", best["ch-bronze-01"])
	}
	if best["ch-silver-01"] != aSilver {
		t.Fatalf("expected aSilver as best for ch-silver-01, got %+v", best["ch-silver-01"])
	}
	if _, ok := best["ch-gold-fake-only"]; ok {
		t.Fatalf("fake_runner-only challenge must not appear in GetBestChallengeScores")
	}

	// CHECK constraint rejects invalid tier.
	if _, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID: "ch-bad-tier",
		Tier:        "diamond",
		RunnerKind:  "deterministic_local",
		Passed:      true,
		Score:       0.9,
		ReceiptHash: HashBytes([]byte("bad-tier")),
	}); err == nil {
		t.Fatalf("expected CHECK constraint failure for invalid tier 'diamond'")
	}

	// CHECK constraint rejects invalid runner_kind.
	if _, err := st.AppendChallengeAttempt(ctx, ChallengeAttemptRecord{
		ChallengeID: "ch-bad-runner",
		Tier:        "gold",
		RunnerKind:  "magic_runner",
		Passed:      true,
		Score:       0.9,
		ReceiptHash: HashBytes([]byte("bad-runner")),
	}); err == nil {
		t.Fatalf("expected CHECK constraint failure for invalid runner_kind 'magic_runner'")
	}

	// Active SQL UPDATE MUST be rejected by BEFORE UPDATE trigger (N-04, D-18).
	_, err = st.DB().ExecContext(ctx, `UPDATE challenge_attempts SET score = 1.0 WHERE id = ?`, a1.ID)
	if err == nil {
		t.Fatalf("expected BEFORE UPDATE trigger to abort UPDATE on challenge_attempts")
	}
	if !strings.Contains(err.Error(), "append-only") || !strings.Contains(err.Error(), "UPDATE") {
		t.Fatalf("unexpected UPDATE error on challenge_attempts: %v", err)
	}
}

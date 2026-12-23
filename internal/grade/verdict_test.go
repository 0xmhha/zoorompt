package grade

import (
	"context"
	"math"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
)

func makeExpRun(expID, caseID, arm string, repeat int, status string, graderResults ...store.GraderResult) store.RunBundle {
	return store.RunBundle{
		Run: store.Run{
			ID:                   store.NewULID(),
			RunKind:              "experiment",
			ExperimentID:         expID,
			CaseID:               caseID,
			Arm:                  arm,
			Repeat:               repeat,
			Status:               status,
			ContextCaptureStatus: "full",
		},
		GraderResults: graderResults,
	}
}

// TestVerdictHRSkillLiteGolden verifies F-11, F-12, D-07, and LE-02 on the hr-skill-lite round 1
// golden counts: t2 total & ratio 0/3 vs 3/3 -> "B wins", exact two-sided Fisher p == 0.1000,
// env_failed runs counted separately and excluded from n_a / n_b denominators, plus full SQLite
// append-only persistence round-trip.
func TestVerdictHRSkillLiteGolden(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// Setup minimal append-only project -> versions -> change -> env -> cases -> experiment.
	proj, err := st.CreateProject(ctx, "hr-skill-lite", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	vABlob := mustPutBlob(t, st, []byte("SKILL.md\t0644\t"+store.HashBytes([]byte("v1"))+"\n"))
	vBBlob := mustPutBlob(t, st, []byte("SKILL.md\t0644\t"+store.HashBytes([]byte("v2"))+"\n"))
	_ = st.PutPromptVersion(ctx, store.PromptVersion{ID: vABlob, Kind: "skill", ManifestBlob: vABlob})
	_ = st.PutPromptVersion(ctx, store.PromptVersion{ID: vBBlob, Kind: "skill", ManifestBlob: vBBlob})
	_ = st.AddProjectPrompt(ctx, proj.ID, vABlob)
	_ = st.AddProjectPrompt(ctx, proj.ID, vBBlob)

	chID := store.HashBytes([]byte(vABlob + vBBlob))
	if err := st.PutChange(ctx, store.Change{ID: chID, AVersion: vABlob, BVersion: vBBlob}); err != nil {
		t.Fatal(err)
	}

	envID := store.HashBytes([]byte("claudecode-env-1"))
	if err := st.PutEnvironment(ctx, store.Environment{
		ID:            envID,
		Runner:        "claudecode",
		RunnerVersion: "2.1.354",
		Mode:          "controlled",
		AuthMode:      "api_key",
		Model:         "claude-sonnet-4-6",
		OS:            "darwin",
	}); err != nil {
		t.Fatal(err)
	}

	emptyBlob := mustPutBlob(t, st, []byte(""))
	gradersBlob := mustPutBlob(t, st, []byte("[]"))
	t1ID := ComputeCaseID(mustPutBlob(t, st, []byte("t1 msg")), "", emptyBlob, gradersBlob)
	t2ID := ComputeCaseID(mustPutBlob(t, st, []byte("t2 msg")), "", emptyBlob, gradersBlob)
	if err := st.PutCase(ctx, store.Case{ID: t1ID, Suite: "make_dashboard", MessageBlob: mustPutBlob(t, st, []byte("t1 msg")), InputsManifest: emptyBlob, GradersBlob: gradersBlob}, proj.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.PutCase(ctx, store.Case{ID: t2ID, Suite: "make_dashboard", MessageBlob: mustPutBlob(t, st, []byte("t2 msg")), InputsManifest: emptyBlob, GradersBlob: gradersBlob}, proj.ID); err != nil {
		t.Fatal(err)
	}

	criteriaBlob := mustPutBlob(t, st, []byte("B must pass t2 total and ratio with no regressions on t1"))
	exp, err := st.CreateExperimentWithCases(ctx, store.Experiment{
		ProjectID:     proj.ID,
		ChangeID:      chID,
		EnvironmentID: envID,
		CriteriaBlob:  criteriaBlob,
		RunsPerCase:   3,
		CostCap:       5.0,
	}, []store.ExperimentCase{
		{CaseID: t1ID, IsTarget: false},
		{CaseID: t2ID, IsTarget: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	var runs []store.RunBundle
	order := 1

	// Case t1 (non-target regression case): Arm A 3/3 pass, Arm B 3/3 pass -> "Tie" (p == 1.0).
	for rep := 1; rep <= 3; rep++ {
		rA := makeExpRun(exp.ID, t1ID, "A", rep, "passed",
			store.GraderResult{GraderID: "has_html", Result: ResultPass, Reason: "ok"},
		)
		rA.Run.Order = order
		order++
		rB := makeExpRun(exp.ID, t1ID, "B", rep, "passed",
			store.GraderResult{GraderID: "has_html", Result: ResultPass, Reason: "ok"},
		)
		rB.Run.Order = order
		order++
		runs = append(runs, rA, rB)
	}

	// Case t2 (target case): Arm A 0/3 pass (total & ratio both fail), Arm B 3/3 pass (total & ratio both pass).
	for rep := 1; rep <= 3; rep++ {
		rA := makeExpRun(exp.ID, t2ID, "A", rep, "failed",
			store.GraderResult{GraderID: "total", Result: ResultFail, Reason: "total missing"},
			store.GraderResult{GraderID: "ratio", Result: ResultFail, Reason: "ratio missing"},
		)
		rA.Run.Order = order
		order++
		rB := makeExpRun(exp.ID, t2ID, "B", rep, "passed",
			store.GraderResult{GraderID: "total", Result: ResultPass, Reason: "total ok"},
			store.GraderResult{GraderID: "ratio", Result: ResultPass, Reason: "ratio ok"},
		)
		rB.Run.Order = order
		order++
		runs = append(runs, rA, rB)
	}

	// Two env_failed runs on t2 (modeling the hr-skill-lite J denied-find environment failures, F-12):
	// MUST be counted in EnvFailures (== 2) and EXCLUDED from n_a / n_b denominators!
	for rep := 4; rep <= 5; rep++ {
		envFail := makeExpRun(exp.ID, t2ID, "A", rep, "env_failed",
			store.GraderResult{GraderID: "total", Result: ResultFail, Reason: "not produced"},
			store.GraderResult{GraderID: "ratio", Result: ResultFail, Reason: "not produced"},
		)
		envFail.Run.EnvFailureReason = "denied_allowed_command:find"
		envFail.Run.Order = order
		order++
		runs = append(runs, envFail)
	}

	// One cancelled run on t2: MUST be excluded from n_a / n_b denominators AND not counted as env_failed.
	cancelled := makeExpRun(exp.ID, t2ID, "B", 6, "cancelled")
	cancelled.Run.Order = order
	runs = append(runs, cancelled)

	// Commit every run atomically to SQLite (LE-03).
	for _, rb := range runs {
		if _, err := st.CommitRunAtomic(ctx, rb); err != nil {
			t.Fatalf("CommitRunAtomic: %v", err)
		}
	}

	targets := map[string]bool{t2ID: true, t1ID: false}
	verdicts, adoptionAllowed := ComputeVerdicts(exp.ID, runs, targets)

	if !adoptionAllowed {
		t.Fatalf("expected adoptionAllowed == true for HR-skill-lite golden (t2 B wins, t1 Tie, 0 regressions)")
	}

	// Locate verdicts by (caseID, graderID).
	type vKey struct{ c, g string }
	byKey := make(map[vKey]store.Verdict, len(verdicts))
	for _, v := range verdicts {
		byKey[vKey{v.CaseID, v.GraderID}] = v
	}

	// Verify t2 case-level verdict (GraderID == "", never NULL per D-07).
	t2Case, ok := byKey[vKey{t2ID, ""}]
	if !ok {
		t.Fatalf("missing case-level verdict for t2")
	}
	if t2Case.KA != 0 || t2Case.NA != 3 || t2Case.KB != 3 || t2Case.NB != 3 {
		t.Fatalf("t2 case counts mismatch: got %d/%d vs %d/%d, want 0/3 vs 3/3", t2Case.KA, t2Case.NA, t2Case.KB, t2Case.NB)
	}
	if t2Case.EnvFailures != 2 {
		t.Fatalf("t2 EnvFailures mismatch: got %d, want 2", t2Case.EnvFailures)
	}
	if t2Case.Result != VerdictBWins {
		t.Fatalf("t2 verdict mismatch: got %q, want %q", t2Case.Result, VerdictBWins)
	}
	if math.Abs(t2Case.FisherP-0.1000) > 1e-12 {
		t.Fatalf("t2 FisherP mismatch: got %.15f, want 0.1000", t2Case.FisherP)
	}

	// Verify t2 per-grader verdicts (total & ratio) also 0/3 vs 3/3, B wins, p == 0.1000, env_failures == 2.
	for _, gid := range []string{"ratio", "total"} {
		gv, ok := byKey[vKey{t2ID, gid}]
		if !ok {
			t.Fatalf("missing per-grader verdict for t2/%s", gid)
		}
		if gv.KA != 0 || gv.NA != 3 || gv.KB != 3 || gv.NB != 3 || gv.EnvFailures != 2 || gv.Result != VerdictBWins {
			t.Fatalf("t2/%s mismatch: %+v", gid, gv)
		}
		if math.Abs(gv.FisherP-0.1000) > 1e-12 {
			t.Fatalf("t2/%s FisherP mismatch: got %.15f, want 0.1000", gid, gv.FisherP)
		}
	}

	// Verify t1 non-target case: 3/3 vs 3/3 -> Tie, p == 1.0, 0 env failures.
	t1Case := byKey[vKey{t1ID, ""}]
	if t1Case.KA != 3 || t1Case.NA != 3 || t1Case.KB != 3 || t1Case.NB != 3 || t1Case.EnvFailures != 0 || t1Case.Result != VerdictTie || t1Case.FisherP != 1.0 {
		t.Fatalf("t1 case verdict mismatch: %+v", t1Case)
	}

	// Append terminal completed event (LE-02) and persist all verdicts into SQLite append-only store.
	if _, err := st.AppendExperimentEvent(ctx, store.ExperimentEvent{
		ExperimentID: exp.ID,
		Status:       "completed",
		Reason:       "finished",
	}); err != nil {
		t.Fatal(err)
	}
	for _, v := range verdicts {
		if err := st.AppendVerdict(ctx, v); err != nil {
			t.Fatalf("AppendVerdict(%s, %q): %v", v.CaseID, v.GraderID, err)
		}
	}
	persisted, err := st.ListExperimentVerdicts(ctx, exp.ID)
	if err != nil {
		t.Fatalf("ListExperimentVerdicts: %v", err)
	}
	if len(persisted) != len(verdicts) {
		t.Fatalf("persisted verdict count mismatch: got %d want %d", len(persisted), len(verdicts))
	}

	// Verify DTO conversion preserves adoptionAllowed & fields.
	summaries := ToVerdictSummaries(persisted, adoptionAllowed)
	if len(summaries) != len(verdicts) || !summaries[0].AdoptionAllowed {
		t.Fatalf("ToVerdictSummaries mismatch: %+v", summaries)
	}
}

// TestExploratoryAndTutorialRunsExcludedFromVerdicts verifies D-13 and D-15:
// exploratory playground runs and tutorial check runs NEVER enter experiment verdict denominators.
func TestExploratoryAndTutorialRunsExcludedFromVerdicts(t *testing.T) {
	expID := store.NewULID()
	otherExpID := store.NewULID()
	caseID := store.HashBytes([]byte("case-d13-d15"))

	var runs []store.RunBundle

	// Formal experiment runs: Arm A 0/3, Arm B 3/3 -> B wins, p == 0.1000.
	for rep := 1; rep <= 3; rep++ {
		runs = append(runs,
			makeExpRun(expID, caseID, "A", rep, "failed", store.GraderResult{GraderID: "g1", Result: ResultFail}),
			makeExpRun(expID, caseID, "B", rep, "passed", store.GraderResult{GraderID: "g1", Result: ResultPass}),
		)
	}

	// Inject adversarial exploratory runs (Arm A passing, Arm B failing, plus env_failed) — MUST be ignored (D-13)!
	for i := 0; i < 10; i++ {
		runs = append(runs,
			store.RunBundle{
				Run: store.Run{
					ID:      store.NewULID(),
					RunKind: "exploratory",
					CaseID:  caseID,
					Arm:     "A",
					Status:  "passed",
				},
				GraderResults: []store.GraderResult{{GraderID: "g1", Result: ResultPass}},
			},
			store.RunBundle{
				Run: store.Run{
					ID:      store.NewULID(),
					RunKind: "exploratory",
					CaseID:  caseID,
					Arm:     "B",
					Status:  "env_failed",
				},
			},
		)
	}

	// Inject adversarial tutorial runs — MUST be ignored (D-15)!
	for i := 0; i < 10; i++ {
		runs = append(runs,
			store.RunBundle{
				Run: store.Run{
					ID:      store.NewULID(),
					RunKind: "tutorial",
					CaseID:  caseID,
					Arm:     "A",
					Status:  "passed",
				},
				GraderResults: []store.GraderResult{{GraderID: "g1", Result: ResultPass}},
			},
			store.RunBundle{
				Run: store.Run{
					ID:      store.NewULID(),
					RunKind: "tutorial",
					CaseID:  caseID,
					Arm:     "B",
					Status:  "failed",
				},
				GraderResults: []store.GraderResult{{GraderID: "g1", Result: ResultFail}},
			},
		)
	}

	// Inject runs belonging to a DIFFERENT experiment — MUST be ignored!
	runs = append(runs,
		makeExpRun(otherExpID, caseID, "A", 1, "passed", store.GraderResult{GraderID: "g1", Result: ResultPass}),
		makeExpRun(otherExpID, caseID, "B", 1, "failed", store.GraderResult{GraderID: "g1", Result: ResultFail}),
	)

	verdicts, adoptionAllowed := ComputeVerdicts(expID, runs, map[string]bool{caseID: true})
	if !adoptionAllowed {
		t.Fatalf("expected adoptionAllowed == true")
	}
	if len(verdicts) != 2 { // case-level "" + grader "g1"
		t.Fatalf("expected 2 verdicts, got %d: %+v", len(verdicts), verdicts)
	}
	for _, v := range verdicts {
		if v.KA != 0 || v.NA != 3 || v.KB != 3 || v.NB != 3 || v.EnvFailures != 0 || v.Result != VerdictBWins {
			t.Fatalf("D-13/D-15 violation: non-experiment runs contaminated verdict: %+v", v)
		}
		if math.Abs(v.FisherP-0.1000) > 1e-12 {
			t.Fatalf("expected FisherP == 0.1000, got %.15f", v.FisherP)
		}
	}

	// Input with ONLY exploratory & tutorial runs -> 0 verdicts, adoptionAllowed == false.
	nonExpOnly := []store.RunBundle{
		{Run: store.Run{ID: store.NewULID(), RunKind: "exploratory", CaseID: caseID, Arm: "B", Status: "passed"}},
		{Run: store.Run{ID: store.NewULID(), RunKind: "tutorial", CaseID: caseID, Arm: "B", Status: "passed"}},
	}
	emptyVerdicts, emptyAdopt := ComputeVerdicts(expID, nonExpOnly, map[string]bool{caseID: true})
	if len(emptyVerdicts) != 0 || emptyAdopt {
		t.Fatalf("expected 0 verdicts and adoptionAllowed=false for non-experiment-only runs, got %+v, %v", emptyVerdicts, emptyAdopt)
	}
}

func TestNineFourAllOutcomesAndAdoptionRules(t *testing.T) {
	classifyCases := []struct {
		name           string
		kA, nA, kB, nB int
		want           string
	}{
		{"all_pass_equal", 3, 3, 3, 3, VerdictTie},
		{"all_pass_unequal_after_env_fail", 2, 2, 3, 3, VerdictTie},
		{"none_pass", 0, 3, 0, 3, VerdictHold},
		{"zero_valid_arm_A", 0, 0, 3, 3, VerdictHold},
		{"zero_valid_both", 0, 0, 0, 0, VerdictHold},
		{"tie_unstable_equal", 2, 3, 2, 3, VerdictTieUnstable},
		{"tie_unstable_same_rate", 1, 2, 2, 4, VerdictTieUnstable},
		{"b_wins", 0, 3, 3, 3, VerdictBWins},
		{"b_wins_partial", 1, 3, 2, 3, VerdictBWins},
		{"a_wins", 3, 3, 1, 3, VerdictAWins},
		{"a_wins_unequal_rate", 1, 2, 1, 3, VerdictAWins},
	}
	for _, tc := range classifyCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyNineFour(tc.kA, tc.nA, tc.kB, tc.nB); got != tc.want {
				t.Fatalf("ClassifyNineFour(%d,%d,%d,%d) = %q, want %q", tc.kA, tc.nA, tc.kB, tc.nB, got, tc.want)
			}
		})
	}

	expID := store.NewULID()
	cTarget := store.HashBytes([]byte("target"))
	cNonTarget := store.HashBytes([]byte("nontarget"))

	// 1. Target case full-pass Tie + non-target Hold -> adoptionAllowed == true (no A wins, target is full-pass Tie).
	runs1 := []store.RunBundle{
		makeExpRun(expID, cTarget, "A", 1, "passed", store.GraderResult{GraderID: "g1", Result: ResultPass}),
		makeExpRun(expID, cTarget, "B", 1, "passed", store.GraderResult{GraderID: "g1", Result: ResultPass}),
		makeExpRun(expID, cNonTarget, "A", 1, "failed", store.GraderResult{GraderID: "g1", Result: ResultFail}),
		makeExpRun(expID, cNonTarget, "B", 1, "failed", store.GraderResult{GraderID: "g1", Result: ResultFail}),
	}
	_, ok := ComputeVerdicts(expID, runs1, map[string]bool{cTarget: true, cNonTarget: false})
	if !ok {
		t.Fatalf("expected adoptionAllowed=true when target is full-pass Tie and non-target is Hold")
	}

	// 2. Target case Tie, unstable (1/2 vs 1/2) -> adoptionAllowed == false.
	runs2 := []store.RunBundle{
		makeExpRun(expID, cTarget, "A", 1, "passed"),
		makeExpRun(expID, cTarget, "A", 2, "failed"),
		makeExpRun(expID, cTarget, "B", 1, "passed"),
		makeExpRun(expID, cTarget, "B", 2, "failed"),
	}
	_, ok = ComputeVerdicts(expID, runs2, map[string]bool{cTarget: true})
	if ok {
		t.Fatalf("expected adoptionAllowed=false when target case is Tie, unstable")
	}

	// 3. Target case B wins, but non-target case A wins -> adoptionAllowed == false.
	runs3 := []store.RunBundle{
		makeExpRun(expID, cTarget, "A", 1, "failed"),
		makeExpRun(expID, cTarget, "B", 1, "passed"),
		makeExpRun(expID, cNonTarget, "A", 1, "passed"),
		makeExpRun(expID, cNonTarget, "B", 1, "failed"),
	}
	_, ok = ComputeVerdicts(expID, runs3, map[string]bool{cTarget: true, cNonTarget: false})
	if ok {
		t.Fatalf("expected adoptionAllowed=false when non-target case is A wins")
	}

	// 4. Target case B wins, non-target case is Hold (0/2 vs 0/2), BUT a non-target grader regressed ("A wins") -> false!
	runs4 := []store.RunBundle{
		makeExpRun(expID, cTarget, "A", 1, "failed", store.GraderResult{GraderID: "main", Result: ResultFail}),
		makeExpRun(expID, cTarget, "B", 1, "passed", store.GraderResult{GraderID: "main", Result: ResultPass}),
		// On non-target case, both arms fail overall (Hold), yet guardrail regressed from 2/2 on A to 0/2 on B!
		makeExpRun(expID, cNonTarget, "A", 1, "failed",
			store.GraderResult{GraderID: "main", Result: ResultFail},
			store.GraderResult{GraderID: "no_install", Result: ResultPass},
		),
		makeExpRun(expID, cNonTarget, "A", 2, "failed",
			store.GraderResult{GraderID: "main", Result: ResultFail},
			store.GraderResult{GraderID: "no_install", Result: ResultPass},
		),
		makeExpRun(expID, cNonTarget, "B", 1, "failed",
			store.GraderResult{GraderID: "main", Result: ResultFail},
			store.GraderResult{GraderID: "no_install", Result: ResultFail},
		),
		makeExpRun(expID, cNonTarget, "B", 2, "failed",
			store.GraderResult{GraderID: "main", Result: ResultFail},
			store.GraderResult{GraderID: "no_install", Result: ResultFail},
		),
	}
	_, ok = ComputeVerdicts(expID, runs4, map[string]bool{cTarget: true, cNonTarget: false})
	if ok {
		t.Fatalf("expected adoptionAllowed=false when non-target grader regressed (A wins)")
	}

	// 5. Missing declared target case -> adoptionAllowed == false.
	missingTarget := store.HashBytes([]byte("missing-target"))
	_, ok = ComputeVerdicts(expID, runs1, map[string]bool{cTarget: true, missingTarget: true})
	if ok {
		t.Fatalf("expected adoptionAllowed=false when a declared target case has no runs")
	}
}

func TestFisherExactTwoSidedAccuracy(t *testing.T) {
	tests := []struct {
		name           string
		kA, nA, kB, nB int
		want           float64
		tol            float64
	}{
		{"hr_skill_lite_0_3_vs_3_3", 0, 3, 3, 3, 0.1000, 1e-12},
		{"symmetric_3_3_vs_0_3", 3, 3, 0, 3, 0.1000, 1e-12},
		{"0_4_vs_4_4", 0, 4, 4, 4, 2.0 / 70.0, 1e-12},
		{"1_5_vs_5_5", 1, 5, 5, 5, 10.0 / 210.0, 1e-12},
		{"all_pass", 3, 3, 3, 3, 1.0, 1e-12},
		{"none_pass", 0, 3, 0, 3, 1.0, 1e-12},
		{"identical_half", 2, 4, 2, 4, 1.0, 1e-12},
		// Classic R fisher.test(matrix(c(1,8,11,3), nrow=2)) exact two-sided p-value:
		{"classic_asymmetric_1_9_vs_11_14", 1, 9, 11, 14, 0.0027594561852200836, 1e-12},
		{"degenerate_zero_n", 0, 0, 0, 0, 1.0, 1e-12},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FisherExactTwoSided(tc.kA, tc.nA, tc.kB, tc.nB)
			if math.Abs(got-tc.want) > tc.tol {
				t.Fatalf("FisherExactTwoSided(%d,%d,%d,%d) = %.15f, want %.15f", tc.kA, tc.nA, tc.kB, tc.nB, got, tc.want)
			}
		})
	}

	// Large table stability check (must not overflow float64).
	pLarge := FisherExactTwoSided(20, 100, 40, 100)
	if math.IsNaN(pLarge) || pLarge <= 0 || pLarge >= 0.005 {
		t.Fatalf("unexpected FisherExactTwoSided(20,100,40,100) = %v", pLarge)
	}
}

// TestRequiredRepeatsForPower verifies INF-05 exact discrete Fisher statistical power
// and minimum runs_per_case calculation.
func TestRequiredRepeatsForPower(t *testing.T) {
	// 1. Cross-verify fast ExactFisherPower against brute-force sum calling FisherExactTwoSided directly.
	brutePower := func(n int, pA, pB, alpha float64) float64 {
		lg := precomputeLogFactorials(n)
		pmfA := binomialPMF(n, pA, lg)
		pmfB := binomialPMF(n, pB, lg)
		sum := 0.0
		for kA := 0; kA <= n; kA++ {
			for kB := 0; kB <= n; kB++ {
				if FisherExactTwoSided(kA, n, kB, n) <= alpha+1e-12 {
					sum += pmfA[kA] * pmfB[kB]
				}
			}
		}
		return sum
	}
	for _, tc := range []struct {
		n            int
		pA, pB, alph float64
	}{
		{3, 0.0, 1.0, 0.05},
		{4, 0.2, 0.9, 0.05},
		{8, 0.2, 0.9, 0.05},
		{12, 0.3, 0.8, 0.05},
		{10, 0.1, 0.7, 0.01},
	} {
		got := ExactFisherPower(tc.n, tc.pA, tc.pB, tc.alph)
		want := brutePower(tc.n, tc.pA, tc.pB, tc.alph)
		if math.Abs(got-want) > 1e-12 {
			t.Fatalf("ExactFisherPower(%d, %.2f, %.2f, %.2f) = %.15f, brute = %.15f", tc.n, tc.pA, tc.pB, tc.alph, got, want)
		}
	}

	// 2. INF-05 motivating theorem: n=3 can NEVER reach two-sided Fisher p <= 0.05 even for 0% vs 100%!
	if pwr3 := ExactFisherPower(3, 0.0, 1.0, 0.05); pwr3 != 0.0 {
		t.Fatalf("expected ExactFisherPower(3, 0, 1, 0.05) == 0, got %f", pwr3)
	}

	// 3. Prompt canonical case: pA=0.2, pB=0.9, alpha=0.05, targetPower=0.8.
	n := RequiredRepeatsForPower(0.2, 0.9, 0.05, 0.8)
	if n < 4 {
		t.Fatalf("expected RequiredRepeatsForPower(0.2, 0.9, 0.05, 0.8) >= 4, got %d", n)
	}
	if pwr := ExactFisherPower(n, 0.2, 0.9, 0.05); pwr < 0.8 {
		t.Fatalf("ExactFisherPower(%d, 0.2, 0.9, 0.05) = %.6f < 0.8", n, pwr)
	}
	if prevPwr := ExactFisherPower(n-1, 0.2, 0.9, 0.05); prevPwr >= 0.8 {
		t.Fatalf("expected n=%d to be minimal, but n-1=%d already achieves power %.6f >= 0.8", n, n-1, prevPwr)
	}

	// 4. Symmetry: swapping pA and pB yields identical required repeats.
	if nRev := RequiredRepeatsForPower(0.9, 0.2, 0.05, 0.8); nRev != n {
		t.Fatalf("symmetry violated: (0.2,0.9)->%d vs (0.9,0.2)->%d", n, nRev)
	}

	// 5. Monotonicity across effect sizes: larger gap needs fewer repeats.
	nLargeGap := RequiredRepeatsForPower(0.05, 0.95, 0.05, 0.8)
	nSmallGap := RequiredRepeatsForPower(0.3, 0.7, 0.05, 0.8)
	if !(nLargeGap > 0 && nLargeGap <= n && n < nSmallGap) {
		t.Fatalf("expected nLargeGap (%d) <= n (%d) < nSmallGap (%d)", nLargeGap, n, nSmallGap)
	}
	if ExactFisherPower(nSmallGap, 0.3, 0.7, 0.05) < 0.8 || ExactFisherPower(nSmallGap-1, 0.3, 0.7, 0.05) >= 0.8 {
		t.Fatalf("nSmallGap=%d not exact minimum for (0.3, 0.7, 0.05, 0.8)", nSmallGap)
	}

	// 6. Smaller effect exercising > 200 bracket/binary search path (pA=0.45, pB=0.55 -> n > 300).
	nTinyGap := RequiredRepeatsForPower(0.45, 0.55, 0.05, 0.8)
	if nTinyGap <= powerLinearLimitN {
		t.Fatalf("expected nTinyGap > %d, got %d", powerLinearLimitN, nTinyGap)
	}
	if pwr := ExactFisherPower(nTinyGap, 0.45, 0.55, 0.05); pwr < 0.8 {
		t.Fatalf("ExactFisherPower(%d, 0.45, 0.55, 0.05) = %.6f < 0.8", nTinyGap, pwr)
	}
	if prevPwr := ExactFisherPower(nTinyGap-1, 0.45, 0.55, 0.05); prevPwr >= 0.8 {
		t.Fatalf("nTinyGap=%d not minimal: n-1=%d already achieves %.6f", nTinyGap, nTinyGap-1, prevPwr)
	}

	// 7. Invalid inputs return 0 cleanly.
	for _, bad := range [][4]float64{
		{0.5, 0.5, 0.05, 0.8},
		{-0.1, 0.9, 0.05, 0.8},
		{0.2, 1.1, 0.05, 0.8},
		{0.2, 0.9, 0.0, 0.8},
		{0.2, 0.9, 1.0, 0.8},
		{0.2, 0.9, 0.05, 0.0},
		{0.2, 0.9, 0.05, 1.0},
	} {
		if got := RequiredRepeatsForPower(bad[0], bad[1], bad[2], bad[3]); got != 0 {
			t.Fatalf("expected 0 for invalid args %v, got %d", bad, got)
		}
	}
}

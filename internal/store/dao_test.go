package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeBlobHash(t *testing.T) {
	valid := HashBytes([]byte("zoorompt-blob"))

	got, err := NormalizeBlobHash(valid)
	if err != nil || got != valid {
		t.Fatalf("bare valid hash: got (%q, %v), want (%q, nil)", got, err, valid)
	}

	got, err = NormalizeBlobHash("sha256:" + valid)
	if err != nil || got != valid {
		t.Fatalf("prefixed valid hash: got (%q, %v), want (%q, nil)", got, err, valid)
	}

	badInputs := []string{
		"",
		"sha256:",
		"sha256:sha256:" + valid,
		"SHA256:" + valid,
		strings.ToUpper(valid),
		"sha256:" + strings.ToUpper(valid),
		"../etc/passwd",
		"sha256:../etc/passwd",
		valid[:63],
		valid + "a",
	}
	for _, raw := range badInputs {
		if _, err := NormalizeBlobHash(raw); !errors.Is(err, ErrInvalidBlobHash) {
			t.Fatalf("NormalizeBlobHash(%q): expected ErrInvalidBlobHash, got %v", raw, err)
		}
	}
}

func TestProjectsVersionsCasesScenariosEnvironments(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Empty DB returns ClassShareable for D-10b backup gate.
	maxCls, err := st.ListAllProjectClasses(ctx)
	if err != nil || maxCls != ClassShareable {
		t.Fatalf("empty ListAllProjectClasses: got (%s, %v), want shareable", maxCls, err)
	}

	p1, err := st.CreateProject(ctx, "pub-proj", ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := st.CreateProject(ctx, "redacted-proj", ClassRedacted)
	if err != nil {
		t.Fatal(err)
	}
	maxCls, err = st.ListAllProjectClasses(ctx)
	if err != nil || maxCls != ClassRedacted {
		t.Fatalf("ListAllProjectClasses with redacted: got (%s, %v)", maxCls, err)
	}
	p3, err := st.CreateProject(ctx, "local-proj", ClassLocalOnly)
	if err != nil {
		t.Fatal(err)
	}
	maxCls, err = st.ListAllProjectClasses(ctx)
	if err != nil || maxCls != ClassLocalOnly {
		t.Fatalf("ListAllProjectClasses with local-only: got (%s, %v)", maxCls, err)
	}

	projects, err := st.ListProjects(ctx)
	if err != nil || len(projects) != 3 {
		t.Fatalf("ListProjects: got %d (%v)", len(projects), err)
	}
	if projects[0].ID != p1.ID || projects[1].ID != p2.ID || projects[2].ID != p3.ID {
		t.Fatalf("ListProjects order mismatch: %+v", projects)
	}

	blob, _, err := st.Blobs().Put([]byte("manifest-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	v1 := HashBytes([]byte("ver-1"))
	v2 := HashBytes([]byte("ver-2"))
	if err := st.PutPromptVersion(ctx, PromptVersion{ID: v1, Kind: "skill", ManifestBlob: blob}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutPromptVersion(ctx, PromptVersion{ID: v2, Kind: "file", ManifestBlob: blob}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddProjectPrompt(ctx, p1.ID, v1); err != nil {
		t.Fatal(err)
	}
	if err := st.AddProjectPrompt(ctx, p1.ID, v2); err != nil {
		t.Fatal(err)
	}
	if err := st.AddVersionFloor(ctx, v2, "claim", "01JCLAIM", ClassRedacted); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendVersionLineage(ctx, VersionLineage{ProjectID: p1.ID, VersionID: v1, Label: "v1", OriginKind: "import"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendVersionLineage(ctx, VersionLineage{ProjectID: p1.ID, VersionID: v2, ParentVersionID: v1, Label: "v2", OriginKind: "suggestion", OriginID: "01JCLAIM"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendVersionLineage(ctx, VersionLineage{ProjectID: p1.ID, VersionID: v1, ParentVersionID: v2, Label: "v3-revert", OriginKind: "edit"}); err != nil {
		t.Fatal(err)
	}

	gotV, err := st.GetPromptVersion(ctx, v1)
	if err != nil || gotV.Kind != "skill" {
		t.Fatalf("GetPromptVersion: %+v, err=%v", gotV, err)
	}
	if _, err := st.GetPromptVersion(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	lineage, err := st.GetVersionLineage(ctx, p1.ID)
	if err != nil || len(lineage) != 3 || lineage[2].Label != "v3-revert" {
		t.Fatalf("GetVersionLineage: %+v, err=%v", lineage, err)
	}
	floors, err := st.GetVersionFloors(ctx, v2)
	if err != nil || len(floors) != 1 || floors[0].DataClass != ClassRedacted {
		t.Fatalf("GetVersionFloors: %+v, err=%v", floors, err)
	}

	projVers, err := st.ListProjectVersions(ctx, p1.ID)
	if err != nil || len(projVers) != 2 {
		t.Fatalf("ListProjectVersions: got %d (%v)", len(projVers), err)
	}
	byID := map[string]VersionWithLineage{}
	for _, pv := range projVers {
		byID[pv.Version.ID] = pv
	}
	if byID[v1].EffectiveClass != ClassShareable || len(byID[v1].Lineage) != 2 || byID[v1].LatestLineage.Label != "v3-revert" {
		t.Fatalf("unexpected v1 VersionWithLineage: %+v", byID[v1])
	}
	if byID[v2].EffectiveClass != ClassRedacted || len(byID[v2].Floors) != 1 || byID[v2].LatestLineage.Label != "v2" {
		t.Fatalf("unexpected v2 VersionWithLineage: %+v", byID[v2])
	}

	// Scenarios, Cases & Environments
	scID := HashBytes([]byte("sc-1"))
	if err := st.PutScenario(ctx, Scenario{ID: scID, Name: "multi-turn", TurnsBlob: blob, InputsManifest: blob, MockToolsBlob: blob}, p1.ID); err != nil {
		t.Fatal(err)
	}
	gotSc, err := st.GetScenario(ctx, scID)
	if err != nil || gotSc.Name != "multi-turn" || gotSc.MockToolsBlob != blob {
		t.Fatalf("GetScenario: %+v, err=%v", gotSc, err)
	}
	if _, err := st.GetScenario(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for scenario, got %v", err)
	}
	scs, err := st.ListProjectScenarios(ctx, p1.ID)
	if err != nil || len(scs) != 1 || scs[0].ID != scID {
		t.Fatalf("ListProjectScenarios: %+v, err=%v", scs, err)
	}

	c1ID := HashBytes([]byte("case-msg"))
	c2ID := HashBytes([]byte("case-sc"))
	if err := st.PutCase(ctx, Case{ID: c1ID, Suite: "core", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.PutCase(ctx, Case{ID: c2ID, Suite: "multi", ScenarioID: scID, InputsManifest: blob, GradersBlob: blob}, p1.ID); err != nil {
		t.Fatal(err)
	}
	gotC, err := st.GetCase(ctx, c2ID)
	if err != nil || gotC.ScenarioID != scID || gotC.MessageBlob != "" {
		t.Fatalf("GetCase: %+v, err=%v", gotC, err)
	}
	if _, err := st.GetCase(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for case, got %v", err)
	}
	cases, err := st.ListProjectCases(ctx, p1.ID)
	if err != nil || len(cases) != 2 {
		t.Fatalf("ListProjectCases: %+v, err=%v", cases, err)
	}

	env1 := Environment{ID: HashBytes([]byte("env-a")), Runner: "claudecode", RunnerVersion: "2.1.0", Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-5", Effort: "high", OS: "darwin"}
	env2 := Environment{ID: HashBytes([]byte("env-b")), Runner: "ollama", RunnerVersion: "0.6.0", Mode: "controlled", AuthMode: "local", Model: "qwen2.5:14b", OS: "darwin"}
	if err := st.PutEnvironment(ctx, env1); err != nil {
		t.Fatal(err)
	}
	if err := st.PutEnvironment(ctx, env2); err != nil {
		t.Fatal(err)
	}
	gotEnv, err := st.GetEnvironment(ctx, env1.ID)
	if err != nil || gotEnv.Model != "claude-sonnet-4-5" || gotEnv.AuthMode != "api_key" {
		t.Fatalf("GetEnvironment: %+v, err=%v", gotEnv, err)
	}
	if _, err := st.GetEnvironment(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for environment, got %v", err)
	}
	envs, err := st.ListEnvironments(ctx)
	if err != nil || len(envs) != 2 {
		t.Fatalf("ListEnvironments: %+v, err=%v", envs, err)
	}
}

func TestSearchSentenceHistory(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, err := st.CreateProject(ctx, "search-proj", ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	blob, _, err := st.Blobs().Put([]byte("meta"))
	if err != nil {
		t.Fatal(err)
	}

	sentText := "반드시 근거를 인용하세요."
	sentBlob, _, err := st.Blobs().Put([]byte(sentText))
	if err != nil {
		t.Fatal(err)
	}
	sentHash := HashBytes([]byte(sentText))

	v1 := HashBytes([]byte("v1"))
	v2 := HashBytes([]byte("v2"))
	v3 := HashBytes([]byte("v3"))
	vTut := HashBytes([]byte("v-tut"))
	for _, vid := range []string{v1, v2, v3, vTut} {
		_ = st.PutPromptVersion(ctx, PromptVersion{ID: vid, Kind: "skill", ManifestBlob: blob})
		_ = st.AddProjectPrompt(ctx, proj.ID, vid)
	}
	_, _ = st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: v1, Label: "v1", OriginKind: "import"})
	_, _ = st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: v2, ParentVersionID: v1, Label: "v2", OriginKind: "edit"})
	_, _ = st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: v3, ParentVersionID: v2, Label: "v3", OriginKind: "edit"})
	_, _ = st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: vTut, ParentVersionID: v1, Label: "tut-step1", OriginKind: "tutorial"})

	caseID := HashBytes([]byte("case-search"))
	_ = st.PutCase(ctx, Case{ID: caseID, Suite: "s", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, proj.ID)

	envClaude := Environment{ID: HashBytes([]byte("env-claude")), Runner: "claudecode", RunnerVersion: "2.1", Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-5", OS: "darwin"}
	envOpenAI := Environment{ID: HashBytes([]byte("env-openai")), Runner: "openai", RunnerVersion: "1.0", Mode: "controlled", AuthMode: "api_key", Model: "gpt-5.2", OS: "darwin"}
	_ = st.PutEnvironment(ctx, envClaude)
	_ = st.PutEnvironment(ctx, envOpenAI)

	// Change 1: adds the sentence (v1 -> v2). Also verify SaveChangeWithUnits idempotency.
	ch1 := Change{ID: HashBytes([]byte(v1 + v2)), AVersion: v1, BVersion: v2}
	u1 := []ChangeUnit{{Seq: 1, Kind: "add", Scope: "sentence", File: "SKILL.md", BRange: "L10-L10", BTextHash: sentHash}}
	s1 := []Sentence{{TextHash: sentHash, TextBlob: sentBlob, Lang: "ko"}}
	if err := st.SaveChangeWithUnits(ctx, ch1, u1, s1); err != nil {
		t.Fatalf("SaveChangeWithUnits #1: %v", err)
	}
	if err := st.SaveChangeWithUnits(ctx, ch1, u1, s1); err != nil {
		t.Fatalf("SaveChangeWithUnits idempotent retry: %v", err)
	}

	gotCh, gotUnits, err := st.GetChange(ctx, v1, v2)
	if err != nil || gotCh.ID != ch1.ID || len(gotUnits) != 1 || gotUnits[0].BTextHash != sentHash {
		t.Fatalf("GetChange mismatch: ch=%+v units=%+v err=%v", gotCh, gotUnits, err)
	}
	gotCh2, _, err := st.GetChangeByID(ctx, ch1.ID)
	if err != nil || gotCh2.ID != ch1.ID {
		t.Fatalf("GetChangeByID mismatch: %+v err=%v", gotCh2, err)
	}

	// Change 2: removes the same sentence (v2 -> v3).
	ch2 := Change{ID: HashBytes([]byte(v2 + v3)), AVersion: v2, BVersion: v3}
	u2 := []ChangeUnit{{Seq: 1, Kind: "remove", Scope: "sentence", File: "SKILL.md", ARange: "L10-L10", ATextHash: sentHash}}
	if err := st.SaveChangeWithUnits(ctx, ch2, u2, s1); err != nil {
		t.Fatalf("SaveChangeWithUnits #2: %v", err)
	}

	// Change 3: tutorial change adding the same sentence (v1 -> vTut).
	chTut := Change{ID: HashBytes([]byte(v1 + vTut)), AVersion: v1, BVersion: vTut}
	uTut := []ChangeUnit{{Seq: 1, Kind: "add", Scope: "sentence", File: "SKILL.md", BRange: "L5-L5", BTextHash: sentHash}}
	if err := st.SaveChangeWithUnits(ctx, chTut, uTut, s1); err != nil {
		t.Fatalf("SaveChangeWithUnits tutorial: %v", err)
	}

	// Experiment 1 (Claude, B wins).
	exp1, err := st.CreateExperiment(ctx, Experiment{
		ProjectID: proj.ID, ChangeID: ch1.ID, EnvironmentID: envClaude.ID,
		CriteriaBlob: blob, RunsPerCase: 3, CostCap: 1.0,
	}, []string{caseID})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind: "experiment", ExperimentID: exp1.ID, CaseID: caseID, Arm: "B", Repeat: 1, Order: 1,
			Status: "passed", ContextCaptureStatus: "full", AnsweredModels: `["claude-sonnet-4-5-20250929"]`,
		},
	})
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp1.ID, Status: "completed", Reason: "done"})
	if err := st.AppendVerdict(ctx, Verdict{
		ExperimentID: exp1.ID, CaseID: caseID, GraderID: "", KA: 0, NA: 3, KB: 3, NB: 3, Result: "B wins", FisherP: 0.1,
	}); err != nil {
		t.Fatal(err)
	}

	// Experiment 2 (OpenAI, A wins).
	exp2, err := st.CreateExperiment(ctx, Experiment{
		ProjectID: proj.ID, ChangeID: ch2.ID, EnvironmentID: envOpenAI.ID,
		CriteriaBlob: blob, RunsPerCase: 3, CostCap: 1.0,
	}, []string{caseID})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind: "experiment", ExperimentID: exp2.ID, CaseID: caseID, Arm: "A", Repeat: 1, Order: 1,
			Status: "passed", ContextCaptureStatus: "full", AnsweredModels: `["gpt-5.2"]`,
		},
	})
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp2.ID, Status: "completed", Reason: "done"})
	if err := st.AppendVerdict(ctx, Verdict{
		ExperimentID: exp2.ID, CaseID: caseID, GraderID: "", KA: 3, NA: 3, KB: 0, NB: 3, Result: "A wins", FisherP: 0.1,
	}); err != nil {
		t.Fatal(err)
	}

	// Standalone tutorial run on vTut (no experiment).
	_, err = st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind: "tutorial", ProjectID: proj.ID, VersionID: vTut, EnvironmentID: envClaude.ID,
			Status: "passed", ContextCaptureStatus: "full", AnsweredModels: `["claude-sonnet-4-5-20250929"]`,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Query by Korean substring, default IncludeTutorials=false -> returns both formal experiments only.
	hits, err := st.SearchSentenceHistory(ctx, SearchHistoryFilter{Query: "근거를 인용"})
	if err != nil {
		t.Fatalf("SearchSentenceHistory: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 formal experiment hits, got %d: %+v", len(hits), hits)
	}
	byExp := map[string]HistoryHit{}
	for _, h := range hits {
		byExp[h.ExperimentID] = h
	}
	h1 := byExp[exp1.ID]
	if h1.Kind != "add" || h1.Model != "claude-sonnet-4-5" || h1.VerdictResult != "B wins" || !h1.HasVerdict || h1.RunCount != 1 || h1.BText != sentText || h1.Lang != "ko" {
		t.Fatalf("unexpected exp1 hit: %+v", h1)
	}
	h2 := byExp[exp2.ID]
	if h2.Kind != "remove" || h2.Model != "gpt-5.2" || h2.VerdictResult != "A wins" || !h2.HasVerdict || h2.RunCount != 1 || h2.AText != sentText {
		t.Fatalf("unexpected exp2 hit: %+v", h2)
	}

	// Filter by exact TextHash + Model.
	modelHits, err := st.SearchSentenceHistory(ctx, SearchHistoryFilter{TextHash: sentHash, Model: "claude-sonnet"})
	if err != nil || len(modelHits) != 1 || modelHits[0].ExperimentID != exp1.ID {
		t.Fatalf("model filter mismatch: %+v err=%v", modelHits, err)
	}

	// Filter by Kind.
	remHits, err := st.SearchSentenceHistory(ctx, SearchHistoryFilter{TextHash: sentHash, Kind: "remove"})
	if err != nil || len(remHits) != 1 || remHits[0].ExperimentID != exp2.ID {
		t.Fatalf("kind filter mismatch: %+v err=%v", remHits, err)
	}

	// IncludeTutorials=true brings in the tutorial run hit as well.
	allHits, err := st.SearchSentenceHistory(ctx, SearchHistoryFilter{TextHash: sentHash, IncludeTutorials: true})
	if err != nil || len(allHits) != 3 {
		t.Fatalf("IncludeTutorials=true expected 3 hits, got %d (%v): %+v", len(allHits), err, allHits)
	}
	tutFound := false
	for _, h := range allHits {
		if h.IsTutorial && h.BVersion == vTut {
			tutFound = true
		}
	}
	if !tutFound {
		t.Fatalf("expected tutorial hit in IncludeTutorials=true results: %+v", allHits)
	}
}

func TestEffectiveExperimentAndCaseClassAndFullD10fDerivations(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pShare, _ := st.CreateProject(ctx, "shareable-proj", ClassShareable)
	pRedact, _ := st.CreateProject(ctx, "redacted-proj", ClassRedacted)
	pLocal, _ := st.CreateProject(ctx, "local-proj", ClassLocalOnly)
	blob, _, _ := st.Blobs().Put([]byte("d10f-data"))

	// Versions
	vA := HashBytes([]byte("d10f-vA"))
	vB := HashBytes([]byte("d10f-vB"))
	vRed := HashBytes([]byte("d10f-vRed"))
	for _, vid := range []string{vA, vB, vRed} {
		_ = st.PutPromptVersion(ctx, PromptVersion{ID: vid, Kind: "skill", ManifestBlob: blob})
		_ = st.AddProjectPrompt(ctx, pShare.ID, vid)
	}
	_ = st.AddVersionFloor(ctx, vRed, "claim", "01JFLOOR", ClassRedacted)

	// Scenarios & wrapped cases
	scShare := HashBytes([]byte("sc-share"))
	scLocal := HashBytes([]byte("sc-local"))
	_ = st.PutScenario(ctx, Scenario{ID: scShare, Name: "public-sc", TurnsBlob: blob, InputsManifest: blob}, pShare.ID)
	_ = st.PutScenario(ctx, Scenario{ID: scLocal, Name: "secret-sc", TurnsBlob: blob, InputsManifest: blob}, pLocal.ID)

	if cls, err := st.EffectiveScenarioClass(ctx, scShare); err != nil || cls != ClassShareable {
		t.Fatalf("EffectiveScenarioClass(scShare): %s %v", cls, err)
	}
	if cls, err := st.EffectiveScenarioClass(ctx, "missing"); !errors.Is(err, ErrNotFound) || cls != ClassLocalOnly {
		t.Fatalf("missing scenario must fail closed to local-only, got (%s, %v)", cls, err)
	}

	// Case in shareable project wrapping local-only scenario -> MUST derive local-only (D-10f)!
	caseWrappedLocal := HashBytes([]byte("case-wraps-local"))
	_ = st.PutCase(ctx, Case{ID: caseWrappedLocal, Suite: "s", ScenarioID: scLocal, InputsManifest: blob, GradersBlob: blob}, pShare.ID)
	if cls, err := st.EffectiveCaseClass(ctx, caseWrappedLocal); err != nil || cls != ClassLocalOnly {
		t.Fatalf("wrapped local-only scenario case must be local-only, got (%s, %v)", cls, err)
	}

	// Case in redacted project wrapping scShare (for scenario elevation test below).
	caseWrapsShare := HashBytes([]byte("case-wraps-share"))
	_ = st.PutCase(ctx, Case{ID: caseWrapsShare, Suite: "s", ScenarioID: scShare, InputsManifest: blob, GradersBlob: blob}, pRedact.ID)

	caseShare := HashBytes([]byte("case-share"))
	_ = st.PutCase(ctx, Case{ID: caseShare, Suite: "s", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, pShare.ID)

	// CheckCaseClassElevation: linking caseShare into pLocal elevates pShare.
	caseImp, err := st.CheckCaseClassElevation(ctx, pLocal.ID, caseShare)
	if err != nil || !caseImp.WouldElevate || caseImp.CurrentClass != ClassShareable || caseImp.NewClass != ClassLocalOnly || len(caseImp.AffectedProjects) != 1 || caseImp.AffectedProjects[0].ID != pShare.ID {
		t.Fatalf("CheckCaseClassElevation mismatch: %+v err=%v", caseImp, err)
	}
	// Linking caseShare into pShare does not elevate.
	noImp, err := st.CheckCaseClassElevation(ctx, pShare.ID, caseShare)
	if err != nil || noImp.WouldElevate {
		t.Fatalf("expected no elevation for same project, got %+v err=%v", noImp, err)
	}

	// CheckScenarioClassElevation: linking scShare into pLocal elevates BOTH pShare (direct) AND pRedact (via wrapping caseWrapsShare)!
	scImp, err := st.CheckScenarioClassElevation(ctx, pLocal.ID, scShare)
	if err != nil || !scImp.WouldElevate || scImp.CurrentClass != ClassShareable || scImp.NewClass != ClassLocalOnly || len(scImp.AffectedProjects) != 2 {
		t.Fatalf("CheckScenarioClassElevation mismatch: %+v err=%v", scImp, err)
	}

	// Change & Sentence derivations.
	sentHash := HashBytes([]byte("redacted-sentence"))
	chShare := Change{ID: HashBytes([]byte(vA + vB)), AVersion: vA, BVersion: vB}
	chRed := Change{ID: HashBytes([]byte(vA + vRed)), AVersion: vA, BVersion: vRed}
	_ = st.SaveChangeWithUnits(ctx, chShare, nil, nil)
	_ = st.SaveChangeWithUnits(ctx, chRed,
		[]ChangeUnit{{Seq: 1, Kind: "add", Scope: "sentence", File: "SKILL.md", BTextHash: sentHash}},
		[]Sentence{{TextHash: sentHash, TextBlob: blob, Lang: "en"}},
	)
	if cls, err := st.EffectiveChangeClass(ctx, chShare.ID); err != nil || cls != ClassShareable {
		t.Fatalf("EffectiveChangeClass(chShare): %s %v", cls, err)
	}
	if cls, err := st.EffectiveChangeClass(ctx, chRed.ID); err != nil || cls != ClassRedacted {
		t.Fatalf("EffectiveChangeClass(chRed): %s %v", cls, err)
	}
	if cls, err := st.EffectiveSentenceClass(ctx, sentHash); err != nil || cls != ClassRedacted {
		t.Fatalf("EffectiveSentenceClass: %s %v", cls, err)
	}

	env := Environment{ID: HashBytes([]byte("env-d10f")), Runner: "claudecode", RunnerVersion: "2.1", Mode: "harness", AuthMode: "oauth", Model: "claude-sonnet-4-5", OS: "darwin"}
	_ = st.PutEnvironment(ctx, env)

	// Shareable experiment vs experiment with wrapped local-only case.
	expShare, err := st.CreateExperiment(ctx, Experiment{
		ProjectID: pShare.ID, ChangeID: chShare.ID, EnvironmentID: env.ID, CriteriaBlob: blob, RunsPerCase: 1, CostCap: 1.0,
	}, []string{caseShare})
	if err != nil {
		t.Fatal(err)
	}
	expLocalViaCase, err := st.CreateExperiment(ctx, Experiment{
		ProjectID: pShare.ID, ChangeID: chShare.ID, EnvironmentID: env.ID, CriteriaBlob: blob, RunsPerCase: 1, CostCap: 1.0,
	}, []string{caseWrappedLocal})
	if err != nil {
		t.Fatal(err)
	}

	if cls, err := st.EffectiveExperimentClass(ctx, expShare.ID); err != nil || cls != ClassShareable {
		t.Fatalf("EffectiveExperimentClass(expShare): %s %v", cls, err)
	}
	if cls, err := st.EffectiveExperimentClass(ctx, expLocalViaCase.ID); err != nil || cls != ClassLocalOnly {
		t.Fatalf("EffectiveExperimentClass(expLocalViaCase) must be local-only, got (%s, %v)", cls, err)
	}

	// EffectiveRunClass for experiment run vs exploratory run.
	expRunID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "experiment", ExperimentID: expLocalViaCase.ID, CaseID: caseWrappedLocal, Arm: "A", Status: "passed", ContextCaptureStatus: "full"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveRunClass(ctx, expRunID); err != nil || cls != ClassLocalOnly {
		t.Fatalf("EffectiveRunClass(expRun): %s %v", cls, err)
	}
	explRunID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "exploratory", ProjectID: pShare.ID, VersionID: vRed, EnvironmentID: env.ID, ScenarioID: scShare, Status: "passed", ContextCaptureStatus: "full"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveRunClass(ctx, explRunID); err != nil || cls != ClassRedacted {
		t.Fatalf("EffectiveRunClass(explRun with redacted version): %s %v", cls, err)
	}

	// EffectiveReviewClass: shareable project reviewing redacted-floored version -> redacted.
	_ = st.PutGuideSet(ctx, GuideSet{ID: "gs-1", TargetModel: "claude-sonnet-4-5", EntryHashes: "[]"})
	revID := NewULID()
	if err := st.SaveReview(ctx, Review{
		ID: revID, ProjectID: pShare.ID, VersionID: vRed, GuideSetID: "gs-1", Model: "claude-sonnet-4-5", OutputBlob: blob,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveReviewClass(ctx, revID); err != nil || cls != ClassRedacted {
		t.Fatalf("EffectiveReviewClass: %s %v", cls, err)
	}

	// EffectiveAnalysisClass & EffectiveClaimClass with claim_event.followup_experiment_id elevation!
	_ = st.PutLens(ctx, Lens{Name: "sentence-diff", Version: "1.0", DefinitionBlob: blob})
	anaID := NewULID()
	claimID := NewULID()
	if err := st.SaveAnalysis(ctx, Analysis{
		ID: anaID, ExperimentID: expShare.ID, Lens: "sentence-diff", LensVersion: "1.0",
		Model: "claude-sonnet-4-5", InputsHash: blob, OutputBlob: blob,
	}, []Claim{{ID: claimID, Text: "Adding rule improves pass rate", CitedRuns: "[]"}}); err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveAnalysisClass(ctx, anaID); err != nil || cls != ClassShareable {
		t.Fatalf("EffectiveAnalysisClass: %s %v", cls, err)
	}
	if cls, err := st.EffectiveClaimClass(ctx, claimID); err != nil || cls != ClassShareable {
		t.Fatalf("EffectiveClaimClass before followup: %s %v", cls, err)
	}

	// Append claim_event referencing local-only followup experiment -> claim class MUST rise to local-only!
	if _, err := st.AppendClaimEvent(ctx, ClaimEvent{
		ClaimID: claimID, Status: "verified", FollowupExperimentID: expLocalViaCase.ID, RuleBlob: blob,
	}); err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveClaimClass(ctx, claimID); err != nil || cls != ClassLocalOnly {
		t.Fatalf("EffectiveClaimClass after local-only followup MUST be local-only, got (%s, %v)", cls, err)
	}

	// EffectiveRuleEvidenceClass: shareable experiment citing elevated local-only claim -> local-only!
	rePlain, err := st.AppendRuleEvidence(ctx, RuleEvidence{
		PluginID: "ko-linter", PluginVersionRef: "1.0.0", RuleID: "ko/no-hedge",
		ExperimentID: expShare.ID, SupportedArm: "B", Direction: "supports",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveRuleEvidenceClass(ctx, rePlain.ID); err != nil || cls != ClassShareable {
		t.Fatalf("EffectiveRuleEvidenceClass(shareable): %s %v", cls, err)
	}
	reWithClaim, err := st.AppendRuleEvidence(ctx, RuleEvidence{
		PluginID: "ko-linter", PluginVersionRef: "1.0.0", RuleID: "ko/no-hedge",
		ExperimentID: expShare.ID, ClaimID: claimID, SupportedArm: "B", Direction: "supports",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveRuleEvidenceClass(ctx, reWithClaim.ID); err != nil || cls != ClassLocalOnly {
		t.Fatalf("EffectiveRuleEvidenceClass(with elevated claim) MUST be local-only, got (%s, %v)", cls, err)
	}

	// EffectiveReleaseClass: shareable vs cited elevated claim vs unknown object (fail-closed).
	relCls, err := st.EffectiveReleaseClass(ctx, pShare.ID, vA, ReleaseCitations{
		ExperimentIDs: []string{expShare.ID},
		CaseIDs:       []string{caseShare},
	})
	if err != nil || relCls != ClassShareable {
		t.Fatalf("EffectiveReleaseClass(all shareable): %s %v", relCls, err)
	}
	relElevated, err := st.EffectiveReleaseClass(ctx, pShare.ID, vA, ReleaseCitations{
		ExperimentIDs: []string{expShare.ID},
		ClaimIDs:      []string{claimID},
	})
	if err != nil || relElevated != ClassLocalOnly {
		t.Fatalf("EffectiveReleaseClass(citing elevated claim) MUST be local-only, got (%s, %v)", relElevated, err)
	}
	if cls, err := st.EffectiveReleaseClass(ctx, pShare.ID, vA, ReleaseCitations{ClaimIDs: []string{"does-not-exist"}}); !errors.Is(err, ErrNotFound) || cls != ClassLocalOnly {
		t.Fatalf("missing cited claim must fail closed to local-only, got (%s, %v)", cls, err)
	}

	// Saved release & tutorial progress derivations.
	relID := NewULID()
	if err := st.SaveRelease(ctx, Release{
		ID: relID, ProjectID: pShare.ID, VersionID: vA, TargetFormat: "claude-plugin", ProvenanceBlob: blob,
	}); err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveSavedReleaseClass(ctx, relID, ReleaseCitations{ClaimIDs: []string{claimID}}); err != nil || cls != ClassLocalOnly {
		t.Fatalf("EffectiveSavedReleaseClass: %s %v", cls, err)
	}

	tutRunID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "tutorial", ProjectID: pShare.ID, VersionID: vRed, EnvironmentID: env.ID, Status: "passed", ContextCaptureStatus: "full"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tp, err := st.AppendTutorialProgress(ctx, TutorialProgress{
		WorkshopID: "ws-1", StepID: "step-1", VersionID: vA, RunID: tutRunID, Status: "passed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cls, err := st.EffectiveTutorialProgressClass(ctx, tp.ID); err != nil || cls != ClassRedacted {
		t.Fatalf("EffectiveTutorialProgressClass: %s %v", cls, err)
	}
}

func TestExperimentsRunsVerdictsAndVotes(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, _ := st.CreateProject(ctx, "exp-dao", ClassShareable)
	blob, _, _ := st.Blobs().Put([]byte("run-payload"))
	vA := HashBytes([]byte("run-vA"))
	vB := HashBytes([]byte("run-vB"))
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: vA, Kind: "skill", ManifestBlob: blob})
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: vB, Kind: "skill", ManifestBlob: blob})
	_ = st.AddProjectPrompt(ctx, proj.ID, vA)
	_ = st.AddProjectPrompt(ctx, proj.ID, vB)
	chID := HashBytes([]byte(vA + vB))
	_ = st.PutChange(ctx, Change{ID: chID, AVersion: vA, BVersion: vB})
	envID := HashBytes([]byte("env-exp"))
	_ = st.PutEnvironment(ctx, Environment{ID: envID, Runner: "claudecode", RunnerVersion: "2.1", Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-5", OS: "darwin"})

	cTarget := HashBytes([]byte("c-target"))
	cGuard := HashBytes([]byte("c-guard"))
	_ = st.PutCase(ctx, Case{ID: cTarget, Suite: "t", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, proj.ID)
	_ = st.PutCase(ctx, Case{ID: cGuard, Suite: "g", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, proj.ID)

	exp, err := st.CreateExperimentWithCases(ctx, Experiment{
		ProjectID: proj.ID, ChangeID: chID, EnvironmentID: envID, CriteriaBlob: blob, RunsPerCase: 2, CostCap: 3.0,
	}, []ExperimentCase{
		{CaseID: cTarget, IsTarget: true},
		{CaseID: cGuard, IsTarget: false},
	})
	if err != nil {
		t.Fatalf("CreateExperimentWithCases: %v", err)
	}

	gotExp, gotState, gotCases, err := st.GetExperiment(ctx, exp.ID)
	if err != nil || gotExp.ID != exp.ID || gotState.Status != "draft" || gotState.EffectiveCostCap != 3.0 || len(gotCases) != 2 {
		t.Fatalf("GetExperiment mismatch: exp=%+v state=%+v cases=%+v err=%v", gotExp, gotState, gotCases, err)
	}
	if !gotCases[0].IsTarget || gotCases[1].IsTarget {
		t.Fatalf("expected target case first and non-target second, got %+v", gotCases)
	}

	// Commit 2 experiment runs (one passed, one env_failed) + 2 exploratory runs.
	r1ID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind: "experiment", ExperimentID: exp.ID, CaseID: cTarget, Arm: "A", Repeat: 1, Slot: 0, Order: 1,
			Status: "passed", ContextCaptureStatus: "full", SystemPromptHash: blob, ToolsHash: blob,
			AnsweredModels: `["claude-sonnet-4-5"]`, CostUSD: 0.12, TokensIn: 1000, TokensOut: 200, DurationMS: 900,
		},
		Artifacts:       []RunArtifact{{Kind: "reply", Path: "", Blob: blob}, {Kind: "file", Path: "out.md", Blob: blob}},
		ContextTurns:    []RunContextTurn{{TurnSeq: 1, SystemPromptHash: blob, ToolsHash: blob, MessagesBlob: blob, SegmentsJSON: `{"author_prompt":120}`, TokensIn: 1000, TokensCached: 400, TokensOut: 200}},
		TraceSteps:      []TraceStep{{StepSeq: 1, TurnSeq: 1, Kind: "context_loaded", Title: "Loaded", Summary: "ok"}, {StepSeq: 2, TurnSeq: 1, Kind: "final_answer", Title: "Done", Summary: "done", IsError: false}},
		BehaviourEvents: []BehaviourEvent{{Seq: 1, Kind: "file_write", Subject: "out.md", DetailHash: blob, IsError: false}},
		GraderResults:   []GraderResult{{GraderID: "g1", Result: "pass", Reason: "matched"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind: "experiment", ExperimentID: exp.ID, CaseID: cTarget, Arm: "B", Repeat: 1, Slot: 0, Order: 2,
			Status: "env_failed", EnvFailureReason: "429_rate_limit", ContextCaptureStatus: "partial", CostUSD: 0.03,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	eRun1, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "exploratory", ProjectID: proj.ID, VersionID: vA, EnvironmentID: envID, Status: "passed", ContextCaptureStatus: "full"},
	})
	if err != nil {
		t.Fatal(err)
	}
	eRun2, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "exploratory", ProjectID: proj.ID, VersionID: vB, EnvironmentID: envID, Status: "passed", ContextCaptureStatus: "full"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify GetRun loads complete RunBundle.
	bundle, err := st.GetRun(ctx, r1ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if bundle.Run.ID != r1ID || len(bundle.Artifacts) != 2 || len(bundle.ContextTurns) != 1 || len(bundle.TraceSteps) != 2 || len(bundle.BehaviourEvents) != 1 || len(bundle.GraderResults) != 1 {
		t.Fatalf("GetRun incomplete bundle: %+v", bundle)
	}
	if _, err := st.GetRun(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for GetRun, got %v", err)
	}

	expRuns, err := st.ListExperimentRuns(ctx, exp.ID)
	if err != nil || len(expRuns) != 2 || expRuns[0].Order != 1 || expRuns[1].Order != 2 {
		t.Fatalf("ListExperimentRuns mismatch: %+v err=%v", expRuns, err)
	}
	explRuns, err := st.ListProjectExploratoryRuns(ctx, proj.ID, 1)
	if err != nil || len(explRuns) != 1 || explRuns[0].ID != eRun2 {
		t.Fatalf("ListProjectExploratoryRuns(limit=1) mismatch: %+v (want %s) err=%v", explRuns, eRun2, err)
	}
	allExplRuns, err := st.ListProjectExploratoryRuns(ctx, proj.ID, 10)
	if err != nil || len(allExplRuns) != 2 || allExplRuns[1].ID != eRun1 {
		t.Fatalf("ListProjectExploratoryRuns(limit=10) mismatch: %+v err=%v", allExplRuns, err)
	}

	// Complete experiment, append verdict & blind votes.
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp.ID, Status: "completed", Reason: "finished"})
	events, err := st.ListExperimentEvents(ctx, exp.ID)
	if err != nil || len(events) != 2 || events[0].Status != "draft" || events[1].Status != "completed" {
		t.Fatalf("ListExperimentEvents: %+v err=%v", events, err)
	}
	if err := st.AppendVerdict(ctx, Verdict{
		ExperimentID: exp.ID, CaseID: cTarget, GraderID: "", KA: 1, NA: 1, KB: 0, NB: 0, EnvFailures: 1, Result: "Hold", FisherP: 1.0,
	}); err != nil {
		t.Fatal(err)
	}
	verdicts, err := st.ListExperimentVerdicts(ctx, exp.ID)
	if err != nil || len(verdicts) != 1 || verdicts[0].EnvFailures != 1 {
		t.Fatalf("ListExperimentVerdicts: %+v err=%v", verdicts, err)
	}

	v1, err := st.AppendVote(ctx, Vote{ExperimentID: exp.ID, CaseID: cTarget, Pair: "pair-1", ShownFirst: "B", Choice: "A"})
	if err != nil || v1.ID == "" || v1.Voter != "author" {
		t.Fatalf("AppendVote #1: %+v err=%v", v1, err)
	}
	v2, err := st.AppendVote(ctx, Vote{ExperimentID: exp.ID, CaseID: cTarget, Pair: "pair-2", ShownFirst: "A", Choice: "tie", Voter: "reviewer-2"})
	if err != nil || v2.Voter != "reviewer-2" {
		t.Fatalf("AppendVote #2: %+v err=%v", v2, err)
	}
	votes, err := st.ListExperimentVotes(ctx, exp.ID)
	if err != nil || len(votes) != 2 || votes[0].ID != v1.ID || votes[1].ID != v2.ID {
		t.Fatalf("ListExperimentVotes: %+v err=%v", votes, err)
	}

	summaries, err := st.ListProjectExperiments(ctx, proj.ID)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("ListProjectExperiments: %+v err=%v", summaries, err)
	}
	sum := summaries[0]
	if sum.State.Status != "completed" || sum.CaseCount != 2 || sum.RunCount != 2 || sum.CompletedRuns != 1 || sum.EnvFailures != 1 || len(sum.Verdicts) != 1 || sum.EffectiveClass != ClassShareable {
		t.Fatalf("unexpected ExperimentSummary: %+v", sum)
	}
}

func TestGuidesReviewsLensesAnalysesClaimsAndRuleEvidence(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj1, _ := st.CreateProject(ctx, "rev-proj-1", ClassShareable)
	proj2, _ := st.CreateProject(ctx, "rev-proj-2", ClassShareable)
	blob, _, _ := st.Blobs().Put([]byte("guide-content"))

	// Layered guides (F-16): common, vendor/*, model/*.
	gCommon := GuideEntry{Hash: HashBytes([]byte("g-common")), Layer: "common", SourceURL: "https://example.com/common", Quote: "Be explicit", TextBlob: blob}
	gVendorA := GuideEntry{Hash: HashBytes([]byte("g-va")), Layer: "vendor/anthropic", SourceURL: "https://docs.anthropic.com", Quote: "Use XML tags", TextBlob: blob}
	gVendorO := GuideEntry{Hash: HashBytes([]byte("g-vo")), Layer: "vendor/openai", SourceURL: "https://platform.openai.com", Quote: "Markdown headings", TextBlob: blob}
	gModel := GuideEntry{Hash: HashBytes([]byte("g-m")), Layer: "model/claude-sonnet-4-5", SourceURL: "https://docs.anthropic.com/4-5", Quote: "Prefer positive phrasing", TextBlob: blob}
	for _, g := range []GuideEntry{gCommon, gVendorA, gVendorO, gModel} {
		if err := st.PutGuideEntry(ctx, g); err != nil {
			t.Fatalf("PutGuideEntry(%s): %v", g.Layer, err)
		}
	}

	commonList, err := st.ListGuideEntries(ctx, "common")
	if err != nil || len(commonList) != 1 || commonList[0].Hash != gCommon.Hash {
		t.Fatalf("ListGuideEntries(common): %+v err=%v", commonList, err)
	}
	vendorAll, err := st.ListGuideEntries(ctx, "vendor/")
	if err != nil || len(vendorAll) != 2 {
		t.Fatalf("ListGuideEntries(vendor/): %+v err=%v", vendorAll, err)
	}
	vendorAnthropic, err := st.ListGuideEntries(ctx, "vendor/anthropic")
	if err != nil || len(vendorAnthropic) != 1 || vendorAnthropic[0].Hash != gVendorA.Hash {
		t.Fatalf("ListGuideEntries(vendor/anthropic): %+v err=%v", vendorAnthropic, err)
	}
	modelList, err := st.ListGuideEntries(ctx, "model/")
	if err != nil || len(modelList) != 1 || modelList[0].Hash != gModel.Hash {
		t.Fatalf("ListGuideEntries(model/): %+v err=%v", modelList, err)
	}
	allGuides, err := st.ListGuideEntries(ctx, "")
	if err != nil || len(allGuides) != 4 {
		t.Fatalf("ListGuideEntries(''): got %d (%v)", len(allGuides), err)
	}

	gs := GuideSet{ID: HashBytes([]byte("gs-sonnet")), TargetModel: "claude-sonnet-4-5", EntryHashes: `["` + gCommon.Hash + `"]`}
	if err := st.PutGuideSet(ctx, gs); err != nil {
		t.Fatal(err)
	}
	gotGS, err := st.GetGuideSet(ctx, gs.ID)
	if err != nil || gotGS.TargetModel != "claude-sonnet-4-5" {
		t.Fatalf("GetGuideSet: %+v err=%v", gotGS, err)
	}

	// Review cache (F-19) — scoped per project!
	v1 := HashBytes([]byte("rev-v1"))
	vFix := HashBytes([]byte("rev-vfix"))
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: v1, Kind: "skill", ManifestBlob: blob})
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: vFix, Kind: "skill", ManifestBlob: blob})
	_ = st.AddProjectPrompt(ctx, proj1.ID, v1)
	_ = st.AddProjectPrompt(ctx, proj1.ID, vFix)
	_ = st.AddProjectPrompt(ctx, proj2.ID, v1)

	revID := NewULID()
	if err := st.SaveReview(ctx, Review{
		ID: revID, ProjectID: proj1.ID, VersionID: v1, GuideSetID: gs.ID,
		Model: "claude-sonnet-4-5", Effort: "medium", LensVersion: "v1",
		OutputBlob: blob, CostUSD: 0.05,
	}, []ReviewFinding{
		{Seq: 1, Range: "L1-L3", Severity: "warning", EntryHash: gCommon.Hash, Message: "Ambiguous instruction", FixVersionID: vFix},
		{Seq: 2, Range: "L9-L9", Severity: "info", EntryHash: "uncited", Message: "General tip"},
	}); err != nil {
		t.Fatalf("SaveReview: %v", err)
	}

	cacheKey := ReviewCacheKey{
		ProjectID: proj1.ID, VersionID: v1, GuideSetID: gs.ID,
		Model: "claude-sonnet-4-5", Effort: "medium", LensVersion: "v1",
	}
	cachedRev, cachedFindings, err := st.FindCachedReview(ctx, cacheKey)
	if err != nil || cachedRev.ID != revID || len(cachedFindings) != 2 || cachedFindings[0].FixVersionID != vFix || cachedFindings[1].FixVersionID != "" {
		t.Fatalf("FindCachedReview hit mismatch: rev=%+v findings=%+v err=%v", cachedRev, cachedFindings, err)
	}
	// Cross-project isolation: proj2 MUST miss cache!
	missKey := cacheKey
	missKey.ProjectID = proj2.ID
	if _, _, err := st.FindCachedReview(ctx, missKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected cache miss for different project, got %v", err)
	}
	revs, err := st.ListProjectReviews(ctx, proj1.ID, v1)
	if err != nil || len(revs) != 1 || revs[0].ID != revID {
		t.Fatalf("ListProjectReviews: %+v err=%v", revs, err)
	}

	// Lenses, Analyses, Claims & Rule Evidence
	if err := st.PutLens(ctx, Lens{Name: "behaviour-diff", Version: "1.0", DefinitionBlob: blob}); err != nil {
		t.Fatal(err)
	}
	lenses, err := st.ListLenses(ctx)
	if err != nil || len(lenses) != 1 {
		t.Fatalf("ListLenses: %+v err=%v", lenses, err)
	}
	gotLens, err := st.GetLens(ctx, "behaviour-diff", "1.0")
	if err != nil || gotLens.DefinitionBlob != blob {
		t.Fatalf("GetLens: %+v err=%v", gotLens, err)
	}
	if _, err := st.GetLens(ctx, "missing", "1.0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for lens, got %v", err)
	}

	chID := HashBytes([]byte(v1 + vFix))
	_ = st.PutChange(ctx, Change{ID: chID, AVersion: v1, BVersion: vFix})
	envID := HashBytes([]byte("env-ana"))
	_ = st.PutEnvironment(ctx, Environment{ID: envID, Runner: "claudecode", RunnerVersion: "2.1", Mode: "harness", AuthMode: "oauth", Model: "claude-sonnet-4-5", OS: "darwin"})
	caseID := HashBytes([]byte("case-ana"))
	_ = st.PutCase(ctx, Case{ID: caseID, Suite: "s", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, proj1.ID)
	exp, _ := st.CreateExperiment(ctx, Experiment{
		ProjectID: proj1.ID, ChangeID: chID, EnvironmentID: envID, CriteriaBlob: blob, RunsPerCase: 1, CostCap: 1.0,
	}, []string{caseID})

	anaID := NewULID()
	claimID := NewULID()
	if err := st.SaveAnalysis(ctx, Analysis{
		ID: anaID, ExperimentID: exp.ID, Lens: "behaviour-diff", LensVersion: "1.0",
		Model: "claude-sonnet-4-5", Effort: "high", InputsHash: blob, OutputBlob: blob, CostUSD: 0.08,
	}, []Claim{{ID: claimID, Text: "Explicit output schema reduces retries", CitedRuns: `["r1"]`}}); err != nil {
		t.Fatalf("SaveAnalysis: %v", err)
	}

	analyses, err := st.ListExperimentAnalyses(ctx, exp.ID)
	if err != nil || len(analyses) != 1 || analyses[0].ID != anaID {
		t.Fatalf("ListExperimentAnalyses: %+v err=%v", analyses, err)
	}
	cws, err := st.GetClaim(ctx, claimID)
	if err != nil || cws.Status != "hypothesis" || len(cws.Events) != 1 || cws.EffectiveClass != ClassShareable {
		t.Fatalf("GetClaim initial: %+v err=%v", cws, err)
	}
	if _, err := st.AppendClaimEvent(ctx, ClaimEvent{
		ClaimID: claimID, Status: "verified", FollowupExperimentID: exp.ID, RuleBlob: blob,
	}); err != nil {
		t.Fatal(err)
	}
	projClaims, err := st.ListProjectClaims(ctx, proj1.ID)
	if err != nil || len(projClaims) != 1 || projClaims[0].Status != "verified" || projClaims[0].FollowupExperimentID != exp.ID || len(projClaims[0].Events) != 2 {
		t.Fatalf("ListProjectClaims after verify: %+v err=%v", projClaims, err)
	}

	// Rule Evidence (002_rule_evidence.sql) + verify BEFORE UPDATE trigger!
	re1, err := st.AppendRuleEvidence(ctx, RuleEvidence{
		PluginID: "linter-py", PluginVersionRef: "1.0.0", RuleID: "ko-clarity/no-hedge",
		ExperimentID: exp.ID, ClaimID: claimID, SupportedArm: "B", Direction: "supports",
	})
	if err != nil {
		t.Fatalf("AppendRuleEvidence #1: %v", err)
	}
	re2, err := st.AppendRuleEvidence(ctx, RuleEvidence{
		PluginID: "linter-py", PluginVersionRef: "1.1.0", RuleID: "ko-clarity/no-hedge",
		ExperimentID: exp.ID, SupportedArm: "A", Direction: "contradicts",
	})
	if err != nil {
		t.Fatalf("AppendRuleEvidence #2: %v", err)
	}
	reList, err := st.ListRuleEvidence(ctx, "linter-py", "ko-clarity/no-hedge")
	if err != nil || len(reList) != 2 || reList[0].ID != re1.ID || reList[1].ID != re2.ID || reList[1].ClaimID != "" {
		t.Fatalf("ListRuleEvidence mismatch: %+v err=%v", reList, err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE rule_evidence SET direction = 'withdrawn' WHERE id = ?`, re1.ID); err == nil {
		t.Fatalf("expected trg_no_update_rule_evidence to forbid UPDATE on rule_evidence")
	}
}

func TestPluginsReleasesSmokeTestsTutorialsAndTableCounts(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	blob, _, _ := st.Blobs().Put([]byte("ext-blob"))
	commitSHA := "0123456789abcdef0123456789abcdef01234567"
	treeHash := HashBytes([]byte("plugin-tree"))

	// Plugins: SavePluginInstall + AppendPluginEvent latest state + ListPluginReviews.
	installID := NewULID()
	if err := st.SavePluginInstall(ctx,
		PluginInstall{
			InstallID: installID, PluginID: "ko-linter", Source: "local://examples/plugins/linter-python",
			CommitSHA: commitSHA, TreeSHA256: treeHash, ManifestBlob: blob,
		},
		PluginReview{
			ScanReportBlob: blob, ChecklistBlob: blob, Verdict: "pass", TrustTier: "reviewed-local",
		},
		PluginEvent{
			Action: "approved", GrantedPermissions: `{"network":false}`, TrustTier: "reviewed-local", Reason: "author_approved",
		},
	); err != nil {
		t.Fatalf("SavePluginInstall: %v", err)
	}

	pState, err := st.GetPluginWithState(ctx, installID)
	if err != nil || pState.Action != "approved" || pState.TrustTier != "reviewed-local" || pState.LatestReview == nil || pState.LatestReview.Verdict != "pass" {
		t.Fatalf("GetPluginWithState initial: %+v err=%v", pState, err)
	}

	// Append lifecycle events -> latest event wins without any UPDATE.
	if _, err := st.AppendPluginEvent(ctx, PluginEvent{
		InstallID: installID, PluginID: "ko-linter", Action: "quarantined",
		GrantedPermissions: `{"network":false}`, TrustTier: "reviewed-local", Reason: "tree_sha256_mismatch",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendPluginEvent(ctx, PluginEvent{
		InstallID: installID, PluginID: "ko-linter", Action: "reenabled",
		GrantedPermissions: `{"network":false}`, TrustTier: "reviewed-local", Reason: "author_verified",
	}); err != nil {
		t.Fatal(err)
	}

	pState2, err := st.GetPluginWithState(ctx, installID)
	if err != nil || pState2.Action != "reenabled" || pState2.Reason != "author_verified" {
		t.Fatalf("GetPluginWithState after transitions: %+v err=%v", pState2, err)
	}
	allPlugins, err := st.ListPluginsWithState(ctx)
	if err != nil || len(allPlugins) != 1 || allPlugins[0].Action != "reenabled" {
		t.Fatalf("ListPluginsWithState: %+v err=%v", allPlugins, err)
	}
	reviews, err := st.ListPluginReviews(ctx, "ko-linter")
	if err != nil || len(reviews) != 1 || reviews[0].TreeSHA256 != treeHash {
		t.Fatalf("ListPluginReviews: %+v err=%v", reviews, err)
	}

	// Releases & DeploymentSmokeTest.
	proj, _ := st.CreateProject(ctx, "rel-proj", ClassShareable)
	vID := HashBytes([]byte("rel-v1"))
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: vID, Kind: "skill", ManifestBlob: blob})
	_ = st.AddProjectPrompt(ctx, proj.ID, vID)

	relID := NewULID()
	if err := st.SaveRelease(ctx, Release{
		ID: relID, ProjectID: proj.ID, VersionID: vID, TargetFormat: "codex-skill",
		RepoURL: "https://github.com/example/skills", GitRef: "refs/tags/v1.0.0", CommitSHA: commitSHA,
		ProvenanceBlob: blob,
	}); err != nil {
		t.Fatalf("SaveRelease: %v", err)
	}
	rels, err := st.ListProjectReleases(ctx, proj.ID)
	if err != nil || len(rels) != 1 || rels[0].TargetFormat != "codex-skill" {
		t.Fatalf("ListProjectReleases: %+v err=%v", rels, err)
	}

	if err := st.SaveDeploymentSmokeTest(ctx, DeploymentSmokeTest{
		ReleaseID: relID, ClientName: "codex", ClientVersion: "0.2.0",
		PriorState: `{"installed":false}`, UndoCommand: "rm -rf ~/.codex/skills/demo",
		Status: "passed", LogBlob: blob,
	}); err != nil {
		t.Fatalf("SaveDeploymentSmokeTest: %v", err)
	}
	smokes, err := st.ListReleaseSmokeTests(ctx, relID)
	if err != nil || len(smokes) != 1 || smokes[0].UndoCommand != "rm -rf ~/.codex/skills/demo" || smokes[0].Status != "passed" {
		t.Fatalf("ListReleaseSmokeTests: %+v err=%v", smokes, err)
	}

	// TutorialProgress.
	envID := HashBytes([]byte("env-tut"))
	_ = st.PutEnvironment(ctx, Environment{ID: envID, Runner: "claudecode", RunnerVersion: "2.1", Mode: "harness", AuthMode: "oauth", Model: "claude-sonnet-4-5", OS: "darwin"})
	tutRunID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "tutorial", ProjectID: proj.ID, VersionID: vID, EnvironmentID: envID, Status: "passed", ContextCaptureStatus: "full"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendTutorialProgress(ctx, TutorialProgress{
		WorkshopID: "ws-basics", StepID: "step-1", VersionID: vID, RunID: tutRunID, Status: "failed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendTutorialProgress(ctx, TutorialProgress{
		WorkshopID: "ws-basics", StepID: "step-1", VersionID: vID, RunID: tutRunID, Status: "passed",
	}); err != nil {
		t.Fatal(err)
	}
	tprog, err := st.ListTutorialProgress(ctx, "ws-basics")
	if err != nil || len(tprog) != 2 || tprog[0].Status != "failed" || tprog[1].Status != "passed" {
		t.Fatalf("ListTutorialProgress: %+v err=%v", tprog, err)
	}

	// ListAllTableCounts verifies all 45 tables (including quoted "case", 002 rule_evidence, 004 phase2b, 005 phase2c, and 006 phase3).
	counts, err := st.ListAllTableCounts(ctx)
	if err != nil {
		t.Fatalf("ListAllTableCounts: %v", err)
	}
	if len(counts) != 45 {
		t.Fatalf("expected 45 tables in ListAllTableCounts, got %d", len(counts))
	}
	if counts["project"] != 1 || counts["plugin"] != 1 || counts["plugin_event"] != 3 || counts["plugin_review"] != 1 || counts["release"] != 1 || counts["deployment_smoke_test"] != 1 || counts["tutorial_progress"] != 2 || counts["case"] != 0 || counts["rule_evidence"] != 0 {
		t.Fatalf("unexpected table counts: %+v", counts)
	}
}

package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	gosync "sync"
	"testing"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// openIsolatedStore creates an independent SQLite + CAS store under t.TempDir() (outside git, N-07)
// so multi-store convergence tests never share SQLite's process-global unnamed in-memory cache.
func openIsolatedStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open(t.TempDir()): %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

type funcRedactor struct {
	fn func(ctx context.Context, contentType string, payload []byte) ([]byte, error)
}

func (f funcRedactor) Redact(ctx context.Context, contentType string, payload []byte) ([]byte, error) {
	return f.fn(ctx, contentType, payload)
}

func TestSyncedTablesMatchSchemaAndTopologicalFKOrder(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	if len(SyncedTables) != 44 {
		t.Fatalf("expected 44 SyncedTables, got %d", len(SyncedTables))
	}
	if IsSyncedTable("audit") {
		t.Fatalf("machine-local audit table MUST NOT be in SyncedTables")
	}

	allTables, err := st.AllTableNames(ctx)
	if err != nil {
		t.Fatalf("AllTableNames: %v", err)
	}
	if len(allTables) != 45 {
		t.Fatalf("expected 45 total SQLite tables, got %d", len(allTables))
	}

	pos := make(map[string]int, len(SyncedTables))
	for i, tbl := range SyncedTables {
		if _, dup := pos[tbl]; dup {
			t.Fatalf("duplicate table %q in SyncedTables", tbl)
		}
		if tbl == "audit" {
			t.Fatalf("audit must never appear in SyncedTables")
		}
		if !IsSyncedTable(tbl) {
			t.Fatalf("SyncedTables entry %q missing from tableSchemas", tbl)
		}
		pos[tbl] = i
	}

	for _, tbl := range allTables {
		if tbl == "audit" {
			continue
		}
		if _, ok := pos[tbl]; !ok {
			t.Fatalf("schema table %q missing from SyncedTables", tbl)
		}
	}

	// Verify exact column parity and strict FK topological order for every synced table.
	for idx, tbl := range SyncedTables {
		sp, err := getTableSpec(tbl)
		if err != nil {
			t.Fatalf("getTableSpec(%s): %v", tbl, err)
		}

		// Column parity against PRAGMA table_info.
		infoRows, err := st.DB().QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, QuoteIdent(tbl)))
		if err != nil {
			t.Fatalf("PRAGMA table_info(%s): %v", tbl, err)
		}
		var dbCols []string
		for infoRows.Next() {
			var cid int
			var name, ctype string
			var notnull int
			var dflt any
			var pk int
			if err := infoRows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				infoRows.Close()
				t.Fatalf("scan table_info(%s): %v", tbl, err)
			}
			dbCols = append(dbCols, name)
		}
		infoRows.Close()

		gotCols := append([]string(nil), sp.Columns...)
		sort.Strings(gotCols)
		wantCols := append([]string(nil), dbCols...)
		sort.Strings(wantCols)
		if strings.Join(gotCols, ",") != strings.Join(wantCols, ",") {
			t.Fatalf("column mismatch on %s:\n  spec: %v\n  db:   %v", tbl, gotCols, wantCols)
		}

		// Foreign key topological order check against PRAGMA foreign_key_list.
		fkRows, err := st.DB().QueryContext(ctx, fmt.Sprintf(`PRAGMA foreign_key_list(%s)`, QuoteIdent(tbl)))
		if err != nil {
			t.Fatalf("PRAGMA foreign_key_list(%s): %v", tbl, err)
		}
		for fkRows.Next() {
			var id, seq int
			var refTable, from, to, onUpdate, onDelete, match string
			if err := fkRows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
				fkRows.Close()
				t.Fatalf("scan foreign_key_list(%s): %v", tbl, err)
			}
			refIdx, ok := pos[refTable]
			if !ok {
				fkRows.Close()
				t.Fatalf("table %q references unsynced table %q", tbl, refTable)
			}
			if refIdx >= idx {
				fkRows.Close()
				t.Fatalf("FK topological violation: %q (idx %d) references %q (idx %d)", tbl, idx, refTable, refIdx)
			}
		}
		fkRows.Close()
	}
}

func TestRT12_CloudSyncRLSRefusal(t *testing.T) {
	ctx := context.Background()

	seedShareable := func(t *testing.T) *store.Store {
		t.Helper()
		st, err := store.OpenMemory(t.TempDir())
		if err != nil {
			t.Fatalf("OpenMemory: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })

		proj, err := st.CreateProject(ctx, "public-prompts", store.ClassShareable)
		if err != nil {
			t.Fatal(err)
		}
		blobHash, _, err := st.Blobs().Put([]byte("public prompt content\n"))
		if err != nil {
			t.Fatal(err)
		}
		verID := store.HashBytes([]byte("ver-1"))
		if err := st.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "file", ManifestBlob: blobHash}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddProjectPrompt(ctx, proj.ID, verID); err != nil {
			t.Fatal(err)
		}
		return st
	}

	assertRefused := func(t *testing.T, st *store.Store, remote *MemoryRemoteDB, objects *MemoryObjectStore, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("expected ErrRLSDisabled, got nil")
		}
		if !errors.Is(err, ErrRLSDisabled) {
			t.Fatalf("expected errors.Is(err, ErrRLSDisabled), got %v", err)
		}
		if !errors.Is(err, egress.ErrEgressDenied) {
			t.Fatalf("expected errors.Is(err, egress.ErrEgressDenied), got %v", err)
		}
		if remote.InsertCalls() != 0 || remote.TotalRows() != 0 {
			t.Fatalf("expected 0 rows sent on RLS refusal, got calls=%d rows=%d", remote.InsertCalls(), remote.TotalRows())
		}
		if objects.PutCalls() != 0 || objects.Count() != 0 {
			t.Fatalf("expected 0 blobs sent on RLS refusal, got calls=%d blobs=%d", objects.PutCalls(), objects.Count())
		}

		audits, qErr := st.QueryAudit(ctx, 50)
		if qErr != nil {
			t.Fatalf("QueryAudit: %v", qErr)
		}
		foundDeny := false
		for _, a := range audits {
			if a.Action == "egress.sync" && a.Destination == "cloud" && strings.HasPrefix(a.Outcome, "deny:") {
				foundDeny = true
				break
			}
		}
		if !foundDeny {
			t.Fatalf("expected machine-local audit deny entry for cloud sync RLS refusal; got %+v", audits)
		}
	}

	t.Run("rls_disabled_on_rule_evidence", func(t *testing.T) {
		st := seedShareable(t)
		gate := egress.NewGate(st, nil, nil)
		remote := NewMemoryRemoteDB()
		remote.SetTableRLS("rule_evidence", false, false)
		objects := NewMemoryObjectStore()

		report, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		if report.RLSVerified {
			t.Fatalf("expected RLSVerified=false")
		}
		assertRefused(t, st, remote, objects, err)
	})

	t.Run("rls_disabled_on_run_context_turn", func(t *testing.T) {
		st := seedShareable(t)
		gate := egress.NewGate(st, nil, nil)
		remote := NewMemoryRemoteDB()
		remote.SetTableRLS("run_context_turn", false, false)
		objects := NewMemoryObjectStore()

		_, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		assertRefused(t, st, remote, objects, err)
	})

	t.Run("missing_table_in_pg_class_metadata", func(t *testing.T) {
		st := seedShareable(t)
		gate := egress.NewGate(st, nil, nil)
		remote := NewMemoryRemoteDB()
		remote.DeleteTableRLS("verdict")
		objects := NewMemoryObjectStore()

		_, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		assertRefused(t, st, remote, objects, err)
	})

	t.Run("role_bypass_rls_refused_M06", func(t *testing.T) {
		st := seedShareable(t)
		gate := egress.NewGate(st, nil, nil)
		remote := NewMemoryRemoteDB()
		remote.SetRoleBypassRLS(true)
		objects := NewMemoryObjectStore()

		_, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		assertRefused(t, st, remote, objects, err)
	})

	t.Run("inspect_error_fails_closed", func(t *testing.T) {
		st := seedShareable(t)
		gate := egress.NewGate(st, nil, nil)
		remote := NewMemoryRemoteDB()
		remote.SetInspectError(errors.New("pg_class query timeout"))
		objects := NewMemoryObjectStore()

		_, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		assertRefused(t, st, remote, objects, err)
	})
}

func TestTwoStoreConvergenceAndLocalOnlyExclusion(t *testing.T) {
	ctx := context.Background()

	storeA := openIsolatedStore(t)
	storeB := openIsolatedStore(t)

	// --- Populate Store A with shareable data across schema groups ---
	pShare, err := storeA.CreateProject(ctx, "open-prompt-lab", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}

	// Shareable nested prompt file blobs + manifest blobs (vA and vB).
	fileABytes := []byte("# Prompt v1\nBe concise and accurate.\n")
	fileAHash, _, err := storeA.Blobs().Put(fileABytes)
	if err != nil {
		t.Fatal(err)
	}
	manifestABytes, _ := json.Marshal([]map[string]any{{"path": "SKILL.md", "mode": "0644", "blobHash": fileAHash, "sizeBytes": len(fileABytes)}})
	manifestAHash, _, err := storeA.Blobs().Put(manifestABytes)
	if err != nil {
		t.Fatal(err)
	}

	fileBBytes := []byte("# Prompt v2\nBe concise, cite sources, and verify edge cases.\n")
	fileBHash, _, err := storeA.Blobs().Put(fileBBytes)
	if err != nil {
		t.Fatal(err)
	}
	manifestBBytes, _ := json.Marshal([]map[string]any{{"path": "SKILL.md", "mode": "0644", "blobHash": fileBHash, "sizeBytes": len(fileBBytes)}})
	manifestBHash, _, err := storeA.Blobs().Put(manifestBBytes)
	if err != nil {
		t.Fatal(err)
	}

	vA := store.HashBytes(manifestABytes)
	vB := store.HashBytes(manifestBBytes)
	_ = storeA.PutPromptVersion(ctx, store.PromptVersion{ID: vA, Kind: "skill", ManifestBlob: manifestAHash})
	_ = storeA.PutPromptVersion(ctx, store.PromptVersion{ID: vB, Kind: "skill", ManifestBlob: manifestBHash})
	_ = storeA.AddProjectPrompt(ctx, pShare.ID, vA)
	_ = storeA.AddProjectPrompt(ctx, pShare.ID, vB)
	_, _ = storeA.AppendVersionLineage(ctx, store.VersionLineage{ProjectID: pShare.ID, VersionID: vA, Label: "v1", OriginKind: "import"})
	_, _ = storeA.AppendVersionLineage(ctx, store.VersionLineage{ProjectID: pShare.ID, VersionID: vB, ParentVersionID: vA, Label: "v2", OriginKind: "edit"})

	// Shareable change + change_unit + sentence.
	sentText := []byte("Be concise, cite sources, and verify edge cases.")
	sentBlob, _, _ := storeA.Blobs().Put(sentText)
	sentHash := store.HashBytes(sentText)
	chID := store.HashBytes([]byte(vA + vB))
	if err := storeA.SaveChangeWithUnits(ctx,
		store.Change{ID: chID, AVersion: vA, BVersion: vB},
		[]store.ChangeUnit{{ChangeID: chID, Seq: 1, Kind: "modify", Scope: "sentence", File: "SKILL.md", ATextHash: sentHash, BTextHash: sentHash}},
		[]store.Sentence{{TextHash: sentHash, TextBlob: sentBlob, Lang: "en"}},
	); err != nil {
		t.Fatalf("SaveChangeWithUnits: %v", err)
	}

	// Shareable scenario, case, environment, experiment, run, verdict, vote, analysis, claim, rule_evidence.
	shareCaseBlob, _, _ := storeA.Blobs().Put([]byte(`{"message":"summarize PR"}`))
	shareInputsBlob, _, _ := storeA.Blobs().Put([]byte(`{}`))
	shareGradersBlob, _, _ := storeA.Blobs().Put([]byte(`[{"id":"g1","kind":"regex"}]`))
	shareCriteriaBlob, _, _ := storeA.Blobs().Put([]byte(`{"adoption":"9-4"}`))
	shareReplyBlob, _, _ := storeA.Blobs().Put([]byte(`Concise summary with citation [1].`))
	shareMsgBlob, _, _ := storeA.Blobs().Put([]byte(`[{"role":"user","content":"summarize PR"}]`))

	scShareID := store.HashBytes([]byte("share-scenario"))
	if err := storeA.PutScenario(ctx, store.Scenario{ID: scShareID, Name: "multi-turn-demo", TurnsBlob: shareMsgBlob, InputsManifest: shareInputsBlob}, pShare.ID); err != nil {
		t.Fatal(err)
	}
	caseShareID := store.HashBytes([]byte("share-case"))
	if err := storeA.PutCase(ctx, store.Case{ID: caseShareID, Suite: "core", MessageBlob: shareCaseBlob, InputsManifest: shareInputsBlob, GradersBlob: shareGradersBlob}, pShare.ID); err != nil {
		t.Fatal(err)
	}
	envShareID := store.HashBytes([]byte("share-env"))
	if err := storeA.PutEnvironment(ctx, store.Environment{ID: envShareID, Runner: "claude-api", RunnerVersion: "1.0", Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-6", OS: "darwin"}); err != nil {
		t.Fatal(err)
	}

	expShare, err := storeA.CreateExperiment(ctx, store.Experiment{
		ProjectID:     pShare.ID,
		ChangeID:      chID,
		EnvironmentID: envShareID,
		CriteriaBlob:  shareCriteriaBlob,
		RunsPerCase:   1,
		CostCap:       5.0,
	}, []string{caseShareID})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = storeA.AppendExperimentEvent(ctx, store.ExperimentEvent{ExperimentID: expShare.ID, Status: "running", Reason: "start"})

	runShareID, err := storeA.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind:              "experiment",
			ExperimentID:         expShare.ID,
			CaseID:               caseShareID,
			Arm:                  "B",
			Repeat:               1,
			Slot:                 0,
			Order:                1,
			Status:               "passed",
			ContextCaptureStatus: "full",
			SystemPromptHash:     fileBHash,
			AnsweredModels:       `["claude-sonnet-4-6"]`,
			CostUSD:              0.02,
		},
		Artifacts:       []store.RunArtifact{{Kind: "reply", Path: "", Blob: shareReplyBlob}},
		ContextTurns:    []store.RunContextTurn{{TurnSeq: 1, SystemPromptHash: fileBHash, MessagesBlob: shareMsgBlob, SegmentsJSON: `{"author_prompt":120}`, TokensIn: 200, TokensOut: 50}},
		TraceSteps:      []store.TraceStep{{StepSeq: 1, TurnSeq: 1, Kind: "final_answer", Title: "Reply", Summary: "Answered"}},
		BehaviourEvents: []store.BehaviourEvent{{Seq: 1, Kind: "skill_load", Subject: "SKILL.md"}},
		GraderResults:   []store.GraderResult{{GraderID: "g1", Result: "pass", Reason: "matched"}},
	})
	if err != nil {
		t.Fatalf("CommitRunAtomic shareable: %v", err)
	}
	_, _ = storeA.AppendExperimentEvent(ctx, store.ExperimentEvent{ExperimentID: expShare.ID, Status: "completed", Reason: "done"})
	if err := storeA.AppendVerdict(ctx, store.Verdict{ExperimentID: expShare.ID, CaseID: caseShareID, GraderID: "", KA: 0, NA: 1, KB: 1, NB: 1, Result: "B_adopted", FisherP: 0.04}); err != nil {
		t.Fatal(err)
	}
	_, _ = storeA.AppendVote(ctx, store.Vote{ExperimentID: expShare.ID, CaseID: caseShareID, Pair: "p1", ShownFirst: "A", Choice: "B", Voter: "author"})

	lensBlob, _, _ := storeA.Blobs().Put([]byte(`{"lens":"clarity"}`))
	_ = storeA.PutLens(ctx, store.Lens{Name: "clarity", Version: "1.0", DefinitionBlob: lensBlob})
	anaID := store.NewULID()
	claimID := store.NewULID()
	anaOutBlob, _, _ := storeA.Blobs().Put([]byte(`{"summary":"citations helped"}`))
	if err := storeA.SaveAnalysis(ctx,
		store.Analysis{ID: anaID, ExperimentID: expShare.ID, Lens: "clarity", LensVersion: "1.0", Model: "claude-sonnet-4-6", InputsHash: shareInputsBlob, OutputBlob: anaOutBlob},
		[]store.Claim{{ID: claimID, AnalysisID: anaID, Text: "Explicit citation instructions improved quality", CitedRuns: `["` + runShareID + `"]`}},
	); err != nil {
		t.Fatal(err)
	}
	reEv, err := storeA.AppendRuleEvidence(ctx, store.RuleEvidence{
		PluginID:         "core-linter",
		PluginVersionRef: "v1.0.0",
		RuleID:           "clarity/cite-sources",
		ExperimentID:     expShare.ID,
		ClaimID:          claimID,
		SupportedArm:     "B",
		Direction:        "supports",
	})
	if err != nil {
		t.Fatal(err)
	}

	// --- Populate Store A with local-only data that MUST NEVER leave the machine ---
	pLocal, err := storeA.CreateProject(ctx, "top-secret-hr-payroll", store.ClassLocalOnly)
	if err != nil {
		t.Fatal(err)
	}
	secretFileBytes := []byte("CONFIDENTIAL PAYROLL FORMULA DO NOT SYNC\n")
	secretFileHash, _, _ := storeA.Blobs().Put(secretFileBytes)
	secretManifestBytes, _ := json.Marshal([]map[string]any{{"path": "HR.md", "mode": "0644", "blobHash": secretFileHash}})
	secretManifestHash, _, _ := storeA.Blobs().Put(secretManifestBytes)

	vLocal := store.HashBytes(secretManifestBytes)
	_ = storeA.PutPromptVersion(ctx, store.PromptVersion{ID: vLocal, Kind: "file", ManifestBlob: secretManifestHash})
	_ = storeA.AddProjectPrompt(ctx, pLocal.ID, vLocal)

	// Shared version linked to BOTH shareable AND local-only projects -> D-10f elevates to local-only!
	elevatedBytes := []byte("SHARED VERSION ELEVATED TO LOCAL-ONLY")
	elevatedBlobHash, _, _ := storeA.Blobs().Put(elevatedBytes)
	vElevated := store.HashBytes(elevatedBytes)
	_ = storeA.PutPromptVersion(ctx, store.PromptVersion{ID: vElevated, Kind: "file", ManifestBlob: elevatedBlobHash})
	_ = storeA.AddProjectPrompt(ctx, pShare.ID, vElevated)
	_ = storeA.AddProjectPrompt(ctx, pLocal.ID, vElevated)

	localCaseBlob, _, _ := storeA.Blobs().Put([]byte("secret salary case"))
	localCaseID := store.HashBytes([]byte("local-case"))
	_ = storeA.PutCase(ctx, store.Case{ID: localCaseID, Suite: "hr", MessageBlob: localCaseBlob, InputsManifest: shareInputsBlob, GradersBlob: shareGradersBlob}, pLocal.ID)
	localEnvID := store.HashBytes([]byte("local-only-env"))
	_ = storeA.PutEnvironment(ctx, store.Environment{ID: localEnvID, Runner: "ollama", RunnerVersion: "0.5", Mode: "controlled", AuthMode: "local", Model: "llama3.2", OS: "darwin"})
	localChID := store.HashBytes([]byte(vLocal + vLocal))
	_ = storeA.PutChange(ctx, store.Change{ID: localChID, AVersion: vLocal, BVersion: vLocal})
	expLocal, err := storeA.CreateExperiment(ctx, store.Experiment{
		ProjectID:     pLocal.ID,
		ChangeID:      localChID,
		EnvironmentID: localEnvID,
		CriteriaBlob:  shareCriteriaBlob,
		RunsPerCase:   1,
		CostCap:       0,
	}, []string{localCaseID})
	if err != nil {
		t.Fatal(err)
	}
	localReplyBlob, _, _ := storeA.Blobs().Put([]byte("SECRET PAYROLL ANSWER"))
	_, err = storeA.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind:              "experiment",
			ExperimentID:         expLocal.ID,
			CaseID:               localCaseID,
			Arm:                  "A",
			Repeat:               1,
			Order:                1,
			Status:               "passed",
			ContextCaptureStatus: "full",
		},
		Artifacts: []store.RunArtifact{{Kind: "reply", Path: "", Blob: localReplyBlob}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Machine-local audit entry in Store A (MUST NEVER sync).
	_, _ = storeA.AppendAudit(ctx, store.AuditEntry{
		Actor:       "author",
		Action:      "local.secret.event",
		Target:      pLocal.ID,
		Destination: "local",
		DataClass:   "local-only",
		Outcome:     "allow",
	})

	// --- Sync Store A -> Cloud -> Store B ---
	cloudDB := NewMemoryRemoteDB()
	cloudObjects := NewMemoryObjectStore()
	gateA := egress.NewGate(storeA, nil, nil)
	gateB := egress.NewGate(storeB, nil, nil)

	repA, err := RunSync(ctx, SyncRequest{Store: storeA, Gate: gateA, Remote: cloudDB, Objects: cloudObjects})
	if err != nil {
		t.Fatalf("RunSync A -> Cloud failed: %v", err)
	}
	if !repA.RLSVerified || repA.TablesChecked != 44 {
		t.Fatalf("unexpected RLS report: %+v", repA)
	}
	if repA.SkippedLocalOnly == 0 {
		t.Fatalf("expected SkippedLocalOnly > 0, got 0")
	}
	if repA.RowsPushed == 0 || repA.BlobsPushed == 0 {
		t.Fatalf("expected shareable rows and blobs pushed, got %+v", repA)
	}

	// Assert ZERO local-only rows or blobs exist in Cloud!
	for _, projRow := range cloudDB.GetRows("project") {
		if rowString(projRow, "id") == pLocal.ID || rowString(projRow, "data_class") == "local-only" {
			t.Fatalf("local-only project leaked into Cloud DB: %+v", projRow)
		}
	}
	for _, verRow := range cloudDB.GetRows("prompt_version") {
		vid := rowString(verRow, "id")
		if vid == vLocal || vid == vElevated {
			t.Fatalf("local-only or elevated prompt_version %s leaked into Cloud DB", vid)
		}
	}
	for _, envRow := range cloudDB.GetRows("environment") {
		if rowString(envRow, "id") == localEnvID {
			t.Fatalf("local-only-exclusive environment leaked into Cloud DB")
		}
	}
	if cloudDB.RowCount("audit") != 0 {
		t.Fatalf("audit rows must never enter Cloud DB")
	}
	for _, secretHash := range []string{secretFileHash, secretManifestHash, elevatedBlobHash, localCaseBlob, localReplyBlob} {
		key, _ := ShareableBlobKey(secretHash)
		if has, _ := cloudObjects.HasBlob(ctx, key); has {
			t.Fatalf("local-only blob %s leaked into Cloud ObjectStore", key)
		}
		rKey, _ := RedactedBlobKey(secretHash)
		if has, _ := cloudObjects.HasBlob(ctx, rKey); has {
			t.Fatalf("local-only blob %s leaked into Cloud ObjectStore under redacted/", rKey)
		}
	}

	// Sync Cloud -> Store B.
	repB, err := RunSync(ctx, SyncRequest{Store: storeB, Gate: gateB, Remote: cloudDB, Objects: cloudObjects})
	if err != nil {
		t.Fatalf("RunSync Cloud -> B failed: %v", err)
	}
	if repB.RowsPulled != repA.RowsPushed {
		t.Fatalf("expected Store B to pull exact shareable rows pushed by A: pulled=%d pushed=%d (pushedBy=%v pulledBy=%v)",
			repB.RowsPulled, repA.RowsPushed, repA.PushedByTable, repB.PulledByTable)
	}
	if repB.BlobsPulled != repA.BlobsPushed {
		t.Fatalf("expected Store B to pull exact shareable blobs pushed by A: pulled=%d pushed=%d", repB.BlobsPulled, repA.BlobsPushed)
	}

	// Verify Store B contains ALL shareable projects, versions, experiments, runs, verdicts, rule_evidence, and blobs!
	projsB, err := storeB.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projsB) != 1 || projsB[0].ID != pShare.ID || projsB[0].Name != pShare.Name {
		t.Fatalf("expected only shareable project in Store B, got %+v", projsB)
	}
	if _, err := storeB.GetProject(ctx, pLocal.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected local-only project absent in Store B, got err=%v", err)
	}
	if _, err := storeB.GetPromptVersion(ctx, vLocal); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected local-only version absent in Store B, got err=%v", err)
	}
	if _, err := storeB.GetPromptVersion(ctx, vElevated); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected D-10f elevated version absent in Store B, got err=%v", err)
	}

	// Verify nested prompt file blobs and run reply blob arrived byte-for-byte in Store B.
	gotFileA, err := storeB.Blobs().Get(fileAHash)
	if err != nil || string(gotFileA) != string(fileABytes) {
		t.Fatalf("Store B missing/mismatched fileA blob: %q err=%v", gotFileA, err)
	}
	gotFileB, err := storeB.Blobs().Get(fileBHash)
	if err != nil || string(gotFileB) != string(fileBBytes) {
		t.Fatalf("Store B missing/mismatched fileB blob: %q err=%v", gotFileB, err)
	}
	gotReply, err := storeB.Blobs().Get(shareReplyBlob)
	if err != nil || string(gotReply) != "Concise summary with citation [1]." {
		t.Fatalf("Store B missing/mismatched reply blob: %q err=%v", gotReply, err)
	}
	if storeB.Blobs().Exists(secretFileHash) || storeB.Blobs().Exists(localReplyBlob) {
		t.Fatalf("local-only blobs must not exist in Store B")
	}

	// Verify RunBundle, Verdicts, and RuleEvidence converged cleanly in Store B.
	bundleB, err := storeB.GetRun(ctx, runShareID)
	if err != nil {
		t.Fatalf("Store B GetRun: %v", err)
	}
	if len(bundleB.Artifacts) != 1 || len(bundleB.ContextTurns) != 1 || len(bundleB.TraceSteps) != 1 || len(bundleB.GraderResults) != 1 {
		t.Fatalf("Store B RunBundle incomplete: %+v", bundleB)
	}
	verdictsB, err := storeB.ListExperimentVerdicts(ctx, expShare.ID)
	if err != nil || len(verdictsB) != 1 || verdictsB[0].Result != "B_adopted" {
		t.Fatalf("Store B verdicts mismatch: %+v err=%v", verdictsB, err)
	}
	evB, err := storeB.GetRuleEvidence(ctx, reEv.ID)
	if err != nil || evB.RuleID != "clarity/cite-sources" {
		t.Fatalf("Store B rule_evidence mismatch: %+v err=%v", evB, err)
	}

	// Verify Store A's machine-local audit row was NOT synced to Store B.
	auditsB, err := storeB.QueryAudit(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range auditsB {
		if a.Action == "local.secret.event" {
			t.Fatalf("machine-local audit entry leaked from Store A to Store B")
		}
	}

	// Verify idempotency on second sync pass (0 new rows/blobs pushed or pulled).
	repA2, err := RunSync(ctx, SyncRequest{Store: storeA, Gate: gateA, Remote: cloudDB, Objects: cloudObjects})
	if err != nil {
		t.Fatalf("second sync A failed: %v", err)
	}
	if repA2.RowsPushed != 0 || repA2.BlobsPushed != 0 || repA2.RowsPulled != 0 || repA2.BlobsPulled != 0 {
		t.Fatalf("expected idempotent no-op on second sync A, got %+v", repA2)
	}
	repB2, err := RunSync(ctx, SyncRequest{Store: storeB, Gate: gateB, Remote: cloudDB, Objects: cloudObjects})
	if err != nil {
		t.Fatalf("second sync B failed: %v", err)
	}
	if repB2.RowsPushed != 0 || repB2.BlobsPushed != 0 || repB2.RowsPulled != 0 || repB2.BlobsPulled != 0 {
		t.Fatalf("expected idempotent no-op on second sync B, got %+v", repB2)
	}
}

func TestRedactedSyncFailClosedAndPublishOnly(t *testing.T) {
	ctx := context.Background()

	seedRedacted := func(t *testing.T) (*store.Store, store.Project, string, string, string, []byte, []byte) {
		t.Helper()
		st := openIsolatedStore(t)

		proj, err := st.CreateProject(ctx, "Customer Support for alice@acme.com", store.ClassRedacted)
		if err != nil {
			t.Fatal(err)
		}
		rawChild := []byte("Escalate billing issues for alice@acme.com (phone 555-0199) to tier 2.\n")
		childHash, _, err := st.Blobs().Put(rawChild)
		if err != nil {
			t.Fatal(err)
		}
		rawManifest, _ := json.Marshal([]map[string]any{
			{"path": "SKILL.md", "mode": "0644", "blobHash": childHash, "sizeBytes": len(rawChild)},
		})
		manifestHash, _, err := st.Blobs().Put(rawManifest)
		if err != nil {
			t.Fatal(err)
		}
		verID := store.HashBytes(rawManifest)
		if err := st.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "skill", ManifestBlob: manifestHash}); err != nil {
			t.Fatal(err)
		}
		if err := st.AddProjectPrompt(ctx, proj.ID, verID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.AppendVersionLineage(ctx, store.VersionLineage{
			ProjectID:  proj.ID,
			VersionID:  verID,
			Label:      "v1-alice@acme.com",
			OriginKind: "import",
		}); err != nil {
			t.Fatal(err)
		}
		return st, proj, verID, manifestHash, childHash, rawManifest, rawChild
	}

	t.Run("without_redactor_fails_closed_zero_bytes_uploaded", func(t *testing.T) {
		st, _, _, _, _, _, _ := seedRedacted(t)
		gate := egress.NewGate(st, nil, nil) // Redactor == nil!
		remote := NewMemoryRemoteDB()
		objects := NewMemoryObjectStore()

		_, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		if !errors.Is(err, ErrRedactionFailed) || !errors.Is(err, egress.ErrRedactionFailed) {
			t.Fatalf("expected ErrRedactionFailed, got %v", err)
		}
		if remote.TotalRows() != 0 || remote.InsertCalls() != 0 {
			t.Fatalf("expected 0 rows pushed without redactor, got rows=%d calls=%d", remote.TotalRows(), remote.InsertCalls())
		}
		if objects.Count() != 0 || objects.PutCalls() != 0 {
			t.Fatalf("expected 0 blobs uploaded without redactor, got blobs=%d calls=%d", objects.Count(), objects.PutCalls())
		}

		audits, _ := st.QueryAudit(ctx, 50)
		found := false
		for _, a := range audits {
			if strings.Contains(a.Outcome, egress.CodeRedactionFailed) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected audit row with %s, got %+v", egress.CodeRedactionFailed, audits)
		}
	})

	t.Run("redactor_error_fails_closed_zero_bytes_uploaded", func(t *testing.T) {
		st, _, _, _, _, _, _ := seedRedacted(t)
		failingRedactor := funcRedactor{fn: func(_ context.Context, _ string, _ []byte) ([]byte, error) {
			return nil, errors.New("unsupported content type")
		}}
		gate := egress.NewGate(st, failingRedactor, nil)
		remote := NewMemoryRemoteDB()
		objects := NewMemoryObjectStore()

		_, err := RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
		if !errors.Is(err, ErrRedactionFailed) {
			t.Fatalf("expected ErrRedactionFailed when redactor errors, got %v", err)
		}
		if remote.TotalRows() != 0 || objects.Count() != 0 {
			t.Fatalf("expected 0 rows and 0 blobs uploaded on redactor error; got rows=%d blobs=%d", remote.TotalRows(), objects.Count())
		}
	})

	t.Run("working_redactor_uploads_publish_only_under_redacted_prefix_local_untouched", func(t *testing.T) {
		stA, proj, verID, origManifestHash, origChildHash, origManifestBytes, origChildBytes := seedRedacted(t)

		piiRedactor := funcRedactor{fn: func(_ context.Context, _ string, payload []byte) ([]byte, error) {
			s := string(payload)
			s = strings.ReplaceAll(s, "alice@acme.com", "[REDACTED_EMAIL]")
			s = strings.ReplaceAll(s, "555-0199", "[REDACTED_PHONE]")
			return []byte(s), nil
		}}
		gateA := egress.NewGate(stA, piiRedactor, nil)
		remote := NewMemoryRemoteDB()
		objects := NewMemoryObjectStore()

		repA, err := RunSync(ctx, SyncRequest{Store: stA, Gate: gateA, Remote: remote, Objects: objects})
		if err != nil {
			t.Fatalf("RunSync redacted failed: %v", err)
		}
		if repA.RedactedRowsPushed != 4 { // project, prompt_version, project_prompt, version_lineage
			t.Fatalf("expected 4 redacted rows pushed, got %+v", repA)
		}
		if repA.RedactedBlobsPushed != 2 { // child file blob + remapped manifest blob
			t.Fatalf("expected 2 redacted blobs pushed, got %+v", repA)
		}
		if repA.BlobsPushed != 0 || repA.RowsPushed != 0 {
			t.Fatalf("expected 0 shareable rows/blobs pushed, got %+v", repA)
		}

		// Verify ALL cloud objects are strictly under redacted/<sha256>, ZERO under blobs/, ZERO raw PII!
		keys := objects.Keys()
		if len(keys) != 2 {
			t.Fatalf("expected exactly 2 cloud blobs, got %v", keys)
		}
		for _, k := range keys {
			if !strings.HasPrefix(k, "redacted/") {
				t.Fatalf("expected redacted/ key prefix, got %q", k)
			}
			hashPart := strings.TrimPrefix(k, "redacted/")
			raw, err := objects.GetBlob(ctx, k)
			if err != nil {
				t.Fatalf("GetBlob(%s): %v", k, err)
			}
			if store.HashBytes(raw) != hashPart {
				t.Fatalf("redacted key hash mismatch for %s", k)
			}
			if strings.Contains(string(raw), "alice@acme.com") || strings.Contains(string(raw), "555-0199") {
				t.Fatalf("raw PII leaked into cloud blob %s: %s", k, string(raw))
			}
		}

		// Verify cloud DB rows carry redacted text and remapped manifest hash, NEVER raw PII.
		cloudProj := remote.GetRows("project")[0]
		if strings.Contains(rowString(cloudProj, "name"), "alice@acme.com") {
			t.Fatalf("raw PII leaked into cloud project.name: %+v", cloudProj)
		}
		if rowString(cloudProj, "name") != "Customer Support for [REDACTED_EMAIL]" {
			t.Fatalf("unexpected redacted project.name: %q", rowString(cloudProj, "name"))
		}
		cloudVer := remote.GetRows("prompt_version")[0]
		cloudManifestHash := rowString(cloudVer, "manifest_blob")
		if cloudManifestHash == origManifestHash {
			t.Fatalf("expected remapped redacted manifest_blob hash in cloud, still got original %s", origManifestHash)
		}
		if has, _ := objects.HasBlob(ctx, "redacted/"+cloudManifestHash); !has {
			t.Fatalf("expected remapped manifest blob redacted/%s in ObjectStore", cloudManifestHash)
		}

		// Verify LOCAL Store A was NEVER mutated (N-04, ADR-003): original hashes and unredacted bytes intact!
		localProj, err := stA.GetProject(ctx, proj.ID)
		if err != nil || localProj.Name != "Customer Support for alice@acme.com" {
			t.Fatalf("local project mutated: %+v err=%v", localProj, err)
		}
		localVer, err := stA.GetPromptVersion(ctx, verID)
		if err != nil || localVer.ManifestBlob != origManifestHash {
			t.Fatalf("local prompt_version manifest_blob mutated: got %s want %s err=%v", localVer.ManifestBlob, origManifestHash, err)
		}
		gotLocalChild, err := stA.Blobs().Get(origChildHash)
		if err != nil || string(gotLocalChild) != string(origChildBytes) {
			t.Fatalf("local unredacted child blob mutated: %q err=%v", gotLocalChild, err)
		}
		gotLocalManifest, err := stA.Blobs().Get(origManifestHash)
		if err != nil || string(gotLocalManifest) != string(origManifestBytes) {
			t.Fatalf("local unredacted manifest blob mutated: %q err=%v", gotLocalManifest, err)
		}

		// Verify Store B pulling from Cloud SKIPS publish-only redacted snapshots (ADR-003).
		stB := openIsolatedStore(t)
		gateB := egress.NewGate(stB, piiRedactor, nil)

		repB, err := RunSync(ctx, SyncRequest{Store: stB, Gate: gateB, Remote: remote, Objects: objects})
		if err != nil {
			t.Fatalf("RunSync B failed: %v", err)
		}
		if repB.RowsPulled != 0 || repB.BlobsPulled != 0 {
			t.Fatalf("expected Store B to skip publish-only redacted rows/blobs on pull, got %+v", repB)
		}
		if repB.SkippedRedactedPull == 0 {
			t.Fatalf("expected SkippedRedactedPull > 0, got 0")
		}
		projsB, _ := stB.ListProjects(ctx)
		if len(projsB) != 0 {
			t.Fatalf("expected 0 projects pulled into Store B from redacted cloud snapshot, got %+v", projsB)
		}
	})
}

func TestPullBlobCorruptionDetection(t *testing.T) {
	ctx := context.Background()
	stA := openIsolatedStore(t)
	stB := openIsolatedStore(t)

	proj, _ := stA.CreateProject(ctx, "integrity-check", store.ClassShareable)
	origBytes := []byte("verified prompt content")
	blobHash, _, _ := stA.Blobs().Put(origBytes)
	verID := store.HashBytes(origBytes)
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "file", ManifestBlob: blobHash})
	_ = stA.AddProjectPrompt(ctx, proj.ID, verID)

	remote := NewMemoryRemoteDB()
	objects := NewMemoryObjectStore()
	gateA := egress.NewGate(stA, nil, nil)
	gateB := egress.NewGate(stB, nil, nil)

	if _, err := RunSync(ctx, SyncRequest{Store: stA, Gate: gateA, Remote: remote, Objects: objects}); err != nil {
		t.Fatalf("push A failed: %v", err)
	}

	// Tamper remote blob payload so its SHA-256 no longer matches blobHash.
	objKey, _ := ShareableBlobKey(blobHash)
	objects.SetRawForTest(objKey, []byte("TAMPERED MALICIOUS CONTENT"))

	_, err := RunSync(ctx, SyncRequest{Store: stB, Gate: gateB, Remote: remote, Objects: objects})
	if !errors.Is(err, store.ErrBlobCorrupted) {
		t.Fatalf("expected store.ErrBlobCorrupted on tampered pulled blob, got %v", err)
	}
	if stB.Blobs().Exists(blobHash) {
		t.Fatalf("tampered blob must not be persisted into Store B")
	}
}

func TestShareableSecretScanBlocksLiveCredential(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, _ := st.CreateProject(ctx, "oops-key", store.ClassShareable)
	// Synthetic Anthropic key format matching INF-15 secret scanner (never a real key).
	badBlob := []byte("ANTHROPIC_API_KEY=" + "sk-ant-api" + "03-FAKEKEY1234567890ABCDEFGH")
	blobHash, _, _ := st.Blobs().Put(badBlob)
	verID := store.HashBytes(badBlob)
	_ = st.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "file", ManifestBlob: blobHash})
	_ = st.AddProjectPrompt(ctx, proj.ID, verID)

	gate := egress.NewGate(st, nil, nil)
	remote := NewMemoryRemoteDB()
	objects := NewMemoryObjectStore()

	_, err = RunSync(ctx, SyncRequest{Store: st, Gate: gate, Remote: remote, Objects: objects})
	if !errors.Is(err, egress.ErrSecretDetected) {
		t.Fatalf("expected egress.ErrSecretDetected (INF-15), got %v", err)
	}
	if objects.Count() != 0 {
		t.Fatalf("secret-bearing blob must not be uploaded to cloud ObjectStore")
	}
}

func TestHTTPObjectStoreSigV4EgressAndRedirectRefusal(t *testing.T) {
	ctx := context.Background()

	var mu gosync.Mutex
	s3Data := make(map[string][]byte)
	var sawAuthHeaders []string
	var sawContentHashes []string

	s3Transport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		sawAuthHeaders = append(sawAuthHeaders, r.Header.Get("Authorization"))
		sawContentHashes = append(sawContentHashes, r.Header.Get("x-amz-content-sha256"))
		mu.Unlock()

		key := strings.TrimPrefix(r.URL.Path, "/storage/v1/s3/zoorompt-bucket/")
		switch r.Method {
		case http.MethodHead:
			mu.Lock()
			_, ok := s3Data[key]
			mu.Unlock()
			status := http.StatusNotFound
			if ok {
				status = http.StatusOK
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			s3Data[key] = body
			mu.Unlock()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
		case http.MethodGet:
			mu.Lock()
			body, ok := s3Data[key]
			mu.Unlock()
			if !ok {
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
		default:
			return &http.Response{StatusCode: http.StatusMethodNotAllowed, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
		}
	})

	stA := openIsolatedStore(t)
	stB := openIsolatedStore(t)

	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-test")
	_ = secStore.Set(ctx, secrets.CloudS3AccessKey, secrets.NewValue([]byte("TESTACCESSKEY123")))
	_ = secStore.Set(ctx, secrets.CloudS3SecretKey, secrets.NewValue([]byte("TESTSECRETKEY987654321")))

	gateA := egress.NewGate(stA, nil, nil)
	gateB := egress.NewGate(stB, nil, nil)

	// Non-loopback plain HTTP endpoint must be rejected.
	if _, err := NewHTTPObjectStore(HTTPObjectStoreConfig{
		Endpoint:              "http://s3.example.com",
		Bucket:                "zoorompt-bucket",
		Gate:                  gateA,
		AllowInsecureLoopback: true,
	}); err == nil {
		t.Fatalf("expected non-loopback plain http endpoint to be rejected")
	}

	httpObjA, err := NewHTTPObjectStoreFromSecrets(ctx, HTTPObjectStoreConfig{
		Endpoint:   "https://cloud.example.invalid/storage/v1/s3",
		Bucket:     "zoorompt-bucket",
		Region:     "ap-northeast-2",
		Gate:       gateA,
		HTTPClient: &http.Client{Transport: s3Transport},
	}, secStore)
	if err != nil {
		t.Fatalf("NewHTTPObjectStoreFromSecrets A: %v", err)
	}
	httpObjB, err := NewHTTPObjectStoreFromSecrets(ctx, HTTPObjectStoreConfig{
		Endpoint:   "https://cloud.example.invalid/storage/v1/s3",
		Bucket:     "zoorompt-bucket",
		Region:     "ap-northeast-2",
		Gate:       gateB,
		HTTPClient: &http.Client{Transport: s3Transport},
	}, secStore)
	if err != nil {
		t.Fatalf("NewHTTPObjectStoreFromSecrets B: %v", err)
	}

	// Direct PutBlob without verified RLS context must fail closed with 0 HTTP requests sent!
	dummyBytes := []byte("direct call blocked")
	dummyKey, _ := ShareableBlobKey(store.HashBytes(dummyBytes))
	if err := httpObjA.PutBlob(ctx, dummyKey, dummyBytes); !errors.Is(err, ErrRLSDisabled) {
		t.Fatalf("expected ErrRLSDisabled for direct PutBlob without RLS preflight, got %v", err)
	}
	mu.Lock()
	reqCountAfterRefusal := len(sawAuthHeaders)
	mu.Unlock()
	if reqCountAfterRefusal != 0 {
		t.Fatalf("expected 0 HTTP requests when RLS preflight not verified, got %d", reqCountAfterRefusal)
	}

	// Path traversal key must be rejected.
	if err := httpObjA.PutBlob(withRLSVerified(ctx), "blobs/../../etc/passwd", dummyBytes); !errors.Is(err, ErrInvalidBlobKey) {
		t.Fatalf("expected ErrInvalidBlobKey for traversal key, got %v", err)
	}

	// Redirect refusal test (302 Location: https://evil.example/redirect).
	redirTransport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		h := make(http.Header)
		h.Set("Location", "https://evil.example/redirect")
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     h,
			Body:       io.NopCloser(bytes.NewReader(nil)),
			Request:    r,
		}, nil
	})
	redirObj, err := NewHTTPObjectStore(HTTPObjectStoreConfig{
		Endpoint:   "https://cloud.example.invalid/storage/v1/s3",
		Bucket:     "zoorompt-bucket",
		Gate:       gateA,
		HTTPClient: &http.Client{Transport: redirTransport},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := redirObj.GetBlob(withRLSVerified(ctx), dummyKey); err == nil || !strings.Contains(err.Error(), "redirect refused") {
		t.Fatalf("expected redirect refusal, got %v", err)
	}

	// End-to-end RunSync A -> HTTPObjectStore -> B.
	proj, _ := stA.CreateProject(ctx, "s3-sync-demo", store.ClassShareable)
	payload := []byte("hello from S3-compatible HTTPObjectStore")
	hash, _, _ := stA.Blobs().Put(payload)
	verID := store.HashBytes(payload)
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "file", ManifestBlob: hash})
	_ = stA.AddProjectPrompt(ctx, proj.ID, verID)

	remote := NewMemoryRemoteDB()
	if _, err := RunSync(ctx, SyncRequest{Store: stA, Gate: gateA, Remote: remote, Objects: httpObjA}); err != nil {
		t.Fatalf("RunSync A with HTTPObjectStore: %v", err)
	}
	if _, err := RunSync(ctx, SyncRequest{Store: stB, Gate: gateB, Remote: remote, Objects: httpObjB}); err != nil {
		t.Fatalf("RunSync B with HTTPObjectStore: %v", err)
	}

	got, err := stB.Blobs().Get(hash)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("Store B failed to pull blob via HTTPObjectStore: got %q err=%v", got, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sawAuthHeaders) == 0 {
		t.Fatalf("expected signed S3 HTTP requests")
	}
	for i, h := range sawAuthHeaders {
		if !strings.HasPrefix(h, "AWS4-HMAC-SHA256 Credential=TESTACCESSKEY123/") || !strings.Contains(h, "/ap-northeast-2/s3/aws4_request") {
			t.Fatalf("request %d missing valid SigV4 header: %q", i, h)
		}
		if len(sawContentHashes[i]) != 64 {
			t.Fatalf("request %d missing x-amz-content-sha256: %q", i, sawContentHashes[i])
		}
	}
}

func TestPGXClientValidationAndSecretRedaction(t *testing.T) {
	ctx := context.Background()
	client := NewPGXClient(nil)

	// Machine-local audit table must be rejected on every RemoteDB method.
	if _, err := client.ListIDs(ctx, "audit"); !errors.Is(err, ErrUnsyncedTable) {
		t.Fatalf("expected ErrUnsyncedTable on ListIDs(audit), got %v", err)
	}
	if err := client.InsertRow(ctx, "audit", map[string]any{"id": "1"}); !errors.Is(err, ErrUnsyncedTable) {
		t.Fatalf("expected ErrUnsyncedTable on InsertRow(audit), got %v", err)
	}
	if _, err := client.FetchMissingRows(ctx, "audit", nil); !errors.Is(err, ErrUnsyncedTable) {
		t.Fatalf("expected ErrUnsyncedTable on FetchMissingRows(audit), got %v", err)
	}

	// Verify append-only INSERT ... ON CONFLICT DO NOTHING SQL generation (zero UPDATEs, reserved words quoted).
	spCase, _ := getTableSpec("case")
	qCase, argsCase, err := buildPGInsertSQL(spCase, map[string]any{
		"id":              "c1",
		"suite":           "s",
		"message_blob":    "abc",
		"scenario_id":     nil,
		"inputs_manifest": "def",
		"graders_blob":    "ghi",
	})
	if err != nil {
		t.Fatalf("buildPGInsertSQL(case): %v", err)
	}
	if !strings.HasPrefix(qCase, `INSERT INTO "case" (`) || !strings.HasSuffix(qCase, "ON CONFLICT DO NOTHING") {
		t.Fatalf("unexpected PG insert SQL: %s", qCase)
	}
	if strings.Contains(strings.ToUpper(qCase), "UPDATE") {
		t.Fatalf("SQL must never contain UPDATE: %s", qCase)
	}
	if len(argsCase) != 6 {
		t.Fatalf("expected 6 args, got %d", len(argsCase))
	}

	// Unknown column rejected.
	if _, _, err := buildPGInsertSQL(spCase, map[string]any{"id": "c1", "evil_col; DROP TABLE project": "x"}); err == nil {
		t.Fatalf("expected unknown column rejection")
	}

	// ConnectPGXFromSecrets must redact credentials from connection errors (N-08).
	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-test")
	secretPass := "Sup3rS3cretPGPass!"
	dsn := "postgres://zoorompt:" + secretPass + "@127.0.0.1:1/zoorompt?sslmode=disable&connect_timeout=1"
	_ = secStore.Set(ctx, secrets.CloudPostgresURL, secrets.NewValue([]byte(dsn)))

	_, err = ConnectPGXFromSecrets(ctx, secStore)
	if err == nil {
		t.Fatalf("expected connection error to port 1")
	}
	if strings.Contains(err.Error(), secretPass) {
		t.Fatalf("Postgres password leaked in error message (N-08 violation): %v", err)
	}
}

func TestThreeClassMixedStoreBidirectionalAndVersionFloor(t *testing.T) {
	ctx := context.Background()

	stA := openIsolatedStore(t)
	stB := openIsolatedStore(t)

	// Store A has:
	//  - Shareable project S with shareable v1 AND floor-elevated redacted v2 (D-10f)
	//  - Redacted project R with PII blob
	//  - Local-only project L with secret blob
	pShareA, _ := stA.CreateProject(ctx, "shared-from-A", store.ClassShareable)
	v1Bytes := []byte("shareable prompt v1")
	v1Blob, _, _ := stA.Blobs().Put(v1Bytes)
	v1ID := store.HashBytes(v1Bytes)
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: v1ID, Kind: "file", ManifestBlob: v1Blob})
	_ = stA.AddProjectPrompt(ctx, pShareA.ID, v1ID)

	v2Bytes := []byte("suggestion derived from redacted claim for bob@corp.example")
	v2Blob, _, _ := stA.Blobs().Put(v2Bytes)
	v2ID := store.HashBytes(v2Bytes)
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: v2ID, Kind: "file", ManifestBlob: v2Blob})
	_ = stA.AddProjectPrompt(ctx, pShareA.ID, v2ID)
	_ = stA.AddVersionFloor(ctx, v2ID, "claim", "01JFLOOR", store.ClassRedacted)

	pLocalA, _ := stA.CreateProject(ctx, "local-only-A", store.ClassLocalOnly)
	localBytes := []byte("never leaves machine A")
	localBlob, _, _ := stA.Blobs().Put(localBytes)
	localVID := store.HashBytes(localBytes)
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: localVID, Kind: "file", ManifestBlob: localBlob})
	_ = stA.AddProjectPrompt(ctx, pLocalA.ID, localVID)

	// Store B independently creates its own shareable project S_B.
	pShareB, _ := stB.CreateProject(ctx, "shared-from-B", store.ClassShareable)
	vbBytes := []byte("shareable prompt from device B")
	vbBlob, _, _ := stB.Blobs().Put(vbBytes)
	vbID := store.HashBytes(vbBytes)
	_ = stB.PutPromptVersion(ctx, store.PromptVersion{ID: vbID, Kind: "file", ManifestBlob: vbBlob})
	_ = stB.AddProjectPrompt(ctx, pShareB.ID, vbID)

	redactor := funcRedactor{fn: func(_ context.Context, _ string, payload []byte) ([]byte, error) {
		return []byte(strings.ReplaceAll(string(payload), "bob@corp.example", "[REDACTED]")), nil
	}}

	cloudDB := NewMemoryRemoteDB()
	cloudObj := NewMemoryObjectStore()
	gateA := egress.NewGate(stA, redactor, nil)
	gateB := egress.NewGate(stB, redactor, nil)

	// 1. Sync A -> Cloud
	repA1, err := RunSync(ctx, SyncRequest{Store: stA, Gate: gateA, Remote: cloudDB, Objects: cloudObj})
	if err != nil {
		t.Fatalf("sync A1: %v", err)
	}
	if repA1.RowsPushed == 0 || repA1.RedactedRowsPushed == 0 || repA1.SkippedLocalOnly == 0 {
		t.Fatalf("expected all 3 data classes exercised on A1, got %+v", repA1)
	}

	// Verify v2 (floor-elevated to redacted) went ONLY under redacted/, NEVER under blobs/.
	v2ShareKey, _ := ShareableBlobKey(v2Blob)
	if has, _ := cloudObj.HasBlob(ctx, v2ShareKey); has {
		t.Fatalf("floor-elevated redacted blob %s must not exist under blobs/", v2ShareKey)
	}
	// Verify local-only blob absent everywhere.
	localKey, _ := ShareableBlobKey(localBlob)
	if has, _ := cloudObj.HasBlob(ctx, localKey); has {
		t.Fatalf("local-only blob %s leaked into cloud", localKey)
	}

	// 2. Sync B <-> Cloud (pushes S_B, pulls S_A + v1 ONLY — skips v2 redacted & L local-only)
	if _, err := RunSync(ctx, SyncRequest{Store: stB, Gate: gateB, Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("sync B1: %v", err)
	}

	// Store B must have S_A + v1 + S_B + vb, and MUST NOT have v2 (redacted floor) or L (local-only)!
	if _, err := stB.GetPromptVersion(ctx, v1ID); err != nil {
		t.Fatalf("Store B missing shareable v1 from A: %v", err)
	}
	if _, err := stB.GetPromptVersion(ctx, v2ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Store B should skip floor-elevated redacted v2 on pull, got err=%v", err)
	}
	if _, err := stB.GetProject(ctx, pLocalA.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Store B must not receive local-only project from A, got err=%v", err)
	}

	// 3. Sync A <-> Cloud again (A pulls S_B + vb from B, while A's local v2 unredacted blob remains untouched!)
	if _, err := RunSync(ctx, SyncRequest{Store: stA, Gate: gateA, Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("sync A2: %v", err)
	}
	if _, err := stA.GetProject(ctx, pShareB.ID); err != nil {
		t.Fatalf("Store A missing shareable project from B: %v", err)
	}
	gotVB, err := stA.Blobs().Get(vbBlob)
	if err != nil || string(gotVB) != string(vbBytes) {
		t.Fatalf("Store A missing shareable blob from B: %q err=%v", gotVB, err)
	}
	// Verify Store A's local unredacted v2 is completely untouched.
	gotLocalV2, err := stA.Blobs().Get(v2Blob)
	if err != nil || string(gotLocalV2) != string(v2Bytes) {
		t.Fatalf("Store A local unredacted v2 mutated: %q err=%v", gotLocalV2, err)
	}
}

func TestSyncConfigAndRedactedRunSyncErrors(t *testing.T) {
	ctx := context.Background()

	// 1. SyncConfig.Validate catches bad schemes, embedded credentials, invalid buckets, and PushOnly+PullOnly.
	validCfg := SyncConfig{
		S3Endpoint: "https://storage.example.com/s3",
		S3Bucket:   "zoorompt-blobs",
		S3Region:   "us-east-1",
	}
	if err := validCfg.Validate(); err != nil {
		t.Fatalf("expected valid SyncConfig, got %v", err)
	}

	embeddedSecret := "s3-pass-" + "never-leak-777"
	badConfigs := []SyncConfig{
		{S3Endpoint: "", S3Bucket: "b"},
		{S3Endpoint: "http://storage.example.com/s3", S3Bucket: "b"},
		{S3Endpoint: "https://user:" + embeddedSecret + "@storage.example.com/s3", S3Bucket: "b"},
		{S3Endpoint: "https://storage.example.com/s3", S3Bucket: "../evil"},
		{S3Endpoint: "https://storage.example.com/s3", S3Bucket: "b", PushOnly: true, PullOnly: true},
	}
	for i, bc := range badConfigs {
		err := bc.Validate()
		if err == nil {
			t.Errorf("badConfigs[%d] expected validation error", i)
			continue
		}
		if strings.Contains(err.Error(), embeddedSecret) {
			t.Fatalf("N-08 VIOLATION: embedded credential leaked in SyncConfig.Validate error: %v", err)
		}
	}

	// 2. NewHTTPObjectStore rejects embedded credentials in Endpoint without leaking them.
	st := openIsolatedStore(t)
	gate := egress.NewGate(st, nil, nil)
	_, err := NewHTTPObjectStore(HTTPObjectStoreConfig{
		Endpoint: "https://key:" + embeddedSecret + "@storage.example.com/s3",
		Bucket:   "zoorompt-blobs",
		Gate:     gate,
	})
	if err == nil {
		t.Fatalf("expected error on embedded credentials in S3 endpoint")
	}
	if strings.Contains(err.Error(), embeddedSecret) {
		t.Fatalf("N-08 VIOLATION: embedded credential leaked in NewHTTPObjectStore error: %v", err)
	}

	// 3. ConnectPGX with keyword/value DSN redacts password on connection failure.
	dsnPass := "kw-pg-pass-" + "redact-991"
	_, err = ConnectPGX(ctx, "host=127.0.0.1 port=1 user=zoorompt password="+dsnPass+" dbname=zoorompt sslmode=disable connect_timeout=1")
	if err == nil {
		t.Fatalf("expected connection failure to port 1")
	}
	if strings.Contains(err.Error(), dsnPass) {
		t.Fatalf("N-08 VIOLATION: keyword/value Postgres password leaked in error: %v", err)
	}

	// 4. RunSync redacts URI userinfo, DSN password, Bearer tokens, and SigV4 credentials while preserving ErrRLSDisabled!
	remote := NewMemoryRemoteDB()
	uriSecret := "pg-uri-" + "secret-441"
	bearerSecret := "tok-bearer-" + "secret-442"
	sigv4Secret := "AKIA" + "SYNTHETIC443/20261223/us-east-1/s3/aws4_request"
	pgURISample := "postgresql://" + "zoorompt:" + uriSecret + "@db.example.com/app"
	remote.SetInspectError(fmt.Errorf(
		"dial failed for %s password=%s Authorization=Bearer %s AWS4-HMAC-SHA256 Credential=%s, Signature=abcdef0123456789",
		pgURISample, dsnPass, bearerSecret, sigv4Secret,
	))

	_, err = RunSync(ctx, SyncRequest{
		Store:   st,
		Gate:    gate,
		Remote:  remote,
		Objects: NewMemoryObjectStore(),
	})
	if err == nil {
		t.Fatalf("expected RunSync to fail on inspect error")
	}
	if !errors.Is(err, ErrRLSDisabled) || !errors.Is(err, egress.ErrEgressDenied) {
		t.Fatalf("expected ErrRLSDisabled & egress.ErrEgressDenied preserved after redaction, got %v", err)
	}
	for _, secret := range []string{uriSecret, dsnPass, bearerSecret, sigv4Secret, "abcdef0123456789"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("N-08 VIOLATION: RunSync error leaked credential %q: %v", secret, err)
		}
	}

	// 5. RunSync refuses PushOnly && PullOnly clearly.
	_, err = RunSync(ctx, SyncRequest{
		Store:    st,
		Gate:     gate,
		Remote:   NewMemoryRemoteDB(),
		Objects:  NewMemoryObjectStore(),
		PushOnly: true,
		PullOnly: true,
	})
	if err == nil || !strings.Contains(err.Error(), "pushOnly and pullOnly") {
		t.Fatalf("expected clear PushOnly+PullOnly validation error, got %v", err)
	}
}

func TestPhase2BTablesEffectiveClassRLSAndConvergence(t *testing.T) {
	ctx := context.Background()
	stA := openIsolatedStore(t)
	stB := openIsolatedStore(t)

	pShare, err := stA.CreateProject(ctx, "phase2b-shareable", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	pLocal, err := stA.CreateProject(ctx, "phase2b-local", store.ClassLocalOnly)
	if err != nil {
		t.Fatal(err)
	}

	blobShare, _, _ := stA.Blobs().Put([]byte("shareable prompt"))
	vShare := store.HashBytes([]byte("p2b-v-share"))
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: vShare, Kind: "file", ManifestBlob: blobShare})
	_ = stA.AddProjectPrompt(ctx, pShare.ID, vShare)

	vElevated := store.HashBytes([]byte("p2b-v-elevated"))
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: vElevated, Kind: "file", ManifestBlob: blobShare})
	_ = stA.AddProjectPrompt(ctx, pShare.ID, vElevated)
	_ = stA.AddProjectPrompt(ctx, pLocal.ID, vElevated)

	envID := store.HashBytes([]byte("p2b-env"))
	_ = stA.PutEnvironment(ctx, store.Environment{
		ID: envID, Runner: "claude-api", RunnerVersion: "1.0",
		Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-6", OS: "darwin",
	})
	runShareID, err := stA.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind: "tutorial", ProjectID: pShare.ID, VersionID: vShare,
			EnvironmentID: envID, Status: "passed", ContextCaptureStatus: "full",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	runLocalID, err := stA.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind: "tutorial", ProjectID: pLocal.ID, VersionID: vElevated,
			EnvironmentID: envID, Status: "passed", ContextCaptureStatus: "full",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify EffectiveRowClass for all 3 Phase 2B tables.
	cls, err := EffectiveRowClass(ctx, stA, "placement_sweeps", map[string]any{
		"project_id": pShare.ID, "base_version_id": vShare,
	})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("placement_sweeps shareable: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "placement_sweeps", map[string]any{
		"project_id": pShare.ID, "base_version_id": vElevated,
	})
	if err != nil || cls != store.ClassLocalOnly {
		t.Fatalf("placement_sweeps elevated version should be local-only: got %s err=%v", cls, err)
	}

	cls, err = EffectiveRowClass(ctx, stA, "academy_progress", map[string]any{"run_id": nil})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("academy_progress null run_id should be shareable: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "academy_progress", map[string]any{"run_id": runShareID})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("academy_progress shareable run_id: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "academy_progress", map[string]any{"run_id": runLocalID})
	if err != nil || cls != store.ClassLocalOnly {
		t.Fatalf("academy_progress local-only run_id: got %s err=%v", cls, err)
	}

	cls, err = EffectiveRowClass(ctx, stA, "contribution_receipts", map[string]any{"data_class": "shareable"})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("contribution_receipts shareable: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "contribution_receipts", map[string]any{"data_class": "redacted"})
	if err != nil || cls != store.ClassRedacted {
		t.Fatalf("contribution_receipts redacted: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "contribution_receipts", map[string]any{"data_class": "local-only"})
	if err == nil || cls != store.ClassLocalOnly {
		t.Fatalf("contribution_receipts invalid class must fail closed to local-only, got %s err=%v", cls, err)
	}

	// Verify RLS refusal when any new Phase 2B table lacks RLS.
	for _, tbl := range []string{"placement_sweeps", "academy_progress", "contribution_receipts"} {
		remote := NewMemoryRemoteDB()
		remote.SetTableRLS(tbl, false, false)
		_, err := RunSync(ctx, SyncRequest{
			Store:   stA,
			Gate:    egress.NewGate(stA, nil, nil),
			Remote:  remote,
			Objects: NewMemoryObjectStore(),
		})
		if !errors.Is(err, ErrRLSDisabled) {
			t.Fatalf("expected ErrRLSDisabled when %s lacks RLS, got %v", tbl, err)
		}
	}

	// Seed shareable + local-only rows across the 3 new tables and verify A -> Cloud -> B convergence.
	swShare, err := stA.AppendPlacementSweep(ctx, store.PlacementSweepRecord{
		ProjectID: pShare.ID, BaseVersionID: vShare, FilePath: "PROMPT.md",
		TargetBlockID: "b1", TargetRole: "constraint", ArmsJSON: `[]`, Status: "completed",
	})
	if err != nil {
		t.Fatal(err)
	}
	swLocal, err := stA.AppendPlacementSweep(ctx, store.PlacementSweepRecord{
		ProjectID: pLocal.ID, BaseVersionID: vElevated, FilePath: "SECRET.md",
		TargetBlockID: "b2", TargetRole: "constraint", ArmsJSON: `[]`, Status: "completed",
	})
	if err != nil {
		t.Fatal(err)
	}
	apShare, err := stA.AppendAcademyProgress(ctx, store.AcademyProgressRecord{
		ProviderTrack: "common", ModuleID: "mod-1", StepID: "step-1",
		EventKind: "completed", RunID: runShareID, Score: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	apLocal, err := stA.AppendAcademyProgress(ctx, store.AcademyProgressRecord{
		ProviderTrack: "anthropic", ModuleID: "mod-2", StepID: "step-1",
		EventKind: "checked_pass", RunID: runLocalID, Score: 0.9,
	})
	if err != nil {
		t.Fatal(err)
	}
	rcptShare, err := stA.AppendContributionReceipt(ctx, store.ContributionReceiptRecord{
		SourceKind: "placement_sweep", SourceID: swShare.ID, DataClass: store.ClassShareable,
		PayloadSHA256: store.HashBytes([]byte("payload")), ConsentConfirmedAt: "2026-12-29T00:00:00Z",
		Destination: "contribution", RemoteReceiptID: "rcpt-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	cloudDB := NewMemoryRemoteDB()
	cloudObj := NewMemoryObjectStore()
	if _, err := RunSync(ctx, SyncRequest{Store: stA, Gate: egress.NewGate(stA, nil, nil), Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("RunSync A: %v", err)
	}
	if _, err := RunSync(ctx, SyncRequest{Store: stB, Gate: egress.NewGate(stB, nil, nil), Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("RunSync B: %v", err)
	}

	if _, err := stB.GetPlacementSweep(ctx, swShare.ID); err != nil {
		t.Fatalf("Store B missing shareable placement_sweep: %v", err)
	}
	if _, err := stB.GetPlacementSweep(ctx, swLocal.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("local-only placement_sweep leaked to Store B: err=%v", err)
	}
	apB, err := stB.ListAcademyProgress(ctx, "", "")
	if err != nil || len(apB) != 1 || apB[0].ID != apShare.ID {
		t.Fatalf("Store B academy_progress expected only [%s], got %+v err=%v (local %s must not sync)", apShare.ID, apB, err, apLocal.ID)
	}
	rcptsB, err := stB.ListContributionReceipts(ctx, 10)
	if err != nil || len(rcptsB) != 1 || rcptsB[0].ID != rcptShare.ID {
		t.Fatalf("Store B contribution_receipts expected [%s], got %+v err=%v", rcptShare.ID, rcptsB, err)
	}
}

func TestPhase2CChallengeAttemptsEffectiveClassRLSAndConvergence(t *testing.T) {
	ctx := context.Background()
	stA := openIsolatedStore(t)
	stB := openIsolatedStore(t)

	pShare, err := stA.CreateProject(ctx, "phase2c-shareable", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	pRedact, err := stA.CreateProject(ctx, "phase2c-redacted", store.ClassRedacted)
	if err != nil {
		t.Fatal(err)
	}
	pLocal, err := stA.CreateProject(ctx, "phase2c-local", store.ClassLocalOnly)
	if err != nil {
		t.Fatal(err)
	}

	blobShare, _, _ := stA.Blobs().Put([]byte("shareable arena prompt"))
	vShare := store.HashBytes([]byte("p2c-v-share"))
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: vShare, Kind: "file", ManifestBlob: blobShare})
	_ = stA.AddProjectPrompt(ctx, pShare.ID, vShare)

	vRedact := store.HashBytes([]byte("p2c-v-redact"))
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: vRedact, Kind: "file", ManifestBlob: blobShare})
	_ = stA.AddProjectPrompt(ctx, pRedact.ID, vRedact)

	vLocal := store.HashBytes([]byte("p2c-v-local"))
	_ = stA.PutPromptVersion(ctx, store.PromptVersion{ID: vLocal, Kind: "file", ManifestBlob: blobShare})
	_ = stA.AddProjectPrompt(ctx, pLocal.ID, vLocal)

	envID := store.HashBytes([]byte("p2c-env"))
	_ = stA.PutEnvironment(ctx, store.Environment{
		ID: envID, Runner: "claude-api", RunnerVersion: "1.0",
		Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-6", OS: "darwin",
	})

	chShare := store.HashBytes([]byte(vShare + vShare))
	_ = stA.PutChange(ctx, store.Change{ID: chShare, AVersion: vShare, BVersion: vShare})
	cShare := store.HashBytes([]byte("p2c-case-share"))
	_ = stA.PutCase(ctx, store.Case{ID: cShare, Suite: "arena", MessageBlob: blobShare, InputsManifest: blobShare, GradersBlob: blobShare}, pShare.ID)
	expShare, err := stA.CreateExperiment(ctx, store.Experiment{
		ProjectID: pShare.ID, ChangeID: chShare, EnvironmentID: envID,
		CriteriaBlob: blobShare, RunsPerCase: 1, CostCap: 1.0,
	}, []string{cShare})
	if err != nil {
		t.Fatal(err)
	}

	chLocal := store.HashBytes([]byte(vLocal + vLocal))
	_ = stA.PutChange(ctx, store.Change{ID: chLocal, AVersion: vLocal, BVersion: vLocal})
	cLocal := store.HashBytes([]byte("p2c-case-local"))
	_ = stA.PutCase(ctx, store.Case{ID: cLocal, Suite: "arena", MessageBlob: blobShare, InputsManifest: blobShare, GradersBlob: blobShare}, pLocal.ID)
	expLocal, err := stA.CreateExperiment(ctx, store.Experiment{
		ProjectID: pLocal.ID, ChangeID: chLocal, EnvironmentID: envID,
		CriteriaBlob: blobShare, RunsPerCase: 1, CostCap: 1.0,
	}, []string{cLocal})
	if err != nil {
		t.Fatal(err)
	}

	// Verify EffectiveRowClass for challenge_attempts (max(version_id, experiment_id) or ClassShareable when both nil).
	cls, err := EffectiveRowClass(ctx, stA, "challenge_attempts", map[string]any{"version_id": nil, "experiment_id": nil})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("challenge_attempts null refs should be shareable: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "challenge_attempts", map[string]any{"version_id": vShare, "experiment_id": expShare.ID})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("challenge_attempts shareable refs: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "challenge_attempts", map[string]any{"version_id": vRedact, "experiment_id": expShare.ID})
	if err != nil || cls != store.ClassRedacted {
		t.Fatalf("challenge_attempts redacted version + shareable exp should be redacted: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "challenge_attempts", map[string]any{"version_id": vShare, "experiment_id": expLocal.ID})
	if err != nil || cls != store.ClassLocalOnly {
		t.Fatalf("challenge_attempts shareable version + local exp should be local-only: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "challenge_attempts", map[string]any{"version_id": "nonexistent-version", "experiment_id": nil})
	if err != nil || cls != store.ClassLocalOnly {
		t.Fatalf("challenge_attempts missing version must fail closed to local-only: got %s err=%v", cls, err)
	}

	// Verify RLS refusal when challenge_attempts lacks RLS.
	remoteNoRLS := NewMemoryRemoteDB()
	remoteNoRLS.SetTableRLS("challenge_attempts", false, false)
	if _, err := RunSync(ctx, SyncRequest{
		Store:   stA,
		Gate:    egress.NewGate(stA, nil, nil),
		Remote:  remoteNoRLS,
		Objects: NewMemoryObjectStore(),
	}); !errors.Is(err, ErrRLSDisabled) {
		t.Fatalf("expected ErrRLSDisabled when challenge_attempts lacks RLS, got %v", err)
	}

	// Seed standalone shareable, shareable-linked, redacted-linked, and local-only-linked challenge attempts.
	attStandalone, err := stA.AppendChallengeAttempt(ctx, store.ChallengeAttemptRecord{
		ChallengeID: "ch-b1", Tier: "bronze", RunnerKind: "deterministic_local",
		Passed: true, Score: 0.90, ReceiptHash: store.HashBytes([]byte("p2c-standalone")),
		CreatedAt: "2026-12-29T01:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	attShareLinked, err := stA.AppendChallengeAttempt(ctx, store.ChallengeAttemptRecord{
		ChallengeID: "ch-b2", Tier: "silver", VersionID: vShare, ExperimentID: expShare.ID,
		RunnerKind: "real_provider", Passed: true, Score: 0.95,
		ReceiptHash: store.HashBytes([]byte("p2c-share-linked")),
		CreatedAt:   "2026-12-29T02:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	attRedactLinked, err := stA.AppendChallengeAttempt(ctx, store.ChallengeAttemptRecord{
		ChallengeID: "ch-b-red", Tier: "silver", VersionID: vRedact,
		RunnerKind: "real_provider", Passed: true, Score: 0.87,
		ReceiptHash: store.HashBytes([]byte("p2c-redact-linked")),
		DetailsJSON: `{"note":"owner alice@acme.com"}`,
		CreatedAt:   "2026-12-29T02:30:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	attLocalLinked, err := stA.AppendChallengeAttempt(ctx, store.ChallengeAttemptRecord{
		ChallengeID: "ch-b3", Tier: "gold", VersionID: vLocal, ExperimentID: expLocal.ID,
		RunnerKind: "real_provider", Passed: true, Score: 0.99,
		ReceiptHash: store.HashBytes([]byte("p2c-local-linked")),
		CreatedAt:   "2026-12-29T03:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}

	piiRedactor := funcRedactor{fn: func(_ context.Context, _ string, payload []byte) ([]byte, error) {
		return []byte(strings.ReplaceAll(string(payload), "alice@acme.com", "[REDACTED_EMAIL]")), nil
	}}
	cloudDB := NewMemoryRemoteDB()
	cloudObj := NewMemoryObjectStore()
	if _, err := RunSync(ctx, SyncRequest{Store: stA, Gate: egress.NewGate(stA, piiRedactor, nil), Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("RunSync A: %v", err)
	}
	// Verify redacted attempt in cloud had PII scrubbed in details_json and local-only attempt never reached cloud.
	var sawRedactedCloud bool
	for _, r := range cloudDB.GetRows("challenge_attempts") {
		id := rowString(r, "id")
		if id == attLocalLinked.ID {
			t.Fatalf("local-only challenge_attempts row %s leaked into Cloud DB", id)
		}
		if id == attRedactLinked.ID {
			sawRedactedCloud = true
			if strings.Contains(rowString(r, "details_json"), "alice@acme.com") {
				t.Fatalf("PII leaked in cloud challenge_attempts.details_json: %s", rowString(r, "details_json"))
			}
		}
	}
	if !sawRedactedCloud {
		t.Fatalf("expected redacted challenge_attempts row %s pushed publish-only to cloud", attRedactLinked.ID)
	}

	if _, err := RunSync(ctx, SyncRequest{Store: stB, Gate: egress.NewGate(stB, piiRedactor, nil), Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("RunSync B: %v", err)
	}

	gotB, err := stB.ListChallengeAttempts(ctx, "", 20)
	if err != nil {
		t.Fatalf("Store B ListChallengeAttempts: %v", err)
	}
	if len(gotB) != 2 {
		t.Fatalf("expected exactly 2 shareable attempts in Store B (redacted %s and local %s excluded), got %d: %+v", attRedactLinked.ID, attLocalLinked.ID, len(gotB), gotB)
	}
	if gotB[0].ID != attShareLinked.ID || gotB[1].ID != attStandalone.ID {
		t.Fatalf("unexpected Store B challenge_attempts order/content: %+v", gotB)
	}
}

func TestPhase3AttestationReceiptsEffectiveClassRLSAndConvergence(t *testing.T) {
	ctx := context.Background()
	stA := openIsolatedStore(t)
	stB := openIsolatedStore(t)

	// Verify EffectiveRowClass for attestation_receipts: strictly reads data_class and fails closed on local-only/invalid.
	cls, err := EffectiveRowClass(ctx, stA, "attestation_receipts", map[string]any{"data_class": "shareable"})
	if err != nil || cls != store.ClassShareable {
		t.Fatalf("attestation_receipts shareable: got %s err=%v", cls, err)
	}
	cls, err = EffectiveRowClass(ctx, stA, "attestation_receipts", map[string]any{"data_class": "redacted"})
	if err != nil || cls != store.ClassRedacted {
		t.Fatalf("attestation_receipts redacted: got %s err=%v", cls, err)
	}
	for _, bad := range []any{"local-only", "", "public", nil} {
		cls, err = EffectiveRowClass(ctx, stA, "attestation_receipts", map[string]any{"data_class": bad})
		if err == nil || cls != store.ClassLocalOnly {
			t.Fatalf("attestation_receipts invalid data_class %v must fail closed to local-only, got %s err=%v", bad, cls, err)
		}
	}

	// Verify RLS refusal when attestation_receipts lacks RLS.
	remoteNoRLS := NewMemoryRemoteDB()
	remoteNoRLS.SetTableRLS("attestation_receipts", false, false)
	if _, err := RunSync(ctx, SyncRequest{
		Store:   stA,
		Gate:    egress.NewGate(stA, nil, nil),
		Remote:  remoteNoRLS,
		Objects: NewMemoryObjectStore(),
	}); !errors.Is(err, ErrRLSDisabled) {
		t.Fatalf("expected ErrRLSDisabled when attestation_receipts lacks RLS, got %v", err)
	}

	// Seed one shareable and one redacted attestation receipt in Store A.
	shareRec, err := stA.AppendAttestationReceipt(ctx, store.AttestationReceiptRecord{
		SourceKind:             "experiment",
		SourceID:               "exp-share-1",
		DataClass:              store.ClassShareable,
		RunnerKind:             "real_provider",
		EnvironmentHash:        store.HashBytes([]byte("p3-env-1")),
		SaltedPromptCommitment: store.HashBytes([]byte("p3-prompt-1")),
		ContextMerkleRoot:      store.HashBytes([]byte("p3-ctx-1")),
		VerdictHash:            store.HashBytes([]byte("p3-verdict-1")),
		MetricCommitment:       store.HashBytes([]byte("p3-metric-1")),
		ReceiptNonce:           "p3-sync-nonce-1",
		TimestampBucket:        "2026-12-29T12:00:00Z",
		LeafHash:               store.HashBytes([]byte("p3-leaf-1")),
		PublicKeyHex:           strings.Repeat("11", 32),
		PublicKeyFingerprint:   "fp-1111",
		SignatureHex:           strings.Repeat("22", 64),
		AnchorStatus:           "local_signed",
		ReceiptJSON:            `{"source":"exp-share-1"}`,
		CreatedAt:              "2026-12-29T01:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	redRec, err := stA.AppendAttestationReceipt(ctx, store.AttestationReceiptRecord{
		SourceKind:             "challenge_attempt",
		SourceID:               "att-red-1",
		DataClass:              store.ClassRedacted,
		RunnerKind:             "deterministic_local",
		EnvironmentHash:        store.HashBytes([]byte("p3-env-2")),
		SaltedPromptCommitment: store.HashBytes([]byte("p3-prompt-2")),
		ContextMerkleRoot:      store.HashBytes([]byte("p3-ctx-2")),
		VerdictHash:            store.HashBytes([]byte("p3-verdict-2")),
		MetricCommitment:       store.HashBytes([]byte("p3-metric-2")),
		ReceiptNonce:           "p3-sync-nonce-2",
		TimestampBucket:        "2026-12-29T12:00:00Z",
		LeafHash:               store.HashBytes([]byte("p3-leaf-2")),
		PublicKeyHex:           strings.Repeat("33", 32),
		PublicKeyFingerprint:   "fp-3333",
		SignatureHex:           strings.Repeat("44", 64),
		AnchorStatus:           "merkle_batched",
		MerkleRoot:             store.HashBytes([]byte("p3-root-2")),
		ReceiptJSON:            `{"owner":"alice@acme.com"}`,
		CreatedAt:              "2026-12-29T02:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}

	piiRedactor := funcRedactor{fn: func(_ context.Context, _ string, payload []byte) ([]byte, error) {
		return []byte(strings.ReplaceAll(string(payload), "alice@acme.com", "[REDACTED_EMAIL]")), nil
	}}
	cloudDB := NewMemoryRemoteDB()
	cloudObj := NewMemoryObjectStore()
	if _, err := RunSync(ctx, SyncRequest{Store: stA, Gate: egress.NewGate(stA, piiRedactor, nil), Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("RunSync A: %v", err)
	}

	// Verify redacted receipt was scrubbed in cloud and local Store A remains untouched.
	var sawRedactedCloud bool
	for _, r := range cloudDB.GetRows("attestation_receipts") {
		if rowString(r, "id") == redRec.ID {
			sawRedactedCloud = true
			if strings.Contains(rowString(r, "receipt_json"), "alice@acme.com") {
				t.Fatalf("PII leaked in cloud attestation_receipts.receipt_json: %s", rowString(r, "receipt_json"))
			}
		}
	}
	if !sawRedactedCloud {
		t.Fatalf("expected redacted attestation_receipts row %s pushed publish-only to cloud", redRec.ID)
	}
	localRed, err := stA.GetAttestationReceipt(ctx, redRec.ID)
	if err != nil || localRed.ReceiptJSON != `{"owner":"alice@acme.com"}` {
		t.Fatalf("local Store A attestation_receipts mutated: %+v err=%v", localRed, err)
	}

	// Verify Store B pulls ONLY the shareable attestation receipt (skips publish-only redacted receipt).
	if _, err := RunSync(ctx, SyncRequest{Store: stB, Gate: egress.NewGate(stB, piiRedactor, nil), Remote: cloudDB, Objects: cloudObj}); err != nil {
		t.Fatalf("RunSync B: %v", err)
	}
	gotB, err := stB.ListAttestationReceipts(ctx, 20)
	if err != nil {
		t.Fatalf("Store B ListAttestationReceipts: %v", err)
	}
	if len(gotB) != 1 || gotB[0] != shareRec {
		t.Fatalf("expected only shareable receipt [%+v] in Store B, got %+v", shareRec, gotB)
	}
}

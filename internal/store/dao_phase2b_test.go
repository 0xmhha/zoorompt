package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPhase2BPlacementSweepsDAOAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	projA, err := st.CreateProject(ctx, "sweep-proj-a", ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	projB, err := st.CreateProject(ctx, "sweep-proj-b", ClassRedacted)
	if err != nil {
		t.Fatal(err)
	}

	blobHash, _, err := st.Blobs().Put([]byte("# System Prompt\nFollow rules.\n"))
	if err != nil {
		t.Fatal(err)
	}
	verID := HashBytes([]byte("phase2b-ver-1"))
	if err := st.PutPromptVersion(ctx, PromptVersion{ID: verID, Kind: "file", ManifestBlob: blobHash}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddProjectPrompt(ctx, projA.ID, verID); err != nil {
		t.Fatal(err)
	}
	if err := st.AddProjectPrompt(ctx, projB.ID, verID); err != nil {
		t.Fatal(err)
	}

	// Append two sweeps for projA and one for projB.
	sw1, err := st.AppendPlacementSweep(ctx, PlacementSweepRecord{
		ProjectID:        projA.ID,
		BaseVersionID:    verID,
		FilePath:         "SKILL.md",
		TargetBlockID:    "blk-rules",
		TargetRole:       "constraint",
		ArmsJSON:         `[{"pos":"start"},{"pos":"middle"},{"pos":"end"}]`,
		Status:           "created",
		SensitivityScore: 0.0,
		LITMDelta:        0.0,
		CreatedAt:        "2026-12-29T01:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendPlacementSweep 1: %v", err)
	}
	if sw1.ID == "" || sw1.ReportJSON != "{}" {
		t.Fatalf("expected generated ID and default report_json, got %+v", sw1)
	}

	sw2, err := st.AppendPlacementSweep(ctx, PlacementSweepRecord{
		ProjectID:        projA.ID,
		BaseVersionID:    verID,
		FilePath:         "SKILL.md",
		TargetBlockID:    "blk-rules",
		TargetRole:       "constraint",
		ArmsJSON:         `[{"pos":"start","passRate":0.95},{"pos":"middle","passRate":0.62},{"pos":"end","passRate":0.91}]`,
		Status:           "completed",
		SensitivityScore: 0.33,
		LITMDelta:        -0.31,
		RecommendedPos:   "start",
		ReportJSON:       `{"winner":"start"}`,
		CreatedAt:        "2026-12-29T02:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendPlacementSweep 2: %v", err)
	}

	swB, err := st.AppendPlacementSweep(ctx, PlacementSweepRecord{
		ProjectID:     projB.ID,
		BaseVersionID: verID,
		FilePath:      "PROMPT.md",
		TargetBlockID: "blk-tone",
		TargetRole:    "style",
		ArmsJSON:      `[]`,
		Status:        "running",
		CreatedAt:     "2026-12-29T03:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendPlacementSweep B: %v", err)
	}

	// GetPlacementSweep roundtrip + ErrNotFound.
	got, err := st.GetPlacementSweep(ctx, sw2.ID)
	if err != nil {
		t.Fatalf("GetPlacementSweep: %v", err)
	}
	if got != sw2 {
		t.Fatalf("GetPlacementSweep mismatch:\n got:  %+v\n want: %+v", got, sw2)
	}
	if _, err := st.GetPlacementSweep(ctx, "01DOESNOTEXIST000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// ListPlacementSweepsByProject newest-first & limit.
	listA, err := st.ListPlacementSweepsByProject(ctx, projA.ID, 10)
	if err != nil {
		t.Fatalf("ListPlacementSweepsByProject(projA): %v", err)
	}
	if len(listA) != 2 || listA[0].ID != sw2.ID || listA[1].ID != sw1.ID {
		t.Fatalf("expected [sw2, sw1], got %+v", listA)
	}
	listALimited, err := st.ListPlacementSweepsByProject(ctx, projA.ID, 1)
	if err != nil || len(listALimited) != 1 || listALimited[0].ID != sw2.ID {
		t.Fatalf("expected limited [sw2], got %+v err=%v", listALimited, err)
	}
	listAll, err := st.ListPlacementSweepsByProject(ctx, "", 0)
	if err != nil || len(listAll) != 3 || listAll[0].ID != swB.ID {
		t.Fatalf("expected 3 sweeps newest-first starting with swB, got %+v err=%v", listAll, err)
	}

	// CHECK constraint rejects invalid status.
	if _, err := st.AppendPlacementSweep(ctx, PlacementSweepRecord{
		ProjectID:     projA.ID,
		BaseVersionID: verID,
		FilePath:      "SKILL.md",
		TargetBlockID: "blk-1",
		TargetRole:    "constraint",
		ArmsJSON:      `[]`,
		Status:        "unknown_status",
	}); err == nil {
		t.Fatalf("expected CHECK constraint failure for invalid placement_sweeps.status")
	}

	// Active SQL UPDATE MUST be rejected by BEFORE UPDATE trigger (N-04, D-18).
	_, err = st.DB().ExecContext(ctx, `UPDATE placement_sweeps SET status = 'failed' WHERE id = ?`, sw1.ID)
	if err == nil {
		t.Fatalf("expected BEFORE UPDATE trigger to abort UPDATE on placement_sweeps")
	}
	if !strings.Contains(err.Error(), "append-only") || !strings.Contains(err.Error(), "UPDATE") {
		t.Fatalf("unexpected UPDATE error on placement_sweeps: %v", err)
	}
}

func TestPhase2BAcademyProgressDAOAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// Seed a real run so we test both NULL run_id and non-NULL FK run_id.
	proj, err := st.CreateProject(ctx, "academy-proj", ClassShareable)
	if err != nil {
		t.Fatal(err)
	}
	blobHash, _, err := st.Blobs().Put([]byte("academy prompt"))
	if err != nil {
		t.Fatal(err)
	}
	verID := HashBytes([]byte("academy-ver"))
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: verID, Kind: "file", ManifestBlob: blobHash})
	_ = st.AddProjectPrompt(ctx, proj.ID, verID)
	envID := HashBytes([]byte("academy-env"))
	_ = st.PutEnvironment(ctx, Environment{
		ID: envID, Runner: "claude-api", RunnerVersion: "1.0",
		Mode: "controlled", AuthMode: "api_key", Model: "claude-sonnet-4-6", OS: "darwin",
	})
	runID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind:              "tutorial",
			ProjectID:            proj.ID,
			VersionID:            verID,
			EnvironmentID:        envID,
			Status:               "passed",
			ContextCaptureStatus: "full",
		},
	})
	if err != nil {
		t.Fatalf("CommitRunAtomic: %v", err)
	}

	ev1, err := st.AppendAcademyProgress(ctx, AcademyProgressRecord{
		ProviderTrack: "common",
		ModuleID:      "mod-01-clarity",
		StepID:        "step-1",
		EventKind:     "started",
		Score:         0,
		CreatedAt:     "2026-12-29T01:00:00Z",
	})
	if err != nil {
		t.Fatalf("AppendAcademyProgress (null run_id): %v", err)
	}
	if ev1.ID == "" || ev1.RunID != "" {
		t.Fatalf("unexpected ev1: %+v", ev1)
	}

	ev2, err := st.AppendAcademyProgress(ctx, AcademyProgressRecord{
		ProviderTrack: "common",
		ModuleID:      "mod-01-clarity",
		StepID:        "step-1",
		EventKind:     "checked_pass",
		RunID:         runID,
		Score:         0.92,
		EvidenceHash:  HashBytes([]byte("ev-pass")),
		CreatedAt:     "2026-12-29T01:05:00Z",
	})
	if err != nil {
		t.Fatalf("AppendAcademyProgress (with run_id): %v", err)
	}

	ev3, err := st.AppendAcademyProgress(ctx, AcademyProgressRecord{
		ProviderTrack: "anthropic",
		ModuleID:      "mod-xml-tags",
		StepID:        "step-1",
		EventKind:     "completed",
		Score:         1.0,
		EvidenceHash:  HashBytes([]byte("ev-anthropic")),
		CreatedAt:     "2026-12-29T01:10:00Z",
	})
	if err != nil {
		t.Fatalf("AppendAcademyProgress (anthropic): %v", err)
	}

	// Filter by track + module.
	commonMod, err := st.ListAcademyProgress(ctx, "common", "mod-01-clarity")
	if err != nil {
		t.Fatalf("ListAcademyProgress(common, mod-01-clarity): %v", err)
	}
	if len(commonMod) != 2 || commonMod[0] != ev1 || commonMod[1] != ev2 {
		t.Fatalf("unexpected commonMod: %+v", commonMod)
	}

	// Filter by track only.
	anthropicOnly, err := st.ListAcademyProgress(ctx, "anthropic", "")
	if err != nil || len(anthropicOnly) != 1 || anthropicOnly[0] != ev3 {
		t.Fatalf("unexpected anthropicOnly: %+v err=%v", anthropicOnly, err)
	}

	// Unfiltered returns all chronologically.
	all, err := st.ListAcademyProgress(ctx, "", "")
	if err != nil || len(all) != 3 {
		t.Fatalf("expected 3 total academy_progress rows, got %d err=%v", len(all), err)
	}

	// CHECK constraints reject invalid provider_track and event_kind.
	if _, err := st.AppendAcademyProgress(ctx, AcademyProgressRecord{
		ProviderTrack: "invalid-provider",
		ModuleID:      "m1",
		StepID:        "s1",
		EventKind:     "started",
	}); err == nil {
		t.Fatalf("expected CHECK failure for invalid provider_track")
	}
	if _, err := st.AppendAcademyProgress(ctx, AcademyProgressRecord{
		ProviderTrack: "openai",
		ModuleID:      "m1",
		StepID:        "s1",
		EventKind:     "skipped",
	}); err == nil {
		t.Fatalf("expected CHECK failure for invalid event_kind")
	}

	// Active SQL UPDATE MUST be rejected by BEFORE UPDATE trigger (N-04, D-18).
	_, err = st.DB().ExecContext(ctx, `UPDATE academy_progress SET score = 1.0 WHERE id = ?`, ev1.ID)
	if err == nil {
		t.Fatalf("expected BEFORE UPDATE trigger to abort UPDATE on academy_progress")
	}
	if !strings.Contains(err.Error(), "append-only") || !strings.Contains(err.Error(), "UPDATE") {
		t.Fatalf("unexpected UPDATE error on academy_progress: %v", err)
	}
}

func TestPhase2BContributionReceiptsDAOAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// CHECK constraint MUST reject data_class = 'local-only' on contribution_receipts!
	_, err = st.AppendContributionReceipt(ctx, ContributionReceiptRecord{
		SourceKind:         "experiment",
		SourceID:           "01EXP000000000000000000001",
		DataClass:          ClassLocalOnly,
		PayloadSHA256:      HashBytes([]byte("secret-payload")),
		ConsentConfirmedAt: "2026-12-29T01:00:00Z",
		Destination:        "contribution",
	})
	if err == nil {
		t.Fatalf("expected CHECK constraint to reject data_class = 'local-only' on contribution_receipts")
	}
	if !strings.Contains(strings.ToUpper(err.Error()), "CHECK") {
		t.Fatalf("expected CHECK constraint error for local-only data_class, got: %v", err)
	}

	// Valid shareable + redacted inserts succeed.
	r1, err := st.AppendContributionReceipt(ctx, ContributionReceiptRecord{
		SourceKind:         "experiment",
		SourceID:           "01EXP000000000000000000002",
		DataClass:          ClassShareable,
		PayloadSHA256:      HashBytes([]byte("shareable-bundle")),
		ConsentConfirmedAt: "2026-12-29T01:00:00Z",
		Destination:        "contribution",
		RemoteReceiptID:    "rcpt-share-001",
		SummaryJSON:        `{"arms":2}`,
		CreatedAt:          "2026-12-29T01:00:01Z",
	})
	if err != nil {
		t.Fatalf("AppendContributionReceipt shareable: %v", err)
	}

	r2, err := st.AppendContributionReceipt(ctx, ContributionReceiptRecord{
		SourceKind:         "placement_sweep",
		SourceID:           "01SWP000000000000000000001",
		DataClass:          ClassRedacted,
		RedactorVersion:    "redactor-v2.1",
		PayloadSHA256:      HashBytes([]byte("redacted-bundle")),
		ConsentConfirmedAt: "2026-12-29T02:00:00Z",
		Destination:        "attestation",
		RemoteReceiptID:    "att-red-001",
		CreatedAt:          "2026-12-29T02:00:01Z",
	})
	if err != nil {
		t.Fatalf("AppendContributionReceipt redacted: %v", err)
	}
	if r2.SummaryJSON != "{}" {
		t.Fatalf("expected default summary_json '{}', got %q", r2.SummaryJSON)
	}

	// List newest-first and respect limit.
	list, err := st.ListContributionReceipts(ctx, 10)
	if err != nil {
		t.Fatalf("ListContributionReceipts: %v", err)
	}
	if len(list) != 2 || list[0] != r2 || list[1] != r1 {
		t.Fatalf("expected [r2, r1], got %+v", list)
	}
	limited, err := st.ListContributionReceipts(ctx, 1)
	if err != nil || len(limited) != 1 || limited[0] != r2 {
		t.Fatalf("expected limited [r2], got %+v err=%v", limited, err)
	}

	// CHECK constraints reject invalid source_kind and destination.
	if _, err := st.AppendContributionReceipt(ctx, ContributionReceiptRecord{
		SourceKind:         "unknown_src",
		SourceID:           "x",
		DataClass:          ClassShareable,
		PayloadSHA256:      HashBytes([]byte("p")),
		ConsentConfirmedAt: "2026-12-29T02:00:00Z",
		Destination:        "contribution",
	}); err == nil {
		t.Fatalf("expected CHECK failure for invalid source_kind")
	}
	if _, err := st.AppendContributionReceipt(ctx, ContributionReceiptRecord{
		SourceKind:         "feedback",
		SourceID:           "x",
		DataClass:          ClassShareable,
		PayloadSHA256:      HashBytes([]byte("p")),
		ConsentConfirmedAt: "2026-12-29T02:00:00Z",
		Destination:        "cloud_bucket",
	}); err == nil {
		t.Fatalf("expected CHECK failure for invalid destination")
	}

	// Active SQL UPDATE MUST be rejected by BEFORE UPDATE trigger (N-04, D-18).
	_, err = st.DB().ExecContext(ctx, `UPDATE contribution_receipts SET remote_receipt_id = 'tampered' WHERE id = ?`, r1.ID)
	if err == nil {
		t.Fatalf("expected BEFORE UPDATE trigger to abort UPDATE on contribution_receipts")
	}
	if !strings.Contains(err.Error(), "append-only") || !strings.Contains(err.Error(), "UPDATE") {
		t.Fatalf("unexpected UPDATE error on contribution_receipts: %v", err)
	}
}

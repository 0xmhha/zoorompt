package diff

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
)

func TestBuildSyncedDiffBundle_FullExperimentPair(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	proj, err := st.CreateProject(ctx, "sync-proj", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}

	fixtureDir := filepath.Join("..", "..", "testdata", "fixtures", "diff")
	repA, err := ImportPath(ctx, st, proj.ID, filepath.Join(fixtureDir, "v1"), "", "v1", OriginImport, false)
	if err != nil {
		t.Fatal(err)
	}
	repB, err := ImportPath(ctx, st, proj.ID, filepath.Join(fixtureDir, "v2"), repA.VersionID, "v2", OriginImport, false)
	if err != nil {
		t.Fatal(err)
	}
	ch, _, err := ComputeAndSaveChange(ctx, st, repA.VersionID, repB.VersionID)
	if err != nil {
		t.Fatal(err)
	}

	// Pure version-to-version diff without experiment.
	pureBundle, err := BuildSyncedDiffBundle(ctx, st, repA.VersionID, repB.VersionID, "", "", 0)
	if err != nil {
		t.Fatalf("BuildSyncedDiffBundle pure: %v", err)
	}
	if len(pureBundle.FileDiffs) != 1 || pureBundle.FileDiffs[0].Status != FileStatusModified {
		t.Fatalf("expected 1 modified prompt FileDiff, got %+v", pureBundle.FileDiffs)
	}
	if len(pureBundle.FileDiffs[0].Hunks) == 0 {
		t.Fatalf("expected non-empty unified hunks on SKILL.md")
	}
	if len(pureBundle.ChangeUnits) != 6 {
		t.Fatalf("expected 6 ChangeUnits, got %d", len(pureBundle.ChangeUnits))
	}
	if pureBundle.ReplyDiff != nil || len(pureBundle.WrittenFileDiffs) != 0 || len(pureBundle.ContextDeltas) != 0 {
		t.Fatalf("pure diff should have nil ReplyDiff and empty written/context slices")
	}

	// Setup experiment, case, and paired Arm A / Arm B runs with replies, written files, and context turns.
	env := store.Environment{
		ID:            store.HashBytes([]byte("env-sync")),
		Runner:        "claudecode",
		RunnerVersion: "2.1.354",
		Mode:          "controlled",
		AuthMode:      "api_key",
		Model:         "claude-sonnet-4-6",
		OS:            "darwin",
	}
	if err := st.PutEnvironment(ctx, env); err != nil {
		t.Fatal(err)
	}
	msgBlob, _, _ := st.Blobs().Put([]byte("generate chart"))
	emptyBlob, _, _ := st.Blobs().Put([]byte("{}"))
	caseID := store.HashBytes([]byte("case-sync"))
	if err := st.PutCase(ctx, store.Case{
		ID:             caseID,
		Suite:          "charts",
		MessageBlob:    msgBlob,
		InputsManifest: emptyBlob,
		GradersBlob:    emptyBlob,
	}, proj.ID); err != nil {
		t.Fatal(err)
	}

	exp, err := st.CreateExperiment(ctx, store.Experiment{
		ProjectID:     proj.ID,
		ChangeID:      ch.ID,
		EnvironmentID: env.ID,
		CriteriaBlob:  emptyBlob,
		RunsPerCase:   2,
		CostCap:       10.0,
	}, []string{caseID})
	if err != nil {
		t.Fatal(err)
	}

	putBlob := func(s string) string {
		h, _, err := st.Blobs().Put([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	replyABlob := putBlob("Tried pip install matplotlib.\nFailed to create report.html.\n")
	replyBBlob := putBlob("Generated report.html using standard library SVG.\nAll checks passed.\n")

	reportABlob := putBlob("<html><body>v1 draft</body></html>\n")
	reportBBlob := putBlob("<html><body><table><tr><td>summary</td></tr></table><svg/></body></html>\n")
	onlyABlob := putBlob("debug trace\n")
	onlyBBlob := putBlob("<svg viewBox='0 0 100 40'/>\n")
	sameBlob := putBlob(`{"ok":true}`)

	sysHashA := store.HashBytes([]byte("sys-a"))
	sysHashB := store.HashBytes([]byte("sys-b"))
	toolsHashSame := store.HashBytes([]byte("tools-same"))
	msgsBlobA := putBlob(`{"messages":[{"role":"user","content":"generate chart"}]}`)
	msgsBlobB := putBlob(`{"messages":[{"role":"user","content":"generate chart"}]}`)

	segsA1, _ := json.Marshal([]map[string]any{
		{"kind": "harness_system", "sourcePath": "harness", "bytes": 1200, "estTokens": 300},
		{"kind": "author_prompt", "sourcePath": "SKILL.md", "bytes": 420, "estTokens": 110},
		{"kind": "user_input", "sourcePath": "case", "bytes": 40, "estTokens": 12},
	})
	segsB1, _ := json.Marshal([]map[string]any{
		{"kind": "harness_system", "sourcePath": "harness", "bytes": 1200, "estTokens": 300},
		{"kind": "author_prompt", "sourcePath": "SKILL.md", "bytes": 546, "estTokens": 152},
		{"kind": "user_input", "sourcePath": "case", "bytes": 40, "estTokens": 12},
		{"kind": "excluded_private", "sourcePath": "private/", "bytes": 0, "estTokens": 0},
	})
	segsB2, _ := json.Marshal([]map[string]any{
		{"kind": "tool_results", "sourcePath": "tool", "bytes": 300, "estTokens": 75},
	})

	// Insert an env_failed Arm A attempt on repeat 1 first to verify selectArmRun prefers the valid run.
	_, err = st.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind:              "experiment",
			ExperimentID:         exp.ID,
			ProjectID:            proj.ID,
			VersionID:            repA.VersionID,
			EnvironmentID:        env.ID,
			CaseID:               caseID,
			Arm:                  "A",
			Repeat:               1,
			Slot:                 0,
			Order:                0,
			Status:               "env_failed",
			EnvFailureReason:     "transient_500",
			ContextCaptureStatus: "unknown",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	runAID, err := st.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind:              "experiment",
			ExperimentID:         exp.ID,
			ProjectID:            proj.ID,
			VersionID:            repA.VersionID,
			EnvironmentID:        env.ID,
			CaseID:               caseID,
			Arm:                  "A",
			Repeat:               1,
			Slot:                 0,
			Order:                1,
			Status:               "failed",
			ContextCaptureStatus: "full",
			SystemPromptHash:     sysHashA,
			ToolsHash:            toolsHashSame,
			CostUSD:              0.0150,
			TokensIn:             2410,
			TokensOut:            185,
			DurationMS:           4500,
		},
		Artifacts: []store.RunArtifact{
			{Kind: "reply", Path: "", Blob: replyABlob},
			{Kind: "file", Path: "report.html", Blob: reportABlob},
			{Kind: "file", Path: "debug.log", Blob: onlyABlob},
			{Kind: "file", Path: "meta.json", Blob: sameBlob},
		},
		ContextTurns: []store.RunContextTurn{
			{
				TurnSeq:          1,
				SystemPromptHash: sysHashA,
				ToolsHash:        toolsHashSame,
				MessagesBlob:     msgsBlobA,
				SegmentsJSON:     string(segsA1),
				TokensIn:         2410,
				TokensCached:     1420,
				TokensOut:        185,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	runBID, err := st.CommitRunAtomic(ctx, store.RunBundle{
		Run: store.Run{
			RunKind:              "experiment",
			ExperimentID:         exp.ID,
			ProjectID:            proj.ID,
			VersionID:            repB.VersionID,
			EnvironmentID:        env.ID,
			CaseID:               caseID,
			Arm:                  "B",
			Repeat:               1,
			Slot:                 0,
			Order:                2,
			Status:               "passed",
			ContextCaptureStatus: "full",
			SystemPromptHash:     sysHashB,
			ToolsHash:            toolsHashSame,
			CostUSD:              0.0108,
			TokensIn:             2452,
			TokensOut:            210,
			DurationMS:           3250,
		},
		Artifacts: []store.RunArtifact{
			{Kind: "reply", Path: "", Blob: replyBBlob},
			{Kind: "file", Path: "report.html", Blob: reportBBlob},
			{Kind: "file", Path: "chart.svg", Blob: onlyBBlob},
			{Kind: "file", Path: "meta.json", Blob: sameBlob},
		},
		ContextTurns: []store.RunContextTurn{
			{
				TurnSeq:          1,
				SystemPromptHash: sysHashB,
				ToolsHash:        toolsHashSame,
				MessagesBlob:     msgsBlobB,
				SegmentsJSON:     string(segsB1),
				TokensIn:         2452,
				TokensCached:     1420,
				TokensOut:        210,
			},
			{
				TurnSeq:          2,
				SystemPromptHash: sysHashB,
				ToolsHash:        toolsHashSame,
				MessagesBlob:     msgsBlobB,
				SegmentsJSON:     string(segsB2),
				TokensIn:         2600,
				TokensCached:     1800,
				TokensOut:        90,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Build synchronized bundle (also verifying auto-resolution of aVer/bVer from expID).
	bundle, err := BuildSyncedDiffBundle(ctx, st, "", "", exp.ID, caseID, 1)
	if err != nil {
		t.Fatalf("BuildSyncedDiffBundle full: %v", err)
	}

	if bundle.AVersionID != repA.VersionID || bundle.BVersionID != repB.VersionID {
		t.Fatalf("auto-resolved versions mismatch: got (%s, %s)", bundle.AVersionID, bundle.BVersionID)
	}
	if len(bundle.ChangeUnits) != 6 {
		t.Fatalf("expected 6 change units, got %d", len(bundle.ChangeUnits))
	}

	// ReplyDiff assertions.
	if bundle.ReplyDiff == nil {
		t.Fatalf("expected non-nil ReplyDiff")
	}
	if bundle.ReplyDiff.ARunID != runAID || bundle.ReplyDiff.BRunID != runBID {
		t.Fatalf("ReplyDiff run IDs = (%s, %s), want (%s, %s)", bundle.ReplyDiff.ARunID, bundle.ReplyDiff.BRunID, runAID, runBID)
	}
	if len(bundle.ReplyDiff.Hunks) == 0 {
		t.Fatalf("expected non-empty ReplyDiff hunks")
	}

	// WrittenFileDiffs assertions: chart.svg (added), debug.log (removed), meta.json (unchanged), report.html (modified).
	if len(bundle.WrittenFileDiffs) != 4 {
		t.Fatalf("expected 4 WrittenFileDiffs, got %d: %+v", len(bundle.WrittenFileDiffs), bundle.WrittenFileDiffs)
	}
	wByPath := make(map[string]FileDiff, 4)
	for _, fd := range bundle.WrittenFileDiffs {
		wByPath[fd.Path] = fd
	}
	if wByPath["chart.svg"].Status != FileStatusAdded || wByPath["chart.svg"].AContent != nil || wByPath["chart.svg"].BContent == nil {
		t.Fatalf("unexpected chart.svg diff: %+v", wByPath["chart.svg"])
	}
	if wByPath["debug.log"].Status != FileStatusRemoved || wByPath["debug.log"].AContent == nil || wByPath["debug.log"].BContent != nil {
		t.Fatalf("unexpected debug.log diff: %+v", wByPath["debug.log"])
	}
	if wByPath["meta.json"].Status != FileStatusUnchanged || len(wByPath["meta.json"].Hunks) != 0 {
		t.Fatalf("unexpected meta.json diff: %+v", wByPath["meta.json"])
	}
	if wByPath["report.html"].Status != FileStatusModified || len(wByPath["report.html"].Hunks) == 0 {
		t.Fatalf("unexpected report.html diff: %+v", wByPath["report.html"])
	}

	// ContextDeltas assertions (2 turns).
	if len(bundle.ContextDeltas) != 2 {
		t.Fatalf("expected 2 ContextDeltas, got %d", len(bundle.ContextDeltas))
	}
	t1 := bundle.ContextDeltas[0]
	if t1.TurnSeq != 1 || t1.DeltaTokensIn != 42 || t1.DeltaTokensCached != 0 || t1.DeltaTokensOut != 25 {
		t.Fatalf("unexpected Turn 1 deltas: %+v", t1)
	}
	if !t1.SystemPromptChanged || t1.ToolsChanged {
		t.Fatalf("expected SystemPromptChanged=true ToolsChanged=false, got %+v", t1)
	}
	// Verify canonical ordering of segment deltas on turn 1.
	wantSegOrder := []string{"harness_system", "author_prompt", "user_input", "excluded_private"}
	if len(t1.SegmentDeltas) != len(wantSegOrder) {
		t.Fatalf("Turn 1 SegmentDeltas count = %d, want %d (%+v)", len(t1.SegmentDeltas), len(wantSegOrder), t1.SegmentDeltas)
	}
	for i, k := range wantSegOrder {
		if t1.SegmentDeltas[i].Kind != k {
			t.Errorf("Turn 1 segment[%d].Kind = %q, want %q", i, t1.SegmentDeltas[i].Kind, k)
		}
	}
	if t1.SegmentDeltas[1].DeltaBytes != 126 || t1.SegmentDeltas[1].DeltaEstTokens != 42 {
		t.Fatalf("author_prompt segment delta mismatch: %+v", t1.SegmentDeltas[1])
	}

	// Turn 2 only present on Arm B.
	t2 := bundle.ContextDeltas[1]
	if t2.TurnSeq != 2 || t2.ATokensIn != 0 || t2.BTokensIn != 2600 || t2.DeltaTokensIn != 2600 {
		t.Fatalf("unexpected Turn 2 deltas: %+v", t2)
	}

	// MetricDelta assertions.
	if math.Abs(bundle.MetricDelta["costDeltaUsd"].(float64)-(-0.0042)) > 1e-9 {
		t.Fatalf("unexpected costDeltaUsd: %v", bundle.MetricDelta["costDeltaUsd"])
	}
	if bundle.MetricDelta["durationDeltaMs"].(int64) != -1250 {
		t.Fatalf("unexpected durationDeltaMs: %v", bundle.MetricDelta["durationDeltaMs"])
	}
	if bundle.MetricDelta["tokensInDelta"].(int) != 42 || bundle.MetricDelta["tokensOutDelta"].(int) != 25 {
		t.Fatalf("unexpected token deltas: %+v", bundle.MetricDelta)
	}

	// Verify JSON serialization uses [] (never null) for array fields.
	rawJSON, err := json.Marshal(pureBundle)
	if err != nil {
		t.Fatalf("marshal SyncedDiffBundle: %v", err)
	}
	if strings.Contains(string(rawJSON), `"writtenFileDiffs":null`) || strings.Contains(string(rawJSON), `"contextDeltas":null`) {
		t.Fatalf("expected empty JSON arrays, got %s", string(rawJSON))
	}
}

func TestComputeFileDiff_BinaryAndMultiSegmentAggregation(t *testing.T) {
	pngA := []byte{0x89, 'P', 'N', 'G', 0x00, 0x01}
	pngB := []byte{0x89, 'P', 'N', 'G', 0x00, 0x02}
	fd := ComputeFileDiff("chart.png", "", "", pngA, pngB)
	if fd.Status != FileStatusModified || fd.AContent != nil || fd.BContent != nil || len(fd.Hunks) != 0 {
		t.Fatalf("unexpected binary FileDiff: %+v", fd)
	}

	// Verify multiple segments with the same kind on a single turn are summed cleanly.
	turnA := store.RunContextTurn{
		TurnSeq:      1,
		SegmentsJSON: `[{"kind":"tool_results","bytes":100,"estTokens":25},{"kind":"tool_results","bytes":50,"estTokens":15}]`,
	}
	turnB := store.RunContextTurn{
		TurnSeq:      1,
		SegmentsJSON: `[{"kind":"tool_results","bytes":220,"estTokens":55}]`,
	}
	deltas := buildContextTurnDeltas([]store.RunContextTurn{turnA}, []store.RunContextTurn{turnB})
	if len(deltas) != 1 || len(deltas[0].SegmentDeltas) != 1 {
		t.Fatalf("unexpected aggregated deltas: %+v", deltas)
	}
	sd := deltas[0].SegmentDeltas[0]
	if sd.ABytes != 150 || sd.BBytes != 220 || sd.DeltaBytes != 70 || sd.AEstTokens != 40 || sd.BEstTokens != 55 || sd.DeltaEstTokens != 15 {
		t.Fatalf("unexpected segment sum delta: %+v", sd)
	}
}

func TestComputeLineDiffHunks_RoundTripReconstruction(t *testing.T) {
	cases := []struct {
		name string
		a    string
		b    string
	}{
		{"both empty", "", ""},
		{"empty to non-empty", "", "alpha\nbeta\n"},
		{"non-empty to empty", "alpha\nbeta\n", ""},
		{"identical", "a\nb\nc\n", "a\nb\nc\n"},
		{"single line replace", "old line\n", "new line\n"},
		{"multi hunk separated by context",
			"1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n",
			"1\nTWO\n3\n4\n5\n6\n7\n8\n9\n10\nELEVEN\n12\n"},
		{"insert at start and end", "mid1\nmid2\n", "head\nmid1\nmid2\ntail\n"},
		{"complete replacement", "x\ny\nz\n", "p\nq\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hunks := ComputeLineDiffHunks(tc.a, tc.b, 2)
			rebuilt := applyHunks(t, tc.a, hunks)
			wantLines := splitLinesPreserveContent(tc.b)
			gotLines := splitLinesPreserveContent(rebuilt)
			if strings.Join(gotLines, "\n") != strings.Join(wantLines, "\n") {
				t.Fatalf("reconstructed mismatch:\ngot:  %q\nwant: %q\nhunks: %+v", gotLines, wantLines, hunks)
			}
			for _, h := range hunks {
				var aCnt, bCnt int
				for _, l := range h.Lines {
					switch l.Op {
					case DiffOpContext:
						aCnt++
						bCnt++
					case DiffOpRemove:
						aCnt++
					case DiffOpAdd:
						bCnt++
					default:
						t.Fatalf("invalid diff op %q", l.Op)
					}
				}
				if aCnt != h.ALines || bCnt != h.BLines {
					t.Fatalf("hunk line counts inconsistent: header=(%d,%d) actual=(%d,%d)", h.ALines, h.BLines, aCnt, bCnt)
				}
			}
		})
	}
}

func applyHunks(t *testing.T, aText string, hunks []DiffHunk) string {
	t.Helper()
	if len(hunks) == 0 {
		return aText
	}
	aLines := splitLinesPreserveContent(aText)
	var out []string
	curA := 1 // 1-based cursor in aLines
	for _, h := range hunks {
		if h.ALines == 0 && len(aLines) == 0 {
			for _, l := range h.Lines {
				if l.Op == DiffOpAdd {
					out = append(out, l.Text)
				}
			}
			continue
		}
		targetStart := h.AStart
		if targetStart == 0 {
			targetStart = 1
		}
		for curA < targetStart && curA <= len(aLines) {
			out = append(out, aLines[curA-1])
			curA++
		}
		for _, l := range h.Lines {
			switch l.Op {
			case DiffOpContext:
				if aLines[curA-1] != l.Text {
					t.Fatalf("context mismatch at A line %d: got %q want %q", curA, aLines[curA-1], l.Text)
				}
				out = append(out, l.Text)
				curA++
			case DiffOpRemove:
				if aLines[curA-1] != l.Text {
					t.Fatalf("remove mismatch at A line %d: got %q want %q", curA, aLines[curA-1], l.Text)
				}
				curA++
			case DiffOpAdd:
				out = append(out, l.Text)
			}
		}
	}
	for curA <= len(aLines) {
		out = append(out, aLines[curA-1])
		curA++
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

package diff

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
)

type goldenExpectedUnit struct {
	Seq          int     `json:"seq"`
	File         string  `json:"file"`
	Kind         string  `json:"kind"`
	Scope        string  `json:"scope"`
	BlockKind    string  `json:"blockKind"`
	Lang         string  `json:"lang"`
	ChangedWords int     `json:"changedWords"`
	AText        *string `json:"aText"`
	BText        *string `json:"bText"`
}

type goldenFixture struct {
	Fixture       string               `json:"fixture"`
	ExpectedUnits []goldenExpectedUnit `json:"expectedUnits"`
	Invariants    struct {
		URLMustNotSplitOnDots          string `json:"urlMustNotSplitOnDots"`
		CodeBlockMustNotSplitOnDots    string `json:"codeBlockMustNotSplitOnDots"`
		UnchangedLinesExcludedFromUnit bool   `json:"unchangedLinesExcludedFromUnits"`
	} `json:"invariants"`
}

func TestGoldenFixtureV1VsV2ChangeUnits(t *testing.T) {
	fixtureDir := filepath.Join("..", "..", "testdata", "fixtures", "diff")
	v1Bytes, err := os.ReadFile(filepath.Join(fixtureDir, "v1", "SKILL.md"))
	if err != nil {
		t.Fatalf("read v1 SKILL.md: %v", err)
	}
	v2Bytes, err := os.ReadFile(filepath.Join(fixtureDir, "v2", "SKILL.md"))
	if err != nil {
		t.Fatalf("read v2 SKILL.md: %v", err)
	}
	expRaw, err := os.ReadFile(filepath.Join(fixtureDir, "expected_change_units.json"))
	if err != nil {
		t.Fatalf("read expected_change_units.json: %v", err)
	}
	var golden goldenFixture
	if err := json.Unmarshal(expRaw, &golden); err != nil {
		t.Fatalf("unmarshal golden fixture: %v", err)
	}

	units, sentences := ComputeChangeUnits(
		map[string][]byte{"SKILL.md": v1Bytes},
		map[string][]byte{"SKILL.md": v2Bytes},
	)

	if len(units) != len(golden.ExpectedUnits) {
		b, _ := json.MarshalIndent(units, "", "  ")
		t.Fatalf("unit count mismatch: got %d, want %d\nactual units:\n%s", len(units), len(golden.ExpectedUnits), string(b))
	}

	sentByHash := make(map[string]store.Sentence, len(sentences))
	for _, s := range sentences {
		if err := store.ValidateHash(s.TextHash); err != nil {
			t.Fatalf("invalid sentence text_hash %q: %v", s.TextHash, err)
		}
		if err := store.ValidateHash(s.TextBlob); err != nil {
			t.Fatalf("invalid sentence text_blob %q: %v", s.TextBlob, err)
		}
		sentByHash[s.TextHash] = s
	}

	for i, exp := range golden.ExpectedUnits {
		got := units[i]
		if got.Seq != exp.Seq {
			t.Errorf("unit[%d].Seq = %d, want %d", i, got.Seq, exp.Seq)
		}
		if got.File != exp.File {
			t.Errorf("unit[%d].File = %q, want %q", i, got.File, exp.File)
		}
		if got.Kind != exp.Kind {
			t.Errorf("unit[%d].Kind = %q, want %q", i, got.Kind, exp.Kind)
		}
		if got.Scope != exp.Scope {
			t.Errorf("unit[%d].Scope = %q, want %q", i, got.Scope, exp.Scope)
		}
		if exp.BlockKind != "" && got.BlockKind != exp.BlockKind {
			t.Errorf("unit[%d].BlockKind = %q, want %q", i, got.BlockKind, exp.BlockKind)
		}
		if exp.Lang != "" && got.Lang != exp.Lang {
			t.Errorf("unit[%d].Lang = %q, want %q", i, got.Lang, exp.Lang)
		}
		if exp.ChangedWords != 0 && got.ChangedWords != exp.ChangedWords {
			t.Errorf("unit[%d].ChangedWords = %d, want %d", i, got.ChangedWords, exp.ChangedWords)
		}

		wantAText := ""
		if exp.AText != nil {
			wantAText = *exp.AText
		}
		wantBText := ""
		if exp.BText != nil {
			wantBText = *exp.BText
		}
		if got.AText != wantAText {
			t.Errorf("unit[%d].AText = %q, want %q", i, got.AText, wantAText)
		}
		if got.BText != wantBText {
			t.Errorf("unit[%d].BText = %q, want %q", i, got.BText, wantBText)
		}

		// Verify hashes & ranges match presence of AText/BText.
		if wantAText != "" {
			if got.ARange == "" {
				t.Errorf("unit[%d].ARange is empty", i)
			}
			if _, ok := sentByHash[got.ATextHash]; !ok {
				t.Errorf("unit[%d].ATextHash %q not indexed in sentences", i, got.ATextHash)
			}
		} else if got.ATextHash != "" {
			t.Errorf("unit[%d].ATextHash should be empty when AText is empty", i)
		}

		if wantBText != "" {
			if got.BRange == "" {
				t.Errorf("unit[%d].BRange is empty", i)
			}
			if _, ok := sentByHash[got.BTextHash]; !ok {
				t.Errorf("unit[%d].BTextHash %q not indexed in sentences", i, got.BTextHash)
			}
		} else if got.BTextHash != "" {
			t.Errorf("unit[%d].BTextHash should be empty when BText is empty", i)
		}
	}

	// Verify invariants: unchanged lines excluded, URL and code block never split.
	for _, u := range units {
		for _, unchanged := range []string{
			"name: sample-chart-skill",
			"description: Generate static HTML charts",
			"# Chart Skill Guidelines",
			golden.Invariants.URLMustNotSplitOnDots,
			golden.Invariants.CodeBlockMustNotSplitOnDots,
			"Write a single self-contained HTML report",
		} {
			if strings.Contains(u.AText, unchanged) || strings.Contains(u.BText, unchanged) {
				t.Errorf("unchanged content %q leaked into unit %+v", unchanged, u)
			}
		}
	}
}

func TestSplitSentences_ProtectsURLsCodeSpansVersionsAndKoreanEndings(t *testing.T) {
	// URL with dots must stay in a single sentence.
	urlLine := "Never run `pip install` or download packages from https://pypi.org/simple/v1.0/ during execution."
	got := SplitSentences(urlLine)
	if len(got) != 1 || got[0] != urlLine {
		t.Fatalf("URL sentence split incorrectly: %#v", got)
	}

	// Inline code with dots + multi-sentence EN/KR.
	mixed := "Write output to `report.v1.html` (e.g. using v1.2.3). 결과를 확인합니다. 임시 파일은 지워요! 계속할까요?"
	got = SplitSentences(mixed)
	want := []string{
		"Write output to `report.v1.html` (e.g. using v1.2.3).",
		"결과를 확인합니다.",
		"임시 파일은 지워요!",
		"계속할까요?",
	}
	if len(got) != len(want) {
		t.Fatalf("SplitSentences count = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("sentence[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestComputeChangeUnits_CodeBlockAndURLModificationAtomic(t *testing.T) {
	a := []byte("## Run\n\n- Fetch from https://pypi.org/simple/v1.0/ only.\n\n```python\nimport os\npath = os.path.join(\"out\", \"report.v1.html\")\n```\n")
	b := []byte("## Run\n\n- Fetch from https://pypi.org/simple/v2.0/ only.\n\n```python\nimport os\npath = os.path.join(\"dist\", \"report.v2.html\")\n```\n")

	units, _ := ComputeChangeUnits(map[string][]byte{"SKILL.md": a}, map[string][]byte{"SKILL.md": b})
	if len(units) != 2 {
		t.Fatalf("expected 2 units (1 URL modify + 1 atomic code block modify), got %d: %+v", len(units), units)
	}
	if units[0].Kind != ChangeModify || units[0].Scope != ScopeWord || units[0].ChangedWords != 1 {
		t.Fatalf("expected 1-word URL modify, got %+v", units[0])
	}
	if !strings.Contains(units[0].AText, "https://pypi.org/simple/v1.0/") || !strings.Contains(units[0].BText, "https://pypi.org/simple/v2.0/") {
		t.Fatalf("URL was damaged or split: %+v", units[0])
	}
	if units[1].Kind != ChangeModify || units[1].Scope != ScopeStructure || units[1].BlockKind != BlockCodeBlock {
		t.Fatalf("expected atomic code_block structure modify, got %+v", units[1])
	}
	if !strings.Contains(units[1].AText, `os.path.join("out", "report.v1.html")`) {
		t.Fatalf("code block was split: %+v", units[1])
	}
}

func TestComputeChangeUnits_WordVsSentenceScopeThreshold(t *testing.T) {
	a := []byte("Always validate input CSV headers before plotting a single chart.\n")
	// 3 changed words (validate->check, input->raw, plotting->rendering) -> word scope.
	b3 := []byte("Always check raw CSV headers before rendering a single chart.\n")
	// 4 changed words (validate->check, input->raw, headers->columns, plotting->rendering) -> sentence scope.
	b4 := []byte("Always check raw CSV columns before rendering a single chart.\n")

	u3, _ := ComputeChangeUnits(map[string][]byte{"p.md": a}, map[string][]byte{"p.md": b3})
	if len(u3) != 1 || u3[0].Kind != ChangeModify || u3[0].Scope != ScopeWord || u3[0].ChangedWords != 3 {
		t.Fatalf("3-word change expected modify/word(3), got %+v", u3)
	}

	u4, _ := ComputeChangeUnits(map[string][]byte{"p.md": a}, map[string][]byte{"p.md": b4})
	if len(u4) != 1 || u4[0].Kind != ChangeModify || u4[0].Scope != ScopeSentence || u4[0].ChangedWords != 4 {
		t.Fatalf("4-word change expected modify/sentence(4), got %+v", u4)
	}
}

func TestComputeChangeUnits_ParagraphPartialSentenceModifyAndBlockReorder(t *testing.T) {
	// Only sentence 2 of a 2-sentence paragraph changes by 1 word; sentence 1 must be excluded.
	a := []byte("## Rules\n\nKeep tables compact. Always verify column names before plotting.\n\n- Alpha rule.\n- Beta rule.\n- Gamma rule.\n")
	b := []byte("## Rules\n\nKeep tables compact. Always validate column names before plotting.\n\n- Gamma rule.\n- Alpha rule.\n- Beta rule.\n")

	units, _ := ComputeChangeUnits(map[string][]byte{"SKILL.md": a}, map[string][]byte{"SKILL.md": b})
	if len(units) != 2 {
		t.Fatalf("expected 2 units (1 word modify + 1 list_item reorder), got %d: %+v", len(units), units)
	}
	if units[0].Kind != ChangeModify || units[0].Scope != ScopeWord || units[0].ChangedWords != 1 ||
		units[0].AText != "Always verify column names before plotting." ||
		units[0].BText != "Always validate column names before plotting." {
		t.Fatalf("unexpected sentence modify unit: %+v", units[0])
	}
	if units[1].Kind != ChangeReorder || units[1].Scope != ScopeStructure || units[1].BlockKind != BlockListItem ||
		units[1].AText != "Gamma rule." {
		t.Fatalf("unexpected block reorder unit: %+v", units[1])
	}
}

func TestComputeChangeUnits_MultiFileAddRemoveAndFormatCRLF(t *testing.T) {
	aFiles := map[string][]byte{
		"keep.md":   []byte("Same text.\n"),
		"old.md":    []byte("Deprecated rule.\n"),
		"format.md": []byte("Line one.\n"),
	}
	bFiles := map[string][]byte{
		"keep.md":   []byte("Same text.\n"),
		"new.md":    []byte("New rule.\n"),
		"format.md": []byte("Line one.\r\n"),
	}
	units, _ := ComputeChangeUnits(aFiles, bFiles)
	if len(units) != 3 {
		t.Fatalf("expected 3 units (format, add, remove), got %d: %+v", len(units), units)
	}
	byFile := make(map[string]ChangeUnitResult)
	for _, u := range units {
		byFile[u.File] = u
	}
	if byFile["format.md"].Kind != ChangeFormat || byFile["format.md"].Scope != ScopeStructure {
		t.Fatalf("expected CRLF format unit, got %+v", byFile["format.md"])
	}
	if byFile["new.md"].Kind != ChangeAdd || byFile["new.md"].BText != "New rule." {
		t.Fatalf("expected add unit for new.md, got %+v", byFile["new.md"])
	}
	if byFile["old.md"].Kind != ChangeRemove || byFile["old.md"].AText != "Deprecated rule." {
		t.Fatalf("expected remove unit for old.md, got %+v", byFile["old.md"])
	}
}

func TestComputeAndSaveChange_PersistsAndIntegratesWithSentenceHistorySearch(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	proj, err := st.CreateProject(ctx, "hist-proj", store.ClassShareable)
	if err != nil {
		t.Fatal(err)
	}

	fixtureDir := filepath.Join("..", "..", "testdata", "fixtures", "diff")
	rep1, err := ImportPath(ctx, st, proj.ID, filepath.Join(fixtureDir, "v1"), "", "v1", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath v1: %v", err)
	}
	rep2, err := ImportPath(ctx, st, proj.ID, filepath.Join(fixtureDir, "v2"), rep1.VersionID, "v2", OriginImport, false)
	if err != nil {
		t.Fatalf("ImportPath v2: %v", err)
	}

	ch1, units1, err := ComputeAndSaveChange(ctx, st, rep1.VersionID, rep2.VersionID)
	if err != nil {
		t.Fatalf("ComputeAndSaveChange 1: %v", err)
	}
	if len(units1) != 6 {
		t.Fatalf("expected 6 change units, got %d", len(units1))
	}

	// Idempotent second call returns identical Change ID and CreatedAt.
	ch2, units2, err := ComputeAndSaveChange(ctx, st, rep1.VersionID, rep2.VersionID)
	if err != nil {
		t.Fatalf("ComputeAndSaveChange 2: %v", err)
	}
	if ch2.ID != ch1.ID || ch2.CreatedAt != ch1.CreatedAt || len(units2) != 6 {
		t.Fatalf("second ComputeAndSaveChange not idempotent: %+v vs %+v", ch2, ch1)
	}

	// Verify DB rows persisted via store.GetChange.
	gotCh, dbUnits, err := st.GetChange(ctx, rep1.VersionID, rep2.VersionID)
	if err != nil {
		t.Fatalf("GetChange: %v", err)
	}
	if gotCh.ID != ch1.ID || len(dbUnits) != 6 {
		t.Fatalf("GetChange mismatch: id=%s units=%d", gotCh.ID, len(dbUnits))
	}

	// Attach an experiment + run + verdict and verify F-24 SearchSentenceHistory hydrates CAS text blobs.
	env := store.Environment{
		ID:            store.HashBytes([]byte("env-1")),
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
	msgBlob, _, _ := st.Blobs().Put([]byte("build chart"))
	emptyBlob, _, _ := st.Blobs().Put([]byte("{}"))
	caseID := store.HashBytes([]byte("case-1"))
	if err := st.PutCase(ctx, store.Case{
		ID:             caseID,
		Suite:          "default",
		MessageBlob:    msgBlob,
		InputsManifest: emptyBlob,
		GradersBlob:    emptyBlob,
	}, proj.ID); err != nil {
		t.Fatal(err)
	}
	exp, err := st.CreateExperiment(ctx, store.Experiment{
		ProjectID:     proj.ID,
		ChangeID:      ch1.ID,
		EnvironmentID: env.ID,
		CriteriaBlob:  emptyBlob,
		RunsPerCase:   3,
		CostCap:       5.0,
	}, []string{caseID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendExperimentEvent(ctx, store.ExperimentEvent{
		ExperimentID: exp.ID,
		Status:       "completed",
		Reason:       "done",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendVerdict(ctx, store.Verdict{
		ExperimentID: exp.ID,
		CaseID:       caseID,
		GraderID:     "",
		KA:           0,
		NA:           3,
		KB:           3,
		NB:           3,
		Result:       "B wins",
		FisherP:      0.1,
	}); err != nil {
		t.Fatal(err)
	}

	hits, err := st.SearchSentenceHistory(ctx, store.SearchHistoryFilter{
		Query:     "표준 라이브러리",
		ProjectID: proj.ID,
	})
	if err != nil {
		t.Fatalf("SearchSentenceHistory: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected 1 Korean history hit, got %d (%+v)", len(hits), hits)
	}
	if hits[0].AText != "가능하면 표준 라이브러리만 사용합니다." || hits[0].BText != "반드시 표준 라이브러리만 사용합니다." {
		t.Fatalf("unexpected hydrated texts: A=%q B=%q", hits[0].AText, hits[0].BText)
	}
	if hits[0].VerdictResult != "B wins" || hits[0].Lang != LangKO {
		t.Fatalf("unexpected hit metadata: %+v", hits[0])
	}
}

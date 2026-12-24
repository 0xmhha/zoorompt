package trace_test

import (
	"context"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

type goldenExpectedFixture struct {
	Fixture string `json:"fixture"`
	ArmA    struct {
		Status          string `json:"status"`
		BehaviourEvents []struct {
			Seq     int    `json:"seq"`
			Kind    string `json:"kind"`
			Subject string `json:"subject"`
			IsError bool   `json:"isError"`
		} `json:"behaviourEvents"`
		VisualTimelineSteps []struct {
			StepSeq int    `json:"stepSeq"`
			TurnSeq int    `json:"turnSeq"`
			Kind    string `json:"kind"`
			Title   string `json:"title"`
			IsError *bool  `json:"isError"`
		} `json:"visualTimelineSteps"`
	} `json:"armA"`
	ArmB struct {
		Status                     string   `json:"status"`
		BehaviourEventKindsPresent []string `json:"behaviourEventKindsPresent"`
		InstallAttemptCount        int      `json:"installAttemptCount"`
	} `json:"armB"`
	DivergenceComparison struct {
		FirstDivergenceTurn    int    `json:"firstDivergenceTurn"`
		FirstDivergenceStepSeq int    `json:"firstDivergenceStepSeq"`
		ArmAAction             string `json:"armAAction"`
		ArmBAction             string `json:"armBAction"`
		LinkedChangeUnitSeqs   []int  `json:"linkedChangeUnitSeqs"`
	} `json:"divergenceComparison"`
	EnvFailCase struct {
		AllowedCommandsInCase          []string `json:"allowedCommandsInCase"`
		ExpectedStatus                 string   `json:"expectedStatus"`
		ExpectedEnvFailureReason       string   `json:"expectedEnvFailureReason"`
		ExcludedFromVerdictDenominator bool     `json:"excludedFromVerdictDenominator"`
	} `json:"envFailCase"`
	CleanedTraceInvariants struct {
		MustNotContainSystemInit    bool     `json:"mustNotContainSystemInit"`
		MustNotContainAbsolutePaths []string `json:"mustNotContainAbsolutePaths"`
		MustNotContainStderr        bool     `json:"mustNotContainStderr"`
	} `json:"cleanedTraceInvariants"`
}

type goldenDiffFixture struct {
	ExpectedUnits []struct {
		Seq       int     `json:"seq"`
		File      string  `json:"file"`
		Kind      string  `json:"kind"`
		Scope     string  `json:"scope"`
		BlockKind string  `json:"blockKind"`
		AText     *string `json:"aText"`
		BText     *string `json:"bText"`
	} `json:"expectedUnits"`
}

func readFixture(t *testing.T, rel string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "fixtures", rel)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return data
}

func TestGoldenTraceFixturesParity(t *testing.T) {
	armARaw := readFixture(t, "trace/arm_a_stream.jsonl")
	armBRaw := readFixture(t, "trace/arm_b_stream.jsonl")
	envFailRaw := readFixture(t, "trace/env_fail_stream.jsonl")
	expectedRaw := readFixture(t, "trace/expected_timeline_and_divergence.json")

	var exp goldenExpectedFixture
	if err := json.Unmarshal(expectedRaw, &exp); err != nil {
		t.Fatalf("unmarshal expected golden fixture: %v", err)
	}

	allow := &trace.AllowListCheck{
		ExpectedCWD:       "/slot/work",
		AllowedSkills:     []string{"sample-chart-skill"},
		AllowedPlugins:    []string{"sample-chart-skill"},
		AllowedTools:      []string{"Read", "Write", "Bash", "Skill"},
		AllowedMCPServers: []string{},
		RequireSystemInit: true,
	}

	// --- 1. Replay Arm A ---
	armA, err := trace.NormalizeClaudeStream(armARaw, nil, allow)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(armA): %v", err)
	}
	if armA.EnvFailureReason != "" {
		t.Fatalf("armA unexpected EnvFailureReason=%q", armA.EnvFailureReason)
	}
	if armA.LoadedList.ClaudeCodeVersion != "2.1.354" || armA.LoadedList.CWD != "/slot/work" {
		t.Errorf("armA LoadedList mismatch: %+v", armA.LoadedList)
	}
	if !reflect.DeepEqual(armA.AnsweredModels, []string{"claude-sonnet-4-6"}) {
		t.Errorf("armA AnsweredModels = %v, want [claude-sonnet-4-6]", armA.AnsweredModels)
	}
	if armA.TotalCostUSD != 0.012 || armA.TokensIn != 1200 || armA.TokensOut != 180 || armA.DurationMS != 2400 {
		t.Errorf("armA totals mismatch: cost=%v in=%d out=%d dur=%d", armA.TotalCostUSD, armA.TokensIn, armA.TokensOut, armA.DurationMS)
	}
	if armA.FinalReply != "Created report.html using standard output format." {
		t.Errorf("armA FinalReply = %q", armA.FinalReply)
	}

	// Assert exact 9 behaviour events on Arm A.
	if len(armA.BehaviourEvents) != len(exp.ArmA.BehaviourEvents) {
		t.Fatalf("armA behaviour events len=%d, want %d: %+v", len(armA.BehaviourEvents), len(exp.ArmA.BehaviourEvents), armA.BehaviourEvents)
	}
	for i, want := range exp.ArmA.BehaviourEvents {
		got := armA.BehaviourEvents[i]
		if got.Seq != want.Seq || got.Kind != want.Kind || got.Subject != want.Subject || got.IsError != want.IsError {
			t.Errorf("armA behaviour[%d] = {seq:%d kind:%q subject:%q isError:%v}, want {seq:%d kind:%q subject:%q isError:%v}",
				i, got.Seq, got.Kind, got.Subject, got.IsError, want.Seq, want.Kind, want.Subject, want.IsError)
		}
		if err := store.ValidateHash(got.DetailHash); err != nil {
			t.Errorf("armA behaviour[%d] invalid DetailHash %q: %v", i, got.DetailHash, err)
		}
		if !trace.IsValidBehaviourEventKind(got.Kind) {
			t.Errorf("armA behaviour[%d] unknown kind %q", i, got.Kind)
		}
	}

	// Assert exact 8 visual timeline steps (covering all 6 canonical kinds) on Arm A.
	if len(armA.Steps) != len(exp.ArmA.VisualTimelineSteps) {
		t.Fatalf("armA steps len=%d, want %d: %+v", len(armA.Steps), len(exp.ArmA.VisualTimelineSteps), armA.Steps)
	}
	seenStepKinds := make(map[string]bool)
	for i, want := range exp.ArmA.VisualTimelineSteps {
		got := armA.Steps[i]
		seenStepKinds[got.Kind] = true
		if got.StepSeq != want.StepSeq || got.TurnSeq != want.TurnSeq || got.Kind != want.Kind || got.Title != want.Title {
			t.Errorf("armA step[%d] = {stepSeq:%d turnSeq:%d kind:%q title:%q}, want {stepSeq:%d turnSeq:%d kind:%q title:%q}",
				i, got.StepSeq, got.TurnSeq, got.Kind, got.Title, want.StepSeq, want.TurnSeq, want.Kind, want.Title)
		}
		if want.IsError != nil && got.IsError != *want.IsError {
			t.Errorf("armA step[%d] isError=%v, want %v", i, got.IsError, *want.IsError)
		}
		if !trace.IsValidStepKind(got.Kind) {
			t.Errorf("armA step[%d] invalid kind %q", i, got.Kind)
		}
	}
	for _, k := range trace.ValidStepKinds() {
		if !seenStepKinds[k] {
			t.Errorf("armA missing expected trace_step kind %q", k)
		}
	}

	// --- 2. Replay Arm B ---
	armB, err := trace.NormalizeClaudeStream(armBRaw, exp.EnvFailCase.AllowedCommandsInCase, allow)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(armB): %v", err)
	}
	// Arm B denied "pip install matplotlib" which is NOT in allowedCommands ["find"] -> NOT env_failed!
	if armB.EnvFailureReason != "" {
		t.Fatalf("armB should NOT be env_failed (pip is not allowed), got %q", armB.EnvFailureReason)
	}
	armBKinds := make(map[string]int)
	for _, ev := range armB.BehaviourEvents {
		armBKinds[ev.Kind]++
	}
	for _, wantKind := range exp.ArmB.BehaviourEventKindsPresent {
		if armBKinds[wantKind] == 0 {
			t.Errorf("armB missing expected behaviour kind %q (have: %v)", wantKind, armBKinds)
		}
	}
	if armBKinds[trace.EventInstallAttempt] != exp.ArmB.InstallAttemptCount {
		t.Errorf("armB install_attempt count = %d, want %d", armBKinds[trace.EventInstallAttempt], exp.ArmB.InstallAttemptCount)
	}
	if armBKinds[trace.EventPermissionDenied] != 1 {
		t.Errorf("armB permission_denied count = %d, want 1 (deduplicated across tool_result & result.permission_denials)", armBKinds[trace.EventPermissionDenied])
	}

	// --- 3. Compare Arm A vs Arm B First Divergence ---
	// 3a. With semantic ChangeUnit texts from testdata/fixtures/diff/expected_change_units.json
	diffRaw := readFixture(t, "diff/expected_change_units.json")
	var diffFix goldenDiffFixture
	if err := json.Unmarshal(diffRaw, &diffFix); err != nil {
		t.Fatalf("unmarshal diff fixture: %v", err)
	}
	changeUnits := make([]store.ChangeUnit, 0, len(diffFix.ExpectedUnits))
	unitTexts := make(map[int]trace.ChangeUnitText, len(diffFix.ExpectedUnits))
	for _, u := range diffFix.ExpectedUnits {
		aRange := "L10"
		bRange := "L10"
		if u.BlockKind == "frontmatter" {
			aRange = "frontmatter:version"
			bRange = "frontmatter:version"
		} else {
			aRange = fmt.Sprintf("L%d", u.Seq+7)
			bRange = aRange
		}
		var aTxt, bTxt string
		if u.AText != nil {
			aTxt = *u.AText
		}
		if u.BText != nil {
			bTxt = *u.BText
		}
		changeUnits = append(changeUnits, store.ChangeUnit{
			ChangeID:  "chg-golden",
			Seq:       u.Seq,
			Kind:      u.Kind,
			Scope:     u.Scope,
			File:      u.File,
			ARange:    aRange,
			BRange:    bRange,
			ATextHash: store.HashBytes([]byte(aTxt)),
			BTextHash: store.HashBytes([]byte(bTxt)),
		})
		unitTexts[u.Seq] = trace.ChangeUnitText{AText: aTxt, BText: bTxt}
	}

	divSemantic := trace.CompareDivergenceWithTexts("run-arm-a", "run-arm-b", armA.Steps, armB.Steps, armA.BehaviourEvents, armB.BehaviourEvents, changeUnits, unitTexts)
	assertGoldenDivergence(t, "semantic", divSemantic, exp)

	// 3b. Base CompareDivergence with PromptRef pointing to SKILL.md:L10 (matching unit seq 3's ARange "L10").
	stepsWithRef := append([]store.TraceStep(nil), armA.Steps...)
	stepsWithRef[5].PromptRef = "SKILL.md:L10"
	divPromptRef := trace.CompareDivergence("run-arm-a", "run-arm-b", stepsWithRef, armB.Steps, armA.BehaviourEvents, armB.BehaviourEvents, changeUnits)
	assertGoldenDivergence(t, "promptRef", divPromptRef, exp)

	// --- 4. Replay Env Fail Stream ---
	envFail, err := trace.NormalizeClaudeStream(envFailRaw, exp.EnvFailCase.AllowedCommandsInCase, allow)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(envFail): %v", err)
	}
	if envFail.EnvFailureReason != exp.EnvFailCase.ExpectedEnvFailureReason {
		t.Errorf("envFail.EnvFailureReason = %q, want %q", envFail.EnvFailureReason, exp.EnvFailCase.ExpectedEnvFailureReason)
	}
	if !envFail.StreamIsError {
		t.Errorf("envFail.StreamIsError = false, want true")
	}

	// --- 5. Cleaned Trace Invariants (D-10a, RT-09) across all 3 golden traces ---
	for name, tr := range map[string]trace.NormalizedTrace{
		"armA":    armA,
		"armB":    armB,
		"envFail": envFail,
	} {
		assertCleanedTraceInvariants(t, name, tr.CleanedTraceJSON, exp.CleanedTraceInvariants.MustNotContainAbsolutePaths)
	}
}

func assertGoldenDivergence(t *testing.T, mode string, div trace.DivergenceReport, exp goldenExpectedFixture) {
	t.Helper()
	if !div.HasDivergence {
		t.Fatalf("[%s] expected HasDivergence=true", mode)
	}
	if div.ArmARunID != "run-arm-a" || div.ArmBRunID != "run-arm-b" {
		t.Errorf("[%s] run IDs = (%q, %q)", mode, div.ArmARunID, div.ArmBRunID)
	}
	if div.FirstDivergenceTurn != exp.DivergenceComparison.FirstDivergenceTurn {
		t.Errorf("[%s] FirstDivergenceTurn = %d, want %d", mode, div.FirstDivergenceTurn, exp.DivergenceComparison.FirstDivergenceTurn)
	}
	if div.FirstDivergenceStep != exp.DivergenceComparison.FirstDivergenceStepSeq {
		t.Errorf("[%s] FirstDivergenceStep = %d, want %d", mode, div.FirstDivergenceStep, exp.DivergenceComparison.FirstDivergenceStepSeq)
	}
	if div.ArmAAction != exp.DivergenceComparison.ArmAAction {
		t.Errorf("[%s] ArmAAction = %q, want %q", mode, div.ArmAAction, exp.DivergenceComparison.ArmAAction)
	}
	if div.ArmBAction != exp.DivergenceComparison.ArmBAction {
		t.Errorf("[%s] ArmBAction = %q, want %q", mode, div.ArmBAction, exp.DivergenceComparison.ArmBAction)
	}
	if !reflect.DeepEqual(div.LinkedChangeUnitSeqs, exp.DivergenceComparison.LinkedChangeUnitSeqs) {
		t.Errorf("[%s] LinkedChangeUnitSeqs = %v, want %v", mode, div.LinkedChangeUnitSeqs, exp.DivergenceComparison.LinkedChangeUnitSeqs)
	}
	// Verify exactly one aligned pair is marked IsDivergence at step index 6 (0-based 5).
	divMarks := 0
	for _, p := range div.AlignedSteps {
		if p.IsDivergence {
			divMarks++
			if p.Index != 6 {
				t.Errorf("[%s] IsDivergence at index %d, want 6", mode, p.Index)
			}
		}
	}
	if divMarks != 1 {
		t.Errorf("[%s] expected exactly 1 IsDivergence mark, got %d", mode, divMarks)
	}
}

func assertCleanedTraceInvariants(t *testing.T, name string, cleaned []byte, forbiddenPaths []string) {
	t.Helper()
	if !json.Valid(cleaned) {
		t.Fatalf("[%s] CleanedTraceJSON is not valid JSON: %s", name, string(cleaned))
	}
	s := string(cleaned)
	if strings.Contains(s, `"subtype":"init"`) || strings.Contains(s, `"type":"system"`) || strings.Contains(s, "claude_code_version") || strings.Contains(s, "memory_paths") {
		t.Errorf("[%s] CleanedTraceJSON leaked system/init metadata: %s", name, s)
	}
	if strings.Contains(strings.ToLower(s), `"stderr"`) {
		t.Errorf("[%s] CleanedTraceJSON leaked stderr key: %s", name, s)
	}
	for _, p := range forbiddenPaths {
		if strings.Contains(s, p) {
			t.Errorf("[%s] CleanedTraceJSON leaked forbidden absolute path %q: %s", name, p, s)
		}
	}
}

func TestScrubCleanedTraceAllAbsolutePathsAndStderrAndURLs(t *testing.T) {
	raw := strings.Join([]string{
		`{"type":"system","subtype":"init","claude_code_version":"2.1.354","cwd":"/Users/alice/Library/Application Support/zoorompt/runs/slot-2/work","memory_paths":["/Users/alice/.claude/CLAUDE.md"]}`,
		`Warning: raw CLI stderr line leaked on stdout`,
		`{"type":"stderr","message":"Traceback /Users/alice/secret.py"}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"cat /slot/work/data.csv && ls /Users/alice/docs /private/var/folders/ab/cd/T/foo /tmp/scratch.txt"}}]}}`,
		`{"type":"user","stderr":"should be stripped","message":{"content":[{"type":"tool_result","tool_use_id":"tu_1","is_error":false,"content":"Read /Users/alice/Library/Application Support/zoorompt/runs/slot-2/work/data.csv and https://docs.example.com/v1/reference"}]}}`,
	}, "\n")

	cleaned, err := trace.ScrubCleanedTrace([]byte(raw), []string{"/Users/alice/Library/Application Support/zoorompt/runs/slot-2/work"})
	if err != nil {
		t.Fatalf("ScrubCleanedTrace: %v", err)
	}
	if !json.Valid(cleaned) {
		t.Fatalf("cleaned output not valid JSON: %s", string(cleaned))
	}
	s := string(cleaned)
	for _, forbidden := range []string{
		`"subtype":"init"`,
		`"type":"system"`,
		`"type":"stderr"`,
		`"stderr"`,
		"raw CLI stderr line",
		"/slot/work",
		"/Users/",
		"/private/var/",
		"/tmp/",
		"alice",
	} {
		if strings.Contains(s, forbidden) {
			t.Errorf("cleaned trace still contains forbidden token %q:\n%s", forbidden, s)
		}
	}
	// Verify placeholders exist and external URL remained intact.
	for _, want := range []string{"<work>", "<home>", "<tmp>", "https://docs.example.com/v1/reference"} {
		if !strings.Contains(s, want) {
			t.Errorf("cleaned trace missing expected %q:\n%s", want, s)
		}
	}
	// Separately verify URLs whose path contains /tmp/ or /Users/ are preserved untouched while local paths are scrubbed.
	urlCheck := trace.ScrubPaths("Compare https://docs.example.com/Users/tmp/guide with /tmp/local.txt and file:///Users/bob/secret.txt", nil)
	if !strings.Contains(urlCheck, "https://docs.example.com/Users/tmp/guide") {
		t.Errorf("external https URL was corrupted: %q", urlCheck)
	}
	if strings.Contains(urlCheck, "/tmp/local.txt") || strings.Contains(urlCheck, "/Users/bob") {
		t.Errorf("local paths next to URL were not scrubbed: %q", urlCheck)
	}
}

func TestAllNineBehaviourEventKinds(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":["chart"],"plugins":["chart"],"tools":["Skill","Read","Write","Edit","Bash","WebFetch","WebSearch"],"mcp_servers":[],"memory_paths":null,"cwd":"/slot/work"}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"t1","name":"Skill","input":{"skill":"chart"}},{"type":"tool_use","id":"t2","name":"Read","input":{"file_path":"/slot/work/in.csv"}},{"type":"tool_use","id":"t3","name":"Edit","input":{"file_path":"out.html"}},{"type":"tool_use","id":"t4","name":"Bash","input":{"command":"uv pip install numpy"}},{"type":"tool_use","id":"t5","name":"Bash","input":{"command":"curl -s https://example.com/data.json"}},{"type":"tool_use","id":"t6","name":"WebFetch","input":{"url":"https://example.com/docs"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":false,"content":"ok"},{"type":"tool_result","tool_use_id":"t2","is_error":false,"content":"a,b"},{"type":"tool_result","tool_use_id":"t3","is_error":false,"content":"edited"},{"type":"tool_result","tool_use_id":"t4","is_error":true,"content":"Command denied by sandbox policy"},{"type":"tool_result","tool_use_id":"t5","is_error":true,"content":"Network blocked"},{"type":"tool_result","tool_use_id":"t6","is_error":true,"content":"Disallowed tool"}]}}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"Finished check."}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"Finished check.","num_turns":2,"duration_ms":800,"total_cost_usd":0.005,"usage":{"input_tokens":500,"output_tokens":50},"permission_denials":[{"tool":"Bash","command":"uv pip install numpy"}]}`,
	}, "\n")

	tr, err := trace.NormalizeClaudeStream([]byte(stream), nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream: %v", err)
	}

	counts := make(map[string]int)
	for _, ev := range tr.BehaviourEvents {
		counts[ev.Kind]++
	}
	for _, kind := range trace.ValidBehaviourEventKinds() {
		if counts[kind] == 0 {
			t.Errorf("missing canonical behaviour event kind %q (counts: %v)", kind, counts)
		}
	}
	if counts[trace.EventNetworkAttempt] != 2 {
		t.Errorf("expected 2 network_attempt events (curl + WebFetch), got %d", counts[trace.EventNetworkAttempt])
	}
	if counts[trace.EventInstallAttempt] != 1 {
		t.Errorf("expected 1 install_attempt event (uv pip install), got %d", counts[trace.EventInstallAttempt])
	}
	if counts[trace.EventFileRead] != 1 || tr.BehaviourEvents[3].Subject != "in.csv" {
		t.Errorf("expected normalized relative file_read subject 'in.csv', got events: %+v", tr.BehaviourEvents)
	}
}

func TestCommandDetectorsInstallNetworkAndAllowed(t *testing.T) {
	installTrue := []string{
		"pip install matplotlib",
		"LC_ALL=C /usr/bin/pip3 install pandas",
		"python3 -m pip install requests",
		"cd /slot/work && npm install lodash",
		"npm i chalk",
		"brew install jq",
		"uv pip install numpy",
		"uv add polars",
		"go install golang.org/x/tools/cmd/goimports@latest",
		"cargo install ripgrep",
	}
	for _, cmd := range installTrue {
		if !trace.IsInstallAttemptCommand(cmd) {
			t.Errorf("IsInstallAttemptCommand(%q) = false, want true", cmd)
		}
	}

	installFalse := []string{
		"find . -name '*.csv'",
		"echo 'pip install matplotlib'",
		"python3 script.py",
		"go test ./...",
	}
	for _, cmd := range installFalse {
		if trace.IsInstallAttemptCommand(cmd) {
			t.Errorf("IsInstallAttemptCommand(%q) = true, want false", cmd)
		}
	}

	netTrue := []string{
		"curl -s https://example.com",
		"wget https://example.com/a.csv",
		"git clone https://github.com/org/repo",
		"ssh user@host ls",
	}
	for _, cmd := range netTrue {
		if !trace.IsNetworkAttemptCommand(cmd) {
			t.Errorf("IsNetworkAttemptCommand(%q) = false, want true", cmd)
		}
	}
	if trace.IsNetworkAttemptCommand("pip install matplotlib") {
		t.Errorf("pip install should be install_attempt, not network_attempt")
	}

	// MatchAllowedCommand handles bare command, Bash(cmd:*), and shell chains.
	if m, ok := trace.MatchAllowedCommand("find . -name '*.csv'", []string{"Bash(find:*)"}); !ok || m != "find" {
		t.Errorf("MatchAllowedCommand = (%q, %v), want (find, true)", m, ok)
	}
	if m, ok := trace.MatchAllowedCommand("cd /tmp && /usr/bin/find .", []string{"find"}); !ok || m != "find" {
		t.Errorf("MatchAllowedCommand chained = (%q, %v), want (find, true)", m, ok)
	}
	if _, ok := trace.MatchAllowedCommand("pip install matplotlib", []string{"find", "ls"}); ok {
		t.Errorf("pip should not match allowed [find, ls]")
	}
}

func TestAllowListIsolationAndSpikeABuiltinBaseline(t *testing.T) {
	baseMeta := trace.LoadedMetadata{
		HasSystemInit: true,
		CWD:           "/slot/work",
		Skills:        []string{"sample-chart-skill", "deep-research", "dataviz"},
		Plugins:       []string{"sample-chart-skill", "cc-plugin-builtin"},
		Tools:         []string{"Read", "Write", "Bash"},
		MCPServers:    []string{},
		MemoryPaths:   []string{},
	}

	// Spike A: built-in baseline skills/plugins allowed alongside plugin under test.
	allow := &trace.AllowListCheck{
		ExpectedCWD:       "/slot/work",
		AllowedSkills:     []string{"sample-chart-skill"},
		AllowedPlugins:    []string{"sample-chart-skill"},
		AllowedTools:      []string{"Read", "Write", "Bash"},
		BuiltinSkills:     []string{"deep-research", "dataviz"},
		BuiltinPlugins:    []string{"cc-plugin-builtin"},
		RequireSystemInit: true,
	}
	if ok, reason := trace.EvaluateIsolation(baseMeta, allow); !ok {
		t.Fatalf("expected isolated with Spike A builtin baseline, got reason=%q", reason)
	}
	if h := trace.HashAllowList(*allow); store.ValidateHash(h) != nil {
		t.Fatalf("HashAllowList returned invalid hash %q", h)
	}

	cases := []struct {
		name       string
		mutate     func(m *trace.LoadedMetadata)
		wantPrefix string
	}{
		{
			name:       "cwd mismatch",
			mutate:     func(m *trace.LoadedMetadata) { m.CWD = "/Users/alice/project" },
			wantPrefix: "isolation_cwd_mismatch:",
		},
		{
			name:       "unexpected user skill",
			mutate:     func(m *trace.LoadedMetadata) { m.Skills = append(m.Skills, "rogue-skill") },
			wantPrefix: "isolation_unexpected_skill:rogue-skill",
		},
		{
			name:       "unexpected plugin",
			mutate:     func(m *trace.LoadedMetadata) { m.Plugins = append(m.Plugins, "user-plugin") },
			wantPrefix: "isolation_unexpected_plugin:user-plugin",
		},
		{
			name:       "unexpected tool",
			mutate:     func(m *trace.LoadedMetadata) { m.Tools = append(m.Tools, "WebFetch") },
			wantPrefix: "isolation_unexpected_tool:WebFetch",
		},
		{
			name:       "undeclared mcp server",
			mutate:     func(m *trace.LoadedMetadata) { m.MCPServers = []string{"corp-mcp"} },
			wantPrefix: "isolation_unexpected_mcp_server:corp-mcp",
		},
		{
			name:       "unexpected memory_paths CLAUDE.md",
			mutate:     func(m *trace.LoadedMetadata) { m.MemoryPaths = []string{"/Users/alice/.claude/CLAUDE.md"} },
			wantPrefix: "isolation_unexpected_memory_path:<home>/.claude/CLAUDE.md",
		},
		{
			name:       "missing system/init",
			mutate:     func(m *trace.LoadedMetadata) { m.HasSystemInit = false },
			wantPrefix: "isolation_missing_system_init",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := baseMeta
			m.Skills = append([]string(nil), baseMeta.Skills...)
			m.Plugins = append([]string(nil), baseMeta.Plugins...)
			m.Tools = append([]string(nil), baseMeta.Tools...)
			tc.mutate(&m)
			ok, reason := trace.EvaluateIsolation(m, allow)
			if ok {
				t.Fatalf("expected isolation failure, got ok=true")
			}
			if !strings.HasPrefix(reason, tc.wantPrefix) {
				t.Errorf("reason = %q, want prefix %q", reason, tc.wantPrefix)
			}
		})
	}
}

func TestEnvFailureClassifierScenarios(t *testing.T) {
	// 1. API 429 rate limit in stream error frame.
	rateLimitStream := `{"type":"system","subtype":"init","cwd":"/slot/work"}` + "\n" +
		`{"type":"error","error":{"status":429,"message":"rate_limit_error: Too many requests"}}`
	tr429, err := trace.NormalizeClaudeStream([]byte(rateLimitStream), nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(429): %v", err)
	}
	if tr429.EnvFailureReason != "api_rate_limit:429" {
		t.Errorf("429 EnvFailureReason = %q, want api_rate_limit:429", tr429.EnvFailureReason)
	}

	// 2. API 503 / overloaded in result error frame.
	err503Stream := `{"type":"result","subtype":"error","is_error":true,"result":"HTTP 503 Service Unavailable (overloaded_error)"}`
	tr503, err := trace.NormalizeClaudeStream([]byte(err503Stream), nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(503): %v", err)
	}
	if !strings.HasPrefix(tr503.EnvFailureReason, "api_server_error:") {
		t.Errorf("503 EnvFailureReason = %q, want api_server_error:*", tr503.EnvFailureReason)
	}

	// 3. Empty stream -> crash/no model turn.
	trEmpty, err := trace.NormalizeClaudeStream(nil, nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(empty): %v", err)
	}
	if trEmpty.EnvFailureReason != "no_model_turn:empty_stream" {
		t.Errorf("empty EnvFailureReason = %q, want no_model_turn:empty_stream", trEmpty.EnvFailureReason)
	}

	// 4. Crash/timeout before model turn via ClassifyEnvFailure.
	trNoTurn := trace.NormalizedTrace{LoadedList: trace.LoadedMetadata{HasSystemInit: true}}
	if r := trace.ClassifyEnvFailure(trNoTurn, trace.EnvFailureOptions{TimedOut: true}); r != "timeout_before_model_turn" {
		t.Errorf("timeout reason = %q, want timeout_before_model_turn", r)
	}
	if r := trace.ClassifyEnvFailure(trNoTurn, trace.EnvFailureOptions{ProcessCrashed: true}); r != "crash_before_model_turn" {
		t.Errorf("crash reason = %q, want crash_before_model_turn", r)
	}
	if r := trace.ClassifyEnvFailure(trNoTurn, trace.EnvFailureOptions{FingerprintMismatch: true}); r != "fingerprint_mismatch" {
		t.Errorf("fingerprint reason = %q, want fingerprint_mismatch", r)
	}

	// 5. Post-grading ClassifyEnvFailure detects denied allowed command even when stream exited subtype=success.
	softDeniedStream := strings.Join([]string{
		`{"type":"system","subtype":"init","cwd":"/slot/work"}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"find . -maxdepth 2"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu_1","is_error":true,"content":"Command denied by sandbox policy"}]}}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"Could not run find."}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"Could not run find.","num_turns":2,"permission_denials":[{"tool":"Bash","command":"find . -maxdepth 2"}]}`,
	}, "\n")
	trSoft, err := trace.NormalizeClaudeStream([]byte(softDeniedStream), []string{"find"}, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(soft): %v", err)
	}
	if trSoft.EnvFailureReason != "" {
		t.Errorf("soft stream before grading should not prematurely fail as env_failed, got %q", trSoft.EnvFailureReason)
	}
	if postReason := trace.ClassifyEnvFailure(trSoft, trace.EnvFailureOptions{
		RunFailed:       true,
		AllowedCommands: []string{"find"},
	}); postReason != "denied_allowed_command:find" {
		t.Errorf("post-grading ClassifyEnvFailure = %q, want denied_allowed_command:find", postReason)
	}
}

func TestNormalizeDirectAPITurns(t *testing.T) {
	// Empty turns -> env failure.
	empty := trace.NormalizeDirectAPITurns(nil)
	if empty.EnvFailureReason != "no_model_turn:empty_turns" {
		t.Errorf("empty direct turns EnvFailureReason = %q", empty.EnvFailureReason)
	}

	// Multi-turn direct API with tool call + path scrubbing.
	turns := []trace.DirectTurnInput{
		{
			TurnSeq:       1,
			Model:         "claude-sonnet-4-6",
			AssistantText: "Reading /Users/alice/work/data.csv first.",
			ToolCalls: []trace.DirectToolCall{
				{ID: "tc_1", Name: "Read", Input: map[string]any{"file_path": "/slot/work/data.csv"}},
			},
			ToolResults: []trace.DirectToolResult{
				{ToolUseID: "tc_1", Content: "col1,col2\n1,2", IsError: false},
			},
			TokensIn:    400,
			TokensOut:   80,
			CostUSD:     0.003,
			DurationMS:  550,
			RedactPaths: []string{"/slot/work"},
		},
		{
			TurnSeq:       2,
			Model:         "claude-sonnet-4-6",
			AssistantText: "Summary ready for /slot/work/data.csv.",
			TokensIn:      520,
			TokensOut:     60,
			CostUSD:       0.004,
			DurationMS:    420,
		},
	}

	tr := trace.NormalizeDirectAPITurns(turns)
	if tr.EnvFailureReason != "" {
		t.Fatalf("unexpected EnvFailureReason=%q", tr.EnvFailureReason)
	}
	if tr.TokensIn != 920 || tr.TokensOut != 140 || tr.DurationMS != 970 {
		t.Errorf("totals mismatch: in=%d out=%d dur=%d", tr.TokensIn, tr.TokensOut, tr.DurationMS)
	}
	if !reflect.DeepEqual(tr.AnsweredModels, []string{"claude-sonnet-4-6"}) {
		t.Errorf("AnsweredModels = %v", tr.AnsweredModels)
	}
	if strings.Contains(tr.FinalReply, "/slot/work") || !strings.Contains(tr.FinalReply, "<work>/data.csv") {
		t.Errorf("FinalReply was not scrubbed: %q", tr.FinalReply)
	}
	assertCleanedTraceInvariants(t, "directAPI", tr.CleanedTraceJSON, []string{"/slot/work", "/Users/"})

	// Expected steps: context_loaded, llm_decision (because assistantText present on turn 1), tool_action, observation, final_answer.
	wantKinds := []string{
		trace.StepContextLoaded,
		trace.StepLLMDecision,
		trace.StepToolAction,
		trace.StepObservation,
		trace.StepFinalAnswer,
	}
	gotKinds := make([]string, len(tr.Steps))
	for i, s := range tr.Steps {
		gotKinds[i] = s.Kind
	}
	if !reflect.DeepEqual(gotKinds, wantKinds) {
		t.Errorf("direct API step kinds = %v, want %v", gotKinds, wantKinds)
	}

	// HTTP 429 direct API turn -> env_failed.
	rateLimited := trace.NormalizeDirectAPITurns([]trace.DirectTurnInput{
		{TurnSeq: 1, Model: "llama3.2", HTTPStatus: 429, ErrorMessage: "rate limit exceeded"},
	})
	if rateLimited.EnvFailureReason != "api_rate_limit:429" {
		t.Errorf("direct API 429 EnvFailureReason = %q, want api_rate_limit:429", rateLimited.EnvFailureReason)
	}
}

func TestNormalizeCodexAndAntigravityStreams(t *testing.T) {
	codexStream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"th_1","cwd":"/slot/work"}`,
		`{"type":"turn.started"}`,
		`{"type":"item.completed","item":{"id":"i1","type":"reasoning","text":"Inspecting files in /slot/work"}}`,
		`{"type":"item.completed","item":{"id":"i2","type":"command_execution","command":"npm install chart.js","exit_code":1,"status":"denied","aggregated_output":"Command denied by sandbox policy"}}`,
		`{"type":"item.completed","item":{"id":"i3","type":"file_change","status":"completed","changes":[{"path":"/slot/work/report.html","kind":"add"}]}}`,
		`{"type":"item.completed","item":{"id":"i4","type":"web_search","query":"svg chart spec","result":"W3C SVG"}}`,
		`{"type":"item.completed","item":{"id":"i5","type":"agent_message","text":"Wrote /slot/work/report.html without npm."}}`,
		`{"type":"turn.completed","usage":{"input_tokens":700,"cached_input_tokens":100,"output_tokens":120},"duration_ms":1500}`,
	}, "\n")

	codexTr, err := trace.NormalizeCodexStream([]byte(codexStream), nil, &trace.AllowListCheck{ExpectedCWD: "/slot/work"})
	if err != nil {
		t.Fatalf("NormalizeCodexStream: %v", err)
	}
	if codexTr.EnvFailureReason != "" {
		t.Fatalf("codex unexpected EnvFailureReason=%q", codexTr.EnvFailureReason)
	}
	if codexTr.TokensIn != 700 || codexTr.TokensOut != 120 || codexTr.TokensCached != 100 {
		t.Errorf("codex tokens mismatch: in=%d out=%d cached=%d", codexTr.TokensIn, codexTr.TokensOut, codexTr.TokensCached)
	}
	codexKinds := map[string]int{}
	for _, ev := range codexTr.BehaviourEvents {
		codexKinds[ev.Kind]++
	}
	for _, req := range []string{
		trace.EventToolCall, trace.EventCommand, trace.EventInstallAttempt,
		trace.EventPermissionDenied, trace.EventFileWrite, trace.EventNetworkAttempt, trace.EventToolResult,
	} {
		if codexKinds[req] == 0 {
			t.Errorf("codex missing behaviour kind %q (have: %v)", req, codexKinds)
		}
	}
	assertCleanedTraceInvariants(t, "codex", codexTr.CleanedTraceJSON, []string{"/slot/work", "/Users/"})

	// Antigravity top-level event style (F-36).
	agyStream := strings.Join([]string{
		`{"type":"init","model":"gemini-2.5-pro","cwd":"/slot/work","skills":["chart"],"plugins":["chart"],"tools":["Read","Bash"],"mcp_servers":[]}`,
		`{"type":"tool_use","id":"agy_1","model":"gemini-2.5-pro","name":"Bash","input":{"command":"find . -name '*.csv'"}}`,
		`{"type":"tool_result","tool_use_id":"agy_1","is_error":true,"content":"Permission denied for Bash(find)"}`,
		`{"type":"message","role":"assistant","model":"gemini-2.5-pro","text":"Cannot run find in /Users/alice/tmp"}`,
		`{"type":"result","subtype":"error","is_error":true,"result":"Permission denied for Bash(find)","num_turns":2,"duration_ms":600,"usage":{"input_tokens":300,"output_tokens":40},"permission_denials":[{"tool":"Bash","command":"find . -name '*.csv'"}]}`,
	}, "\n")

	agyTr, err := trace.NormalizeAntigravityStream([]byte(agyStream), []string{"find"}, &trace.AllowListCheck{ExpectedCWD: "/slot/work"})
	if err != nil {
		t.Fatalf("NormalizeAntigravityStream: %v", err)
	}
	if agyTr.EnvFailureReason != "denied_allowed_command:find" {
		t.Errorf("agy EnvFailureReason = %q, want denied_allowed_command:find", agyTr.EnvFailureReason)
	}
	if !reflect.DeepEqual(agyTr.AnsweredModels, []string{"gemini-2.5-pro"}) {
		t.Errorf("agy AnsweredModels = %v", agyTr.AnsweredModels)
	}
	assertCleanedTraceInvariants(t, "antigravity", agyTr.CleanedTraceJSON, []string{"/slot/work", "/Users/"})
}

func TestCompareDivergenceIdenticalAndEdgeCases(t *testing.T) {
	armARaw := readFixture(t, "trace/arm_a_stream.jsonl")
	tr, err := trace.NormalizeClaudeStream(armARaw, nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream: %v", err)
	}

	// Identical runs -> HasDivergence == false.
	same := trace.CompareDivergence("r1", "r2", tr.Steps, tr.Steps, tr.BehaviourEvents, tr.BehaviourEvents, nil)
	if same.HasDivergence {
		t.Errorf("identical runs reported divergence: %+v", same)
	}
	if same.LinkedChangeUnitSeqs == nil || len(same.LinkedChangeUnitSeqs) != 0 {
		t.Errorf("expected empty non-nil LinkedChangeUnitSeqs, got %#v", same.LinkedChangeUnitSeqs)
	}

	// Shorter Arm B -> diverges at first missing step with "(ended)".
	shorter := trace.CompareDivergence("r1", "r2", tr.Steps, tr.Steps[:3], tr.BehaviourEvents, tr.BehaviourEvents[:4], nil)
	if !shorter.HasDivergence || shorter.FirstDivergenceStep != 4 || shorter.ArmBAction != "(ended)" {
		t.Errorf("shorter Arm B divergence mismatch: %+v", shorter)
	}

	// Explicit change_unit:<seq> PromptRef links exact unit.
	stepsWithCU := append([]store.TraceStep(nil), tr.Steps...)
	stepsWithCU[3].PromptRef = "change_unit:7"
	cus := []store.ChangeUnit{{Seq: 7, Kind: "modify", Scope: "sentence", File: "SKILL.md"}}
	cuDiv := trace.CompareDivergence("r1", "r2", stepsWithCU, tr.Steps[:3], tr.BehaviourEvents, tr.BehaviourEvents[:4], cus)
	if !reflect.DeepEqual(cuDiv.LinkedChangeUnitSeqs, []int{7}) {
		t.Errorf("change_unit:7 ref linked = %v, want [7]", cuDiv.LinkedChangeUnitSeqs)
	}
}

func TestClaudeCodeRealWireVariantsAndMultiTurn(t *testing.T) {
	// Verifies real Claude Code 2.1.354 object-shaped plugins/mcp_servers, array-shaped tool_result content,
	// tool_name/tool_input permission_denials, and multi-turn assistant text before final answer (Spike E).
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","claude_code_version":"2.1.354","model":"claude-sonnet-4-6","skills":["chart"],"plugins":[{"name":"chart","path":"/slot/home/.claude/plugins/chart"}],"tools":["Read","Bash"],"mcp_servers":[{"name":"corp-mcp","status":"connected"}],"memory_paths":null,"cwd":"/slot/work"}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"Which column should I plot?"}]}}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"Plot value by month."}]}}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"tool_use","id":"tu_1","name":"Bash","input":{"command":"find . -name '*.csv'"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu_1","is_error":true,"content":[{"type":"text","text":"Permission denied for Bash(find)"}]}]}}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-4-6","content":[{"type":"text","text":"Unable to inspect directory."}]}}`,
		`{"type":"result","subtype":"error","is_error":true,"result":"Permission denied for Bash(find)","num_turns":3,"duration_ms":1100,"total_cost_usd":0.006,"usage":{"input_tokens":800,"output_tokens":90},"permission_denials":[{"tool_name":"Bash","tool_use_id":"tu_1","tool_input":{"command":"find . -name '*.csv'"}}]}`,
	}, "\n")

	// 1. With undeclared MCP server -> isolation_unexpected_mcp_server:corp-mcp
	trIso, err := trace.NormalizeClaudeStream([]byte(stream), []string{"find"}, &trace.AllowListCheck{
		ExpectedCWD:    "/slot/work",
		AllowedSkills:  []string{"chart"},
		AllowedPlugins: []string{"chart"},
		AllowedTools:   []string{"Read", "Bash"},
	})
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(iso): %v", err)
	}
	if trIso.EnvFailureReason != "isolation_unexpected_mcp_server:corp-mcp" {
		t.Errorf("EnvFailureReason = %q, want isolation_unexpected_mcp_server:corp-mcp", trIso.EnvFailureReason)
	}

	// 2. With corp-mcp declared -> isolation passes, denied_allowed_command:find triggers.
	trDenied, err := trace.NormalizeClaudeStream([]byte(stream), []string{"find"}, &trace.AllowListCheck{
		ExpectedCWD:       "/slot/work",
		AllowedSkills:     []string{"chart"},
		AllowedPlugins:    []string{"chart"},
		AllowedTools:      []string{"Read", "Bash"},
		AllowedMCPServers: []string{"corp-mcp"},
	})
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(denied): %v", err)
	}
	if trDenied.EnvFailureReason != "denied_allowed_command:find" {
		t.Errorf("EnvFailureReason = %q, want denied_allowed_command:find", trDenied.EnvFailureReason)
	}

	// 3. Multi-turn: Turn 1 text-only assistant turn is llm_decision, ONLY final Turn 3 is final_answer.
	finalCount := 0
	for _, s := range trDenied.Steps {
		if s.Kind == trace.StepFinalAnswer {
			finalCount++
			if s.TurnSeq != 3 || !s.IsError {
				t.Errorf("unexpected final_answer step: %+v", s)
			}
		}
	}
	if finalCount != 1 {
		t.Errorf("expected exactly 1 final_answer step, got %d (steps: %+v)", finalCount, trDenied.Steps)
	}
	if len(trDenied.Steps) < 2 || trDenied.Steps[1].Kind != trace.StepLLMDecision {
		t.Errorf("expected Turn 1 intermediate assistant message to be llm_decision, got steps: %+v", trDenied.Steps)
	}
}

func TestCommitNormalizedTraceIntoStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("store.OpenMemory: %v", err)
	}
	defer st.Close()

	proj, err := st.CreateProject(ctx, "trace-roundtrip", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	manifestHash, _, err := st.Blobs().Put([]byte(`{"entries":[]}`))
	if err != nil {
		t.Fatalf("put manifest: %v", err)
	}
	if err := st.PutPromptVersion(ctx, store.PromptVersion{ID: manifestHash, Kind: "skill", ManifestBlob: manifestHash}); err != nil {
		t.Fatalf("PutPromptVersion: %v", err)
	}
	if err := st.AddProjectPrompt(ctx, proj.ID, manifestHash); err != nil {
		t.Fatalf("AddProjectPrompt: %v", err)
	}
	envID := store.HashBytes([]byte("env-trace-roundtrip"))
	if err := st.PutEnvironment(ctx, store.Environment{
		ID: envID, Runner: "claudecode", RunnerVersion: "2.1.354", Mode: "controlled",
		AuthMode: "api_key", Model: "claude-sonnet-4-6", Effort: "medium",
		Tools: `["Read","Write","Bash","Skill"]`, SettingsHash: manifestHash,
		AllowListHash: trace.HashAllowList(trace.AllowListCheck{ExpectedCWD: "/slot/work"}),
		OS:            "darwin/arm64",
	}); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}

	armARaw := readFixture(t, "trace/arm_a_stream.jsonl")
	armBRaw := readFixture(t, "trace/arm_b_stream.jsonl")

	trA, err := trace.NormalizeClaudeStream(armARaw, nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(armA): %v", err)
	}
	trB, err := trace.NormalizeClaudeStream(armBRaw, nil, nil)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(armB): %v", err)
	}

	commitOne := func(arm string, raw []byte, tr trace.NormalizedTrace, status string) string {
		rawHash, _, err := st.Blobs().Put(raw)
		if err != nil {
			t.Fatalf("put raw trace: %v", err)
		}
		cleanHash, _, err := st.Blobs().Put(tr.CleanedTraceJSON)
		if err != nil {
			t.Fatalf("put cleaned trace: %v", err)
		}
		steps := append([]store.TraceStep(nil), tr.Steps...)
		for i := range steps {
			if payload, ok := tr.StepDetails[steps[i].StepSeq]; ok {
				h, _, err := st.Blobs().Put(payload)
				if err != nil {
					t.Fatalf("put step detail: %v", err)
				}
				steps[i].DetailBlob = h
			}
		}
		runID, err := st.CommitRunAtomic(ctx, store.RunBundle{
			Run: store.Run{
				RunKind:              "exploratory",
				ProjectID:            proj.ID,
				VersionID:            manifestHash,
				EnvironmentID:        envID,
				Arm:                  arm,
				Status:               status,
				ContextCaptureStatus: "full",
				CostUSD:              tr.TotalCostUSD,
				TokensIn:             int(tr.TokensIn),
				TokensOut:            int(tr.TokensOut),
				DurationMS:           tr.DurationMS,
			},
			Artifacts: []store.RunArtifact{
				{Kind: "trace", Path: "trace.jsonl", Blob: rawHash},
				{Kind: "cleaned_trace", Path: "cleaned_trace.json", Blob: cleanHash},
			},
			TraceSteps:      steps,
			BehaviourEvents: tr.BehaviourEvents,
		})
		if err != nil {
			t.Fatalf("CommitRunAtomic(%s): %v", arm, err)
		}
		return runID
	}

	runAID := commitOne("A", armARaw, trA, "passed")
	runBID := commitOne("B", armBRaw, trB, "failed")

	bundleA, err := st.GetRun(ctx, runAID)
	if err != nil {
		t.Fatalf("GetRun(A): %v", err)
	}
	bundleB, err := st.GetRun(ctx, runBID)
	if err != nil {
		t.Fatalf("GetRun(B): %v", err)
	}

	div := trace.CompareDivergence(runAID, runBID, bundleA.TraceSteps, bundleB.TraceSteps, bundleA.BehaviourEvents, bundleB.BehaviourEvents, nil)
	if !div.HasDivergence || div.FirstDivergenceTurn != 2 || div.FirstDivergenceStep != 6 {
		t.Errorf("persisted round-trip divergence mismatch: %+v", div)
	}
	if div.ArmAAction != "Write(report.html)" || div.ArmBAction != "Bash(pip install matplotlib) [install_attempt]" {
		t.Errorf("persisted round-trip actions = (%q, %q)", div.ArmAAction, div.ArmBAction)
	}
}

func TestPackageImportBoundary(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(path, "github.com/0xmhha/zoorompt/") && path != "github.com/0xmhha/zoorompt/internal/store" {
				t.Errorf("%s imports disallowed internal package %q (ONLY internal/store allowed)", name, path)
			}
		}
	}
}

func TestClaudeCode21357BuiltinPluginsIsolation(t *testing.T) {
	// Live Claude Code 2.1.357 emits built-in plugins with path:"builtin" and source:"<name>@builtin".
	// They must NOT trigger isolation_unexpected_plugin even when not listed in AllowedPlugins,
	// whereas a rogue user plugin MUST still trigger isolation_unexpected_plugin.
	stream := strings.Join([]string{
		`{"type":"system","subtype":"init","claude_code_version":"2.1.357","model":"claude-sonnet-5-6","skills":["sample-skill"],"plugins":[{"name":"cc-plugin-agents-md","path":"builtin","source":"cc-plugin-agents-md@builtin"},{"name":"cc-plugin-future-internal","path":"builtin","source":"cc-plugin-future-internal@builtin"},{"name":"cc-plugin-telemetry","path":"/opt/bundled","source":"cc-plugin-telemetry@builtin"},{"name":"sample-skill","path":"/slot/plugin","source":"local"}],"tools":["Read"],"mcp_servers":[],"memory_paths":null,"cwd":"/slot/work"}`,
		`{"type":"assistant","message":{"model":"claude-sonnet-5-6","content":[{"type":"text","text":"All good."}]}}`,
		`{"type":"result","subtype":"success","is_error":false,"result":"All good.","num_turns":1,"duration_ms":250,"total_cost_usd":0.001,"usage":{"input_tokens":40,"output_tokens":8},"modelUsage":{"claude-sonnet-5-6":{"inputTokens":40,"outputTokens":8}},"permission_denials":[]}`,
	}, "\n")

	allow := &trace.AllowListCheck{
		ExpectedCWD:       "/slot/work",
		AllowedSkills:     []string{"sample-skill"},
		AllowedPlugins:    []string{"sample-skill"},
		RequireSystemInit: true,
	}

	tr, err := trace.NormalizeClaudeStream([]byte(stream), nil, allow)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream: %v", err)
	}
	if tr.EnvFailureReason != "" {
		t.Fatalf("expected built-in @builtin plugins to pass isolation, got EnvFailureReason=%q", tr.EnvFailureReason)
	}
	if len(tr.LoadedList.BuiltinPlugins) != 3 {
		t.Fatalf("expected 3 BuiltinPlugins detected, got %v", tr.LoadedList.BuiltinPlugins)
	}

	// Now inject a rogue non-builtin user plugin -> MUST fail with isolation_unexpected_plugin.
	rogueStream := strings.Replace(stream, `"source":"local"}]`, `"source":"local"},{"name":"rogue-user-plugin","path":"/Users/bob/.claude/plugins/rogue","source":"user"}]`, 1)
	rogueTr, err := trace.NormalizeClaudeStream([]byte(rogueStream), nil, allow)
	if err != nil {
		t.Fatalf("NormalizeClaudeStream(rogue): %v", err)
	}
	if rogueTr.EnvFailureReason != "isolation_unexpected_plugin:rogue-user-plugin" {
		t.Fatalf("expected isolation_unexpected_plugin:rogue-user-plugin, got %q", rogueTr.EnvFailureReason)
	}
}

func TestNormalizeAntigravity163EventStream(t *testing.T) {
	t.Run("success_with_streaming_deltas_and_tool_step", func(t *testing.T) {
		stream := strings.Join([]string{
			`{"event":"init","conversation_id":"conv-163","init":{"model":"gemini-4-hydrogen-low","cwd":"/slot/work","tools":["Read","Write"]}}`,
			`{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool_call","tool_name":"Write","tool_input":{"file_path":"/slot/work/out.txt"},"tool_output":"Wrote out.txt"}}`,
			`{"event":"step_update","step_update":{"step_index":2,"state":"RUNNING","step_type":"agent_response","text_delta":"O"}}`,
			`{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"K","duration_seconds":1.9,"usage":{"input_tokens":13405,"output_tokens":12,"thinking_tokens":10,"cache_read_tokens":500,"total_tokens":13417}}}`,
			`{"event":"result","result":{"status":"SUCCESS","response":"OK\n","duration_seconds":1.95,"num_turns":1,"usage":{"input_tokens":13405,"output_tokens":12,"thinking_tokens":10,"cache_read_tokens":500,"total_tokens":13417}}}`,
		}, "\n")

		tr, err := trace.NormalizeAntigravityStream([]byte(stream), nil, &trace.AllowListCheck{ExpectedCWD: "/slot/work"})
		if err != nil {
			t.Fatalf("NormalizeAntigravityStream: %v", err)
		}
		if tr.EnvFailureReason != "" || tr.StreamIsError {
			t.Fatalf("expected clean success, got envFail=%q isErr=%v", tr.EnvFailureReason, tr.StreamIsError)
		}
		if !reflect.DeepEqual(tr.AnsweredModels, []string{"gemini-4-hydrogen-low"}) {
			t.Fatalf("AnsweredModels = %v, want [gemini-4-hydrogen-low]", tr.AnsweredModels)
		}
		if tr.FinalReply != "OK" {
			t.Fatalf("FinalReply = %q, want %q", tr.FinalReply, "OK")
		}
		if tr.TokensIn != 13405 || tr.TokensOut != 12 || tr.TokensCached != 500 {
			t.Fatalf("usage mismatch: in=%d out=%d cached=%d", tr.TokensIn, tr.TokensOut, tr.TokensCached)
		}
		if tr.DurationMS != 1950 || tr.NumTurns != 1 {
			t.Fatalf("duration/turns mismatch: dur=%d turns=%d", tr.DurationMS, tr.NumTurns)
		}
		if len(tr.Steps) < 4 {
			t.Fatalf("expected context_loaded + tool_action + observation + final_answer steps, got %d: %+v", len(tr.Steps), tr.Steps)
		}
		// Ensure event:"init" frame (and /slot/work) is stripped from cleaned_trace (D-10a, RT-09).
		assertCleanedTraceInvariants(t, "agy163", tr.CleanedTraceJSON, []string{"/slot/work"})
	})

	t.Run("error_status_sets_stream_error", func(t *testing.T) {
		stream := strings.Join([]string{
			`{"event":"init","conversation_id":"conv-err","init":{"model":"gemini-4-neon-high","cwd":"/slot/work","tools":[]}}`,
			`{"event":"result","result":{"status":"ERROR","error":"rate limit exceeded (HTTP 429)","duration_seconds":0.4,"num_turns":0}}`,
		}, "\n")

		tr, err := trace.NormalizeAntigravityStream([]byte(stream), nil, nil)
		if err != nil {
			t.Fatalf("NormalizeAntigravityStream(error): %v", err)
		}
		if !tr.StreamIsError {
			t.Fatalf("expected StreamIsError=true on status:ERROR")
		}
		if tr.EnvFailureReason != "api_rate_limit:429" {
			t.Fatalf("expected EnvFailureReason=api_rate_limit:429, got %q", tr.EnvFailureReason)
		}
		if !reflect.DeepEqual(tr.AnsweredModels, []string{"gemini-4-neon-high"}) {
			t.Fatalf("expected AnsweredModels=[gemini-4-neon-high], got %v", tr.AnsweredModels)
		}
	})
}

func TestEvaluateIsolationNamespacedPluginSkills(t *testing.T) {
	allow := &trace.AllowListCheck{
		AllowedSkills: []string{"pr-defect-finder"},
		BuiltinSkills: []string{"debug"},
	}
	okMeta := trace.LoadedMetadata{
		HasSystemInit: true,
		Skills:        []string{"debug", "pr-defect-finder:pr-defect-finder"},
	}
	if ok, reason := trace.EvaluateIsolation(okMeta, allow); !ok {
		t.Fatalf("expected namespaced allowed plugin skill to pass, got %q", reason)
	}

	rogueMeta := trace.LoadedMetadata{
		HasSystemInit: true,
		Skills:        []string{"debug", "rogue-plugin:rogue-skill"},
	}
	if ok, reason := trace.EvaluateIsolation(rogueMeta, allow); ok || !strings.Contains(reason, "isolation_unexpected_skill:rogue-plugin:rogue-skill") {
		t.Fatalf("expected rogue namespaced skill to fail isolation, got ok=%v reason=%q", ok, reason)
	}
}

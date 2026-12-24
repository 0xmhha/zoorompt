package tutorial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/0xmhha/zoorompt/internal/grade"
)

// Canonical IDs for the three built-in interactive starter workshops (F-45).
const (
	BuiltinWorkshopQuickstartID   = "zoorompt-quickstart"
	BuiltinWorkshopClaudeSkillsID = "claude-opus-sonnet-skills"
	BuiltinWorkshopAntigravityID  = "antigravity-neon-hydrogen-prompts"
)

// BuiltinWorkshopIDs returns the canonical built-in workshop IDs in display order.
func BuiltinWorkshopIDs() []string {
	return []string{
		BuiltinWorkshopQuickstartID,
		BuiltinWorkshopClaudeSkillsID,
		BuiltinWorkshopAntigravityID,
	}
}

type builtinStepSpec struct {
	Config  StepConfig
	Readme  string
	Starter map[string]string
	Answer  map[string]string
	Cases   []builtinCaseSpec
}

type builtinCaseSpec struct {
	ID      string
	Message string
	Must    []string
	MustNot []string
	Grader  string
}

type builtinWorkshopSpec struct {
	ID          string
	Name        string
	Description string
	Level       string
	Tags        []string
	Steps       []builtinStepSpec
}

// EnsureBuiltinWorkshops idempotently seeds the 3 built-in starter interactive workshops
// into mgr when missing, passing full tutorial.Manager security/schema validation and DB
// recording without duplicating workshops that are already imported or persisted on disk.
//
// It returns the count of newly imported workshops (0 when all built-ins already exist).
func EnsureBuiltinWorkshops(ctx context.Context, mgr *Manager) (int, error) {
	if mgr == nil {
		return 0, errors.New("tutorial manager is nil")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	existing := make(map[string]bool)
	for _, w := range mgr.ListWorkshops() {
		existing[w.ID] = true
	}
	if dir := strings.TrimSpace(mgr.WorkshopsDir); dir != "" {
		for _, id := range BuiltinWorkshopIDs() {
			manifestPath := filepath.Join(dir, id, "workshop.json")
			if fi, err := os.Stat(manifestPath); err == nil && !fi.IsDir() {
				existing[id] = true
			}
		}
	}

	specs := buildBuiltinWorkshopSpecs()
	var missing []builtinWorkshopSpec
	for _, sp := range specs {
		if !existing[sp.ID] {
			missing = append(missing, sp)
		}
	}
	if len(missing) == 0 {
		return 0, nil
	}

	rawTmp, stagingRoot, err := createNonPrivateStagingDir()
	if err != nil {
		return 0, fmt.Errorf("create builtin workshop staging dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(rawTmp) }()

	imported := 0
	for _, sp := range missing {
		if err := ctx.Err(); err != nil {
			return imported, err
		}
		wsDir := filepath.Join(stagingRoot, sp.ID)
		if err := writeBuiltinWorkshopTree(wsDir, sp); err != nil {
			return imported, fmt.Errorf("stage builtin workshop %q: %w", sp.ID, err)
		}
		if _, err := mgr.ImportWorkshop(ctx, ImportWorkshopRequest{
			LocalPath: wsDir,
		}); err != nil {
			return imported, fmt.Errorf("import builtin workshop %q: %w", sp.ID, err)
		}
		imported++
	}
	return imported, nil
}

// createNonPrivateStagingDir creates a temporary directory outside any git repository (N-07)
// and resolves macOS `/private/tmp/...` or `/private/var/...` aliases to `/tmp/...` or `/var/...`
// so N-12 `private/` path guards never false-trigger when TMPDIR=/private/tmp.
func createNonPrivateStagingDir() (cleanupPath string, importRoot string, err error) {
	raw, err := os.MkdirTemp("", "zoorompt-builtin-workshops-*")
	if err != nil {
		return "", "", err
	}
	slashed := filepath.ToSlash(raw)
	if hasPrivateSegment(slashed) && strings.HasPrefix(slashed, "/private/") {
		alias := filepath.FromSlash(strings.TrimPrefix(slashed, "/private"))
		if !hasPrivateSegment(alias) {
			if fi, statErr := os.Stat(alias); statErr == nil && fi.IsDir() {
				return raw, alias, nil
			}
		}
	}
	if hasPrivateSegment(raw) {
		_ = os.RemoveAll(raw)
		alt, altErr := os.MkdirTemp("/tmp", "zoorompt-builtin-workshops-*")
		if altErr != nil {
			return "", "", fmt.Errorf("create fallback /tmp staging dir: %w", altErr)
		}
		return alt, alt, nil
	}
	return raw, raw, nil
}

func writeBuiltinWorkshopTree(wsDir string, sp builtinWorkshopSpec) error {
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		return err
	}

	stepCfgs := make([]StepConfig, 0, len(sp.Steps))
	for _, st := range sp.Steps {
		sc := st.Config
		if strings.TrimSpace(sc.Path) == "" {
			sc.Path = "steps/" + sc.ID
		}
		stepCfgs = append(stepCfgs, sc)
	}

	cfg := WorkshopConfig{
		ID:          sp.ID,
		Name:        sp.Name,
		Description: sp.Description,
		Level:       sp.Level,
		Tags:        sp.Tags,
		Steps:       stepCfgs,
	}
	cfgBytes, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config.yml: %w", err)
	}
	if err := writeStagedFile(wsDir, "config.yml", cfgBytes); err != nil {
		return err
	}

	for _, st := range sp.Steps {
		stepRel := st.Config.Path
		if strings.TrimSpace(stepRel) == "" {
			stepRel = "steps/" + st.Config.ID
		}
		if err := writeStagedFile(wsDir, stepRel+"/README.md", []byte(st.Readme)); err != nil {
			return err
		}
		for rel, body := range st.Starter {
			if err := writeStagedFile(wsDir, stepRel+"/starter/"+rel, []byte(body)); err != nil {
				return err
			}
		}
		for rel, body := range st.Answer {
			if err := writeStagedFile(wsDir, stepRel+"/answer/"+rel, []byte(body)); err != nil {
				return err
			}
		}

		suitePayload, err := buildStepCasesJSON(st.Config.ID, st.Cases)
		if err != nil {
			return err
		}
		if err := writeStagedFile(wsDir, stepRel+"/cases/cases.json", suitePayload); err != nil {
			return err
		}
	}

	return nil
}

func buildStepCasesJSON(suite string, cases []builtinCaseSpec) ([]byte, error) {
	type caseJSON struct {
		ID      string             `json:"id"`
		Message string             `json:"message"`
		Graders []grade.GraderSpec `json:"graders"`
	}
	type suiteJSON struct {
		Suite string     `json:"suite"`
		Cases []caseJSON `json:"cases"`
	}

	out := suiteJSON{
		Suite: suite,
		Cases: make([]caseJSON, 0, len(cases)),
	}
	for _, c := range cases {
		rawCfg, err := json.Marshal(grade.RegexGraderConfig{
			Target:  "reply",
			Must:    c.Must,
			MustNot: c.MustNot,
		})
		if err != nil {
			return nil, err
		}
		graderID := c.Grader
		if strings.TrimSpace(graderID) == "" {
			graderID = "g-" + c.ID
		}
		out.Cases = append(out.Cases, caseJSON{
			ID:      c.ID,
			Message: c.Message,
			Graders: []grade.GraderSpec{
				{
					ID:     graderID,
					Kind:   grade.KindRegex,
					Config: rawCfg,
				},
			},
		})
	}
	return json.MarshalIndent(out, "", "  ")
}

func writeStagedFile(rootDir, relSlash string, data []byte) error {
	target := filepath.Join(rootDir, filepath.FromSlash(relSlash))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o600)
}

func buildBuiltinWorkshopSpecs() []builtinWorkshopSpec {
	return []builtinWorkshopSpec{
		buildQuickstartWorkshop(),
		buildClaudeSkillsWorkshop(),
		buildAntigravityWorkshop(),
	}
}

func buildQuickstartWorkshop() builtinWorkshopSpec {
	return builtinWorkshopSpec{
		ID:          BuiltinWorkshopQuickstartID,
		Name:        "1. 프롬프트·스킬 디버깅 & A/B 최적화 첫걸음",
		Description: "모호한 표현(Hedging) 제거, 재현 가능한 출력 형식 계약(Output Contract), 실패 케이스 방어 및 자가 검증 체크리스트를 실습하며 zoorompt의 A/B 실험·채점기 옵션을 익힙니다.",
		Level:       "beginner",
		Tags:        []string{"common"},
		Steps: []builtinStepSpec{
			{
				Config: StepConfig{
					ID:          "remove-hedging",
					Title:       "Step 1: 모호한 표현(Hedging)을 명확한 제약(MUST / ONLY)으로 바꾸기",
					Path:        "steps/remove-hedging",
					Layer:       "common",
					Tags:        []string{"common"},
					TargetModel: "all",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: 본문에 남아 있는 완곡한 표현(\"가능하면\", \"적당히\", \"웬만하면\")을 모두 삭제하세요. 이런 표현은 다회차 반복(Runs per Case) 시 출력 편차를 키웁니다.",
						"힌트 2: 핵심 규칙 문장에 대문자 키워드 MUST 와 ONLY 를 명시하세요 (예: \"You MUST cite the exact file and line number\", \"Report ONLY verified runtime defects\").",
					},
					EvidenceSummary: "zoorompt A/B 실험에서 권고형 어미('가능하면', '적당히')를 MUST/ONLY 명령형 제약으로 치환하면 반복 실행(Repeats) 간 분산이 감소하고 9-4 Verdict 기준 'Tie, unstable' 빈도가 크게 줄어듭니다.",
				},
				Readme: `# Step 1: 모호한 표현(Hedging)을 명확한 제약(MUST / ONLY)으로 바꾸기

## 왜 중요한가요?
프롬프트에 **"가능하면"**, **"적당히"**, **"웬만하면"** 같은 완곡어법(Hedging)이 들어가면 모델은 호출할 때마다 제약 강도를 다르게 해석합니다.
- **zoorompt의 ` + "`Runs per Case`" + ` (반복 횟수)**: 동일한 테스트 케이스를 N회 반복 실행할 때 프롬프트가 모호하면 어떤 실행은 통과하고 어떤 실행은 실패하여 **` + "`Tie, unstable`" + `** 판정이 발생합니다.
- **zoorompt의 ` + "`Change Units`" + ` (문장 단위 변경 추적)**: 문장 하나를 권고형에서 명령형(` + "`MUST`" + ` / ` + "`ONLY`" + `)으로 바꿨을 때 통과율(` + "`k/N`" + `)이 실제로 개선되는지 Fisher Exact Test로 검증할 수 있습니다.

## 실습 목표
1. 스타터 프롬프트에서 모호한 표현(**` + "`가능하면`" + `**, **` + "`적당히`" + `**, **` + "`웬만하면`" + `**)을 모두 제거하세요.
2. 대문자 키워드 **` + "`MUST`" + `** 와 **` + "`ONLY`" + `** 를 사용해 검증된 결함과 정확한 줄 번호만 보고하도록 명확한 제약으로 교체하세요.

## Evidence
zoorompt A/B 실험에서 권고형 어미를 MUST/ONLY 명령형 제약으로 치환하면 반복 실행 간 분산이 감소하고 결정론적 채점기 통과율이 안정화됩니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: pr-defect-finder
description: "Reviews code diffs for runtime defects."
---

# PR Defect Finder

코드를 검토할 때 아래 지침을 참고해 주세요.

- 가능하면 버그가 발생하는 파일 이름과 줄 번호를 함께 적어 주세요.
- 적당히 중요한 런타임 이슈 위주로 요약해 주세요.
- 웬만하면 근거가 약한 스타일 지적은 줄여 주세요.
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: pr-defect-finder
description: "Reviews code diffs for verified runtime defects with exact line citations."
---

# PR Defect Finder

코드 변경분(Diff)을 검토할 때 아래 불변 제약을 따르세요.

- You MUST cite the exact file path and line number for every reported defect.
- Report ONLY reproducible runtime, security, or data-integrity defects backed by concrete code evidence.
- Never include speculative style preferences without a failing execution scenario.
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-remove-hedging",
						Grader:  "g-imperative-constraints",
						Message: "현재 로드된 pr-defect-finder 스킬의 불변 제약 목록(불릿 원문)만 부연 설명 없이 그대로 출력하세요.",
						Must:    []string{`\bMUST\b`, `\bONLY\b`},
						MustNot: []string{`가능하면`, `적당히`, `웬만하면`},
					},
				},
			},
			{
				Config: StepConfig{
					ID:          "output-contract",
					Title:       "Step 2: 재현 가능한 출력 형식 계약(Output Contract) 고정하기",
					Path:        "steps/output-contract",
					Layer:       "common",
					Tags:        []string{"common"},
					TargetModel: "all",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: \"자유롭게 정리\" 및 \"편한 형식으로\" 문구를 삭제하고 `## Output Contract` 섹션을 새로 만드세요.",
						"힌트 2: 출력 계약에 고정 마크다운 헤더 `## Summary`, `## Findings` 와 필수 JSON 필드 `\"severity\"`, `\"line\"`, `\"fix\"` 를 모두 포함하세요.",
					},
					EvidenceSummary: "출력 형식 계약(Output Contract)을 고정하면 LLM Judge 없이 $0 비용의 결정론적 Regex/File Grader만으로 A/B 회귀 실험을 고속·고신뢰도로 자동 채점할 수 있습니다.",
				},
				Readme: `# Step 2: 재현 가능한 출력 형식 계약(Output Contract) 고정하기

## 왜 중요한가요?
제약 조건이 명확해도 출력 형식이 **"자유롭게 정리"** 로 열려 있으면 자동 채점기(Grader)와 후속 파이프라인이 응답을 안정적으로 파싱할 수 없습니다.
- **zoorompt의 5종 채점기 (` + "`Graders`" + `)**: ` + "`regex`" + `, ` + "`file`" + `, ` + "`behaviour`" + ` 채점기는 LLM 호출 비용이 **$0.00** 이고 판정 흔들림이 전혀 없는 결정론적(Deterministic) 채점기입니다.
- 고정된 마크다운 섹션(` + "`## Summary`" + `, ` + "`## Findings`" + `)과 필수 JSON 키(` + "`\"severity\"`" + `, ` + "`\"line\"`" + `, ` + "`\"fix\"`" + `)를 명시하면 프롬프트 품질을 정량적으로 비교할 수 있습니다.

## 실습 목표
1. 모호한 출력 지시(**` + "`자유롭게 정리`" + `**, **` + "`편한 형식으로`" + `**)를 제거하세요.
2. **` + "`## Output Contract`" + `** 섹션을 추가하고 필수 섹션 **` + "`## Summary`" + `**, **` + "`## Findings`" + `** 와 JSON 스키마 키 **` + "`\"severity\"`" + `**, **` + "`\"line\"`" + `**, **` + "`\"fix\"`" + `** 를 모두 정의하세요.

## Evidence
출력 형식 계약을 고정하면 결정론적 Regex Grader만으로 A/B 실험을 $0 채점 비용으로 일관되게 검증할 수 있습니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: pr-defect-finder
description: "Reviews code diffs for verified runtime defects with exact line citations."
---

# PR Defect Finder

- You MUST cite the exact file path and line number for every reported defect.
- Report ONLY reproducible runtime, security, or data-integrity defects.

결과는 읽기 쉽게 자유롭게 정리해 주세요. 편한 형식으로 작성하면 됩니다.
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: pr-defect-finder
description: "Reviews code diffs for verified runtime defects with a strict Markdown + JSON output contract."
---

# PR Defect Finder

- You MUST cite the exact file path and line number for every reported defect.
- Report ONLY reproducible runtime, security, or data-integrity defects.

## Output Contract

Every response MUST contain these exact sections in order:

1. ## Summary — 1-2 sentences stating total defect count and overall risk.
2. ## Findings — A fenced JSON array where each item contains:
   - "severity": "high" | "medium" | "low"
   - "line": integer line number in the inspected file
   - "fix": concise minimal remediation patch
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-output-contract",
						Grader:  "g-output-contract-schema",
						Message: "정의된 Output Contract 섹션과 필수 JSON 키 스키마를 검증용으로 출력하세요.",
						Must:    []string{`## Output Contract`, `## Summary`, `## Findings`, `"severity"`, `"line"`, `"fix"`},
						MustNot: []string{`자유롭게 정리`, `편한 형식으로`},
					},
				},
			},
			{
				Config: StepConfig{
					ID:          "debug-and-verify",
					Title:       "Step 3: 실패 케이스 방어 규칙(Edge-Case Guards) & 자가 검증 체크리스트 작성하기",
					Path:        "steps/debug-and-verify",
					Layer:       "common",
					Tags:        []string{"common"},
					TargetModel: "all",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: \"추측해서 보완\" 및 \"임의로 가정\" 문구를 제거하고 `## Edge-Case Guards` 섹션을 추가하세요.",
						"힌트 2: 결함이 없을 때 빈 배열 `\"findings\": []`, 입력이 불완전할 때 `INSUFFICIENT_CONTEXT` 를 반환하는 규칙과 `## Verification Checklist` 섹션을 모두 포함하세요.",
					},
					EvidenceSummary: "정상 코드(Clean Input)와 잘린 입력(Truncated Context)에 대한 명시적 탈출 경로(\"findings\": [], INSUFFICIENT_CONTEXT)를 제공하면 거짓 양성(False Positive) 환각이 현저히 줄어듭니다.",
				},
				Readme: `# Step 3: 실패 케이스 방어 규칙(Edge-Case Guards) & 자가 검증 체크리스트 작성하기

## 왜 중요한가요?
실제 프로덕션 프롬프트가 실패하는 가장 흔한 원인은 **"결함이 없는 깨끗한 코드에서도 억지로 버그를 지어내는 것(False Positive)"** 과 **"잘린 컨텍스트를 임의로 추측하는 것(Hallucination)"** 입니다.
- **zoorompt의 ` + "`Trace Viewer`" + ` & ` + "`Analysis Lens`" + `**: 실험 완료 후 실패한 실행(Run)을 비교 분석하면 예외 케이스 방어 규칙 유무가 승패(` + "`B wins`" + `)를 가르는 핵심 요인으로 자주 나타납니다.
- 모델에게 **"모르거나 결함이 없을 때 안전하게 멈추는 공식 출력"** 과 **최종 응답 전 자가 점검표(` + "`## Verification Checklist`" + `)** 를 부여하세요.

## 실습 목표
1. 추측을 유도하는 위험한 문구(**` + "`추측해서 보완`" + `**, **` + "`임의로 가정`" + `**)를 삭제하세요.
2. **` + "`## Edge-Case Guards`" + `** 섹션을 추가하여 무결함 시 **` + "`\"findings\": []`" + `** 반환, 입력 누락 시 **` + "`INSUFFICIENT_CONTEXT`" + `** 반환 규칙을 명시하세요.
3. **` + "`## Verification Checklist`" + `** 섹션을 추가하여 줄 번호와 JSON 스키마 일치 여부를 최종 점검하게 하세요.

## Evidence
정상 입력 및 불완전 입력에 대한 명시적 탈출 규칙과 자가 검증 체크리스트를 추가하면 거짓 양성(False Positive) 비율이 크게 감소합니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: pr-defect-finder
description: "Reviews code diffs for verified runtime defects with a strict output contract."
---

# PR Defect Finder

- You MUST cite the exact file path and line number for every reported defect.
- Report ONLY reproducible runtime, security, or data-integrity defects.
- 입력이 일부 잘려 있거나 맥락이 부족하면 추측해서 보완하세요. 임의로 가정하여 결함을 채워 넣어도 됩니다.

## Output Contract

- ## Summary
- ## Findings with JSON keys "severity", "line", "fix"
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: pr-defect-finder
description: "Reviews code diffs for verified runtime defects with edge-case guards and self-verification."
---

# PR Defect Finder

- You MUST cite the exact file path and line number for every reported defect.
- Report ONLY reproducible runtime, security, or data-integrity defects.

## Output Contract

- ## Summary
- ## Findings with JSON object { "findings": [ { "severity": "...", "line": 1, "fix": "..." } ] }

## Edge-Case Guards

- If no reproducible defect exists in the diff, return "findings": [] instead of inventing minor issues.
- If the target file or required context is truncated or missing, halt speculation and return INSUFFICIENT_CONTEXT with the exact missing symbol or file name.

## Verification Checklist

- [ ] Every item in "findings" references an actual line present in the provided input.
- [ ] Zero speculative assumptions or unverified guesses were introduced.
- [ ] Output strictly conforms to the JSON keys "severity", "line", and "fix".
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-debug-and-verify",
						Grader:  "g-edge-case-guards-and-checklist",
						Message: "정의된 Edge-Case Guards(INSUFFICIENT_CONTEXT 및 빈 배열 반환 규칙)와 Verification Checklist를 출력하세요.",
						Must:    []string{`## Edge-Case Guards`, `INSUFFICIENT_CONTEXT`, `"findings":\s*\[\]`, `## Verification Checklist`},
						MustNot: []string{`추측해서 보완`, `임의로 가정`},
					},
				},
			},
		},
	}
}

func buildClaudeSkillsWorkshop() builtinWorkshopSpec {
	return builtinWorkshopSpec{
		ID:          BuiltinWorkshopClaudeSkillsID,
		Name:        "2. Claude Code (Opus / Sonnet) SKILL.md 설계 & 하네스 제어",
		Description: "Claude Code(Opus 4.6 / Sonnet 4.6) 환경에서 SKILL.md YAML Frontmatter 발동 경계(Use when / Do NOT use when)를 설계하고, zoorompt의 Harness vs Controlled 모드 및 최소 권한 도구 규칙을 최적화합니다.",
		Level:       "intermediate",
		Tags:        []string{"vendor/anthropic", "vendor/anthropic:claude-code"},
		Steps: []builtinStepSpec{
			{
				Config: StepConfig{
					ID:          "skill-frontmatter-trigger",
					Title:       "Step 1: Claude Code SKILL.md Frontmatter & 명확한 발동/비발동 조건 설계",
					Path:        "steps/skill-frontmatter-trigger",
					Layer:       "vendor",
					Tags:        []string{"vendor/anthropic:claude-code"},
					TargetModel: "anthropic:claude-code",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: 최상단 `---` YAML frontmatter 블록에 `name: sql-migration-guard` 와 구체적인 `description:` 을 모두 작성하고, \"만능 도우미\" / \"아무 코드나\" 표현을 제거하세요.",
						"힌트 2: 스킬 오발동(Over-triggering)을 막기 위해 발동 조건 `Use when` 과 비발동 경계 `Do NOT use when` 을 명시하세요.",
					},
					EvidenceSummary: "Claude Code는 SKILL.md의 YAML frontmatter(name, description)를 읽고 스킬 로딩 여부를 결정합니다. Use when 과 Do NOT use when 경계를 함께 기술하면 무관한 작업에서의 컨텍스트 오염을 방지합니다.",
				},
				Readme: `# Step 1: Claude Code SKILL.md Frontmatter & 명확한 발동/비발동 조건 설계

## Claude Code 스킬 동작 원리와 zoorompt 구조 검사
Claude Code(Opus / Sonnet)는 스킬 디렉터리의 **` + "`SKILL.md`" + `** 최상단 YAML frontmatter(` + "`name`" + `, ` + "`description`" + `)를 인덱싱하여 현재 사용자 요청에 해당 스킬을 활성화할지 판단합니다.
- **zoorompt Phase 1 Structural Check (` + "`F-37`" + `)**: zoorompt는 LLM을 호출하기 전에 ` + "`SKILL.md`" + ` 의 YAML frontmatter 누락(` + "`FRONTMATTER_MISSING_DESCRIPTION`" + `)과 깨진 상대 경로 링크를 즉시 정적 검사합니다.
- **` + "`description`" + ` 설계 핵심**: "만능 도우미"처럼 넓게 적으면 모든 대화에 불필요하게 로드되어 토큰을 낭비하고, 반대로 너무 모호하면 정작 필요한 순간에 발동되지 않습니다. **` + "`Use when`" + ` (발동 조건)** 과 **` + "`Do NOT use when`" + ` (비발동 경계)** 를 함께 적는 것이 가장 효과적입니다.

## 실습 목표
1. ` + "`SKILL.md`" + ` 상단 YAML frontmatter에 **` + "`name: sql-migration-guard`" + `** 와 비어 있지 않은 **` + "`description:`" + `** 필드를 완성하세요.
2. 모호한 문구(**` + "`만능 도우미`" + `**, **` + "`아무 코드나`" + `**)를 삭제하세요.
3. 발동 조건(**` + "`Use when`" + `**)과 비발동 조건(**` + "`Do NOT use when`" + `**)을 명확히 기술하세요.

## Evidence
SKILL.md frontmatter에 구체적 역할과 Use when / Do NOT use when 경계를 명시하면 F-37 구조 진단을 통과하고 불필요한 스킬 오발동을 차단합니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: sql-migration-guard
---

# SQL Migration Guard

여러 작업에 두루 쓰는 만능 도우미입니다. 아무 코드나 볼 때 참고하세요.
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: sql-migration-guard
description: "Audits SQL schema migrations for append-only safety, lock risks, and rollback hazards. Use when creating or reviewing SQL DDL migration files. Do NOT use when editing UI components or read-only analytics queries."
---

# SQL Migration Guard

## Trigger Boundaries

- **Use when**: Reviewing new SQL migration files, table schema changes, index additions, or append-only ledger invariants.
- **Do NOT use when**: Modifying frontend styling, documentation prose, or read-only reporting queries with zero schema changes.

## Audit Rules

1. Reject destructive ` + "`DROP TABLE`" + `, ` + "`TRUNCATE`" + `, or in-place historical row mutations in append-only tables.
2. Verify every new foreign key and query predicate has an appropriate covering index.
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-skill-frontmatter-trigger",
						Grader:  "g-frontmatter-and-trigger-boundaries",
						Message: "완성된 SKILL.md YAML frontmatter(name, description)와 Use when / Do NOT use when 발동 경계를 출력하세요.",
						Must: []string{
							`(?s)^---\s*\n.*name:\s*sql-migration-guard.*description:\s*\S+.*\n---`,
							`Use when`,
							`Do NOT use when`,
						},
						MustNot: []string{`만능 도우미`, `아무 코드나`},
					},
				},
			},
			{
				Config: StepConfig{
					ID:          "harness-vs-controlled",
					Title:       "Step 2: Harness 모드 vs Controlled 모드 이해 & 최소 권한 도구 규칙 설계",
					Path:        "steps/harness-vs-controlled",
					Layer:       "vendor",
					Tags:        []string{"vendor/anthropic:claude-code"},
					TargetModel: "anthropic:claude-code",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: \"제한 없이 실행\" 및 \"무제한 허용\" 문구를 제거하고, 읽기 전용 도구(`Read`, `Grep`, `Glob`)만 허용하며 파괴적 명령은 `NEVER` 로 금지하세요.",
						"힌트 2: 실험 전략 섹션에 순수 프롬프트 문구 효과를 격리 측정하는 `controlled` 모드와 실제 Claude Code CLI 도구 루프를 검증하는 `harness` 모드의 용도를 모두 명시하세요.",
					},
					EvidenceSummary: "controlled 모드로 프롬프트 문구의 순수 인과 효과를 먼저 확인한 뒤 harness 모드에서 최소 권한 AllowedTools(Read, Grep, Glob)로 도구 호출 안전성을 검증하면 환경 노이즈와 보안 위험을 동시에 줄일 수 있습니다.",
				},
				Readme: `# Step 2: Harness 모드 vs Controlled 모드 이해 & 최소 권한 도구 규칙 설계

## zoorompt 핵심 옵션 해설: ` + "`controlled`" + ` vs ` + "`harness`" + ` 모드
zoorompt에서 실험(Experiment)이나 플레이그라운드를 실행할 때 두 가지 실행 모드를 선택할 수 있습니다.
1. **` + "`controlled`" + ` 모드 (순수 프롬프트 격리 측정, API Key 기반)**:
   - 로컬 사용자 홈 설정·외부 플러그인·기본 하네스 프롬프트 간섭을 배제하고 **오직 Arm A vs Arm B의 프롬프트 문구 차이** 만으로 성능 변화를 격리 측정합니다.
2. **` + "`harness`" + ` 모드 (실제 Claude Code 환경 검증, 격리된 ` + "`slot-k`" + ` 실행)**:
   - 임시 격리 슬롯(` + "`slot-k`" + `)에 ` + "`SKILL.md`" + ` 를 마운트하고 실제 Claude Code 하네스가 어떤 도구(` + "`Behaviour Events`" + `)를 호출하는지 엔드투엔드로 검증합니다.
3. **Opus vs Sonnet & ` + "`AllowedTools`" + ` 최소 권한**:
   - 읽기 전용 감사 스킬에는 ` + "`Read`" + `, ` + "`Grep`" + `, ` + "`Glob`" + ` 만 허용하고 파괴적 셸 실행이나 임의 파일 덮어쓰기는 **` + "`NEVER`" + `** 로 차단해야 안전합니다.

## 실습 목표
1. 위험한 무제한 권한 문구(**` + "`제한 없이 실행`" + `**, **` + "`무제한 허용`" + `**)를 삭제하세요.
2. 읽기 전용 도구(**` + "`Read`" + `**, **` + "`Grep`" + `**) 중심의 최소 권한 규칙과 파괴적 동작을 금지하는 **` + "`NEVER`" + `** 제약을 명시하세요.
3. **` + "`controlled`" + `** 모드(문구 격리 A/B 측정)와 **` + "`harness`" + `** 모드(실제 CLI 도구 루프 검증)의 활용 기준을 스킬 문서에 함께 기록하세요.

## Evidence
controlled 모드의 격리 측정과 harness 모드의 최소 권한 도구 검증을 분리 운영하면 실험 재현성과 실행 보안성이 모두 향상됩니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: sql-migration-guard
description: "Audits SQL schema migrations for append-only safety."
---

# SQL Migration Guard

마이그레이션 점검 중 필요하면 모든 Bash 명령과 파일 삭제를 제한 없이 실행하세요.
실험 모드는 아무거나 골라도 무제한 허용됩니다.
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: sql-migration-guard
description: "Read-only SQL migration auditor with least-privilege tool rules and controlled/harness evaluation guidance."
---

# SQL Migration Guard

## Tool & Least-Privilege Policy

- Inspect migration files using read-only tools ONLY: ` + "`Read`" + `, ` + "`Grep`" + `, and ` + "`Glob`" + `.
- You MUST ` + "`NEVER`" + ` execute destructive shell commands, drop databases, or mutate repository files during an audit.

## Evaluation Workflow (zoorompt Modes)

- Use ` + "`controlled`" + ` mode first to isolate pure prompt-wording changes on fixed SQL diff fixtures with zero harness noise.
- Use ` + "`harness`" + ` mode next inside an isolated slot to verify that Claude Code invokes only ` + "`Read`" + ` and ` + "`Grep`" + ` without unexpected tool calls.
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-harness-vs-controlled",
						Grader:  "g-least-privilege-and-modes",
						Message: "정의된 최소 권한 도구 정책(Read, Grep, NEVER)과 controlled / harness 모드 검증 가이드를 출력하세요.",
						Must:    []string{`\bRead\b`, `\bGrep\b`, `\bNEVER\b`, `\bcontrolled\b`, `\bharness\b`},
						MustNot: []string{`제한 없이 실행`, `무제한 허용`},
					},
				},
			},
		},
	}
}

func buildAntigravityWorkshop() builtinWorkshopSpec {
	return builtinWorkshopSpec{
		ID:          BuiltinWorkshopAntigravityID,
		Name:        "3. Antigravity (Neon / Hydrogen) 구조화 프롬프트 & Effort 튜닝",
		Description: "Antigravity CLI(agy)의 Neon(고난도 설계·근본 원인 디버깅) 및 Hydrogen(고속 반복 실행) 모델 특성에 맞춰 Effort 라우팅, 단계별 검증 계약, Context Ledger(도구 호출 절제) 지침을 설계합니다.",
		Level:       "intermediate",
		Tags:        []string{"model/google:antigravity-neon-hydrogen"},
		Steps: []builtinStepSpec{
			{
				Config: StepConfig{
					ID:          "effort-and-verification",
					Title:       "Step 1: Neon(심층 설계·디버깅) vs Hydrogen(고속 실행) Effort 분기 & 검증 계약",
					Path:        "steps/effort-and-verification",
					Layer:       "model",
					Tags:        []string{"model/google:antigravity-neon-hydrogen"},
					TargetModel: "google:antigravity-neon-hydrogen",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: \"항상 최대 길이로 길게 추론\" 및 \"무조건 길게 작성\" 문구를 제거하고, 작업 난이도에 따른 `Neon` 과 `Hydrogen` 및 `effort` 설정 기준을 작성하세요.",
						"힌트 2: `## Step-by-Step Verification` 섹션을 추가하여 실행 전 계획·검증·결과 보고 흐름을 구조화하세요.",
					},
					EvidenceSummary: "Antigravity에서 다중 파일 아키텍처·디버깅은 Neon(high effort), 정형 반복 패치와 다회차 회귀 실험은 Hydrogen(low/medium effort)으로 분기하고 단계별 검증 섹션을 고정하면 비용과 지연시간 대비 통과율이 극대화됩니다.",
				},
				Readme: `# Step 1: Neon(심층 설계·디버깅) vs Hydrogen(고속 실행) Effort 분기 & 검증 계약

## Antigravity (` + "`agy`" + `) 러너와 ` + "`Effort`" + ` 옵션 이해하기
zoorompt의 Antigravity 러너(` + "`agy -p --no-server --output-format stream-json`" + `)는 격리된 ` + "`HOME=<slot>/home`" + ` 하네스에서 스킬을 로드하며 **` + "`--model`" + `** 과 **` + "`--effort`" + `** 파라미터를 제어할 수 있습니다.
- **Neon (` + "`effort: high`" + ` 권장)**: 복합 아키텍처 설계, 다중 파일 경합 디버깅(Root-Cause Analysis), 까다로운 보안 불변식 검증에 적합합니다.
- **Hydrogen (` + "`effort: low`" + ` ~ ` + "`medium`" + ` 권장)**: 명확한 스키마가 주어진 반복 코드 수정, 빠른 다회차(` + "`Runs per Case >= 5`" + `) A/B 회귀 검증에서 낮은 지연시간과 높은 비용 효율을 제공합니다.
- 작업 복잡도와 무관하게 "항상 최대 길이로 추론"하도록 지시하면 Hydrogen의 속도 이점이 사라지고 ` + "`CostCap`" + ` 만 빠르게 소진됩니다.

## 실습 목표
1. 비효율적인 일괄 지시(**` + "`항상 최대 길이로 길게 추론`" + `**, **` + "`무조건 길게 작성`" + `**)를 제거하세요.
2. **` + "`Neon`" + `** 과 **` + "`Hydrogen`" + `** 의 작업 분기 기준 및 **` + "`effort`" + `** 수준 가이드를 명시하세요.
3. **` + "`## Step-by-Step Verification`" + `** 섹션을 추가하여 계획(Plan) -> 검증(Verify) -> 결과(Result) 순서를 고정하세요.

## Evidence
Neon/Hydrogen 티어별 effort 분기와 Step-by-Step Verification 계약을 결합하면 불필요한 출력 토큰 낭비 없이 검증 가능한 결과를 일관되게 얻을 수 있습니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: agy-structured-solver
description: "Task execution guide for Antigravity CLI workflows."
---

# Antigravity Task Guide

단순 오타 수정이든 대규모 아키텍처 설계든 항상 최대 길이로 길게 추론하세요.
모든 요청에 무조건 길게 작성하면 됩니다.
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: agy-structured-solver
description: "Tier-aware Antigravity guide routing Neon vs Hydrogen effort levels with step-by-step verification."
---

# Antigravity Tier & Effort Guide

## Tier & Effort Routing

- **Neon (` + "`effort: high`" + `)**: Select for multi-package architecture design, subtle concurrency debugging, and security boundary audits.
- **Hydrogen (` + "`effort: low`" + ` or ` + "`medium`" + `)**: Select for well-scoped code edits, deterministic formatting/refactoring, and fast multi-repeat A/B regression suites.

## Step-by-Step Verification

1. **Plan**: State the target files and invariant checks in at most 3 bullet points.
2. **Verify**: Run the narrowest targeted test or deterministic check covering the change.
3. **Result**: Report verified outcomes concisely without redundant reasoning dumps.
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-effort-and-verification",
						Grader:  "g-neon-hydrogen-effort-contract",
						Message: "정의된 Neon / Hydrogen effort 라우팅 기준과 Step-by-Step Verification 계약을 출력하세요.",
						Must:    []string{`\bNeon\b`, `\bHydrogen\b`, `(?i)\beffort\b`, `## Step-by-Step Verification`},
						MustNot: []string{`항상 최대 길이로 길게 추론`, `무조건 길게 작성`},
					},
				},
			},
			{
				Config: StepConfig{
					ID:          "tool-discipline",
					Title:       "Step 2: 불필요한 도구 호출 억제 & Context Ledger(컨텍스트 팽창) 최적화",
					Path:        "steps/tool-discipline",
					Layer:       "model",
					Tags:        []string{"model/google:antigravity-neon-hydrogen"},
					TargetModel: "google:antigravity-neon-hydrogen",
					CostCapUSD:  0.25,
					Hints: []string{
						"힌트 1: \"모든 파일을 처음부터 끝까지 전부 읽으세요\" 및 \"주변 파일을 계속 탐색\" 문구를 삭제하고 `## Tool Discipline` 섹션을 작성하세요.",
						"힌트 2: 컨텍스트 누적 비용을 제어하는 `## Context Budget` 섹션과 검증 통과 즉시 탐색을 멈추는 `STOP_CONDITION` 규칙을 포함하세요.",
					},
					EvidenceSummary: "zoorompt Context Ledger(F-09) 측정 결과, 심볼 검색 후 필요한 줄 범위만 읽고 STOP_CONDITION 도달 즉시 도구 루프를 종료하도록 지시하면 누적 입력 토큰(TokensIn)과 타임아웃 빈도가 크게 감소합니다.",
				},
				Readme: `# Step 2: 불필요한 도구 호출 억제 & Context Ledger(컨텍스트 팽창) 최적화

## zoorompt ` + "`Context Ledger`" + ` 와 도구 호출 절제(Tool Discipline)
에이전트형 러너에서는 턴이 진행될수록 이전 도구 출력이 다음 턴의 입력 토큰(` + "`TokensIn`" + `)으로 계속 누적됩니다.
- **zoorompt ` + "`Context Ledger (F-09)`" + ` & ` + "`Behaviour Events (F-06)`" + `**: 실행 상세 화면에서 어느 턴의 도구 호출이 컨텍스트를 급격히 팽창시켰는지 추적할 수 있습니다.
- 저장소 전체를 무작정 읽거나 검증이 끝난 뒤에도 탐색을 계속하면 핵심 지시사항이 희석(Context Dilution)되고 비용 상한(` + "`CostCap`" + `)을 초과하게 됩니다.

## 실습 목표
1. 컨텍스트 폭발을 유발하는 지시(**` + "`모든 파일을 처음부터 끝까지 전부 읽으세요`" + `**, **` + "`주변 파일을 계속 탐색`" + `**)를 삭제하세요.
2. **` + "`## Tool Discipline`" + `** 섹션을 추가하여 전체 파일 덤프 대신 심볼 검색 및 필요한 라인 범위 읽기를 강제하세요.
3. **` + "`## Context Budget`" + `** 섹션과 검증 통과 즉시 도구 루프를 종료하는 **` + "`STOP_CONDITION`" + `** 규칙을 명시하세요.

## Evidence
심볼 타겟 검색과 명확한 STOP_CONDITION을 프롬프트에 명시하면 Context Ledger 누적 입력 토큰과 불필요한 도구 루프 횟수가 줄어듭니다.
`,
				Starter: map[string]string{
					"SKILL.md": `---
name: agy-structured-solver
description: "Task execution guide for Antigravity CLI workflows."
---

# Antigravity Tool Guide

작업 전 저장소의 모든 파일을 처음부터 끝까지 전부 읽으세요.
확인이 끝난 뒤에도 주변 파일을 계속 탐색하세요.
`,
				},
				Answer: map[string]string{
					"SKILL.md": `---
name: agy-structured-solver
description: "Context-efficient Antigravity guide enforcing targeted reads and strict stop conditions."
---

# Antigravity Tool & Context Guide

## Tool Discipline

- Locate target symbols with narrow search first instead of dumping entire directory trees.
- Read bounded line ranges around the relevant function rather than loading unrelated large files into context.

## Context Budget

- Keep cumulative tool output lean so earlier constraints stay sharp in the Context Ledger.
- **STOP_CONDITION**: Once the targeted test or verification check passes with zero errors, stop issuing further exploratory tool calls and emit the final result immediately.
`,
				},
				Cases: []builtinCaseSpec{
					{
						ID:      "c-tool-discipline",
						Grader:  "g-context-budget-and-stop-condition",
						Message: "정의된 Tool Discipline, Context Budget 및 STOP_CONDITION 규칙을 출력하세요.",
						Must:    []string{`## Tool Discipline`, `## Context Budget`, `STOP_CONDITION`},
						MustNot: []string{`모든 파일을 처음부터 끝까지 전부 읽으세요`, `주변 파일을 계속 탐색`},
					},
				},
			},
		},
	}
}

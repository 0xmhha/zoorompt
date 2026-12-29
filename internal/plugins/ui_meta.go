package plugins

import (
	"strings"
	"unicode/utf8"
)

// Canonical plugin extension point names (04-plugin-api.md §5, F-29..F-34).
const (
	ExtLinter       = "linter"
	ExtFormatter    = "formatter"
	ExtReviewer     = "reviewer"
	ExtSnippet      = "snippet"
	ExtGuidePack    = "guidePack"
	ExtGrader       = "grader"
	ExtLens         = "lens"
	ExtRedactor     = "redactor"
	ExtStorage      = "storage"
	ExtTutorialPack = "tutorialPack"
	ExtTheme        = "theme"
)

// Canonical sidebar icons for Remix / VS Code-style Left Nav Rail plugin panels.
const (
	IconLint    = "lint"
	IconFormat  = "format"
	IconReview  = "review"
	IconSnippet = "snippet"
	IconBook    = "book"
	IconGrade   = "grade"
	IconLens    = "lens"
	IconShield  = "shield"
	IconStorage = "storage"
	IconPalette = "palette"
	IconPuzzle  = "puzzle"
)

// Canonical plugin UI categories.
const (
	CategoryEditorAssistant = "Editor Assistant"
	CategoryEvaluation      = "Evaluation"
	CategoryKnowledge       = "Knowledge"
	CategorySecurityAndData = "Security & Data"
	CategoryAppearance      = "Appearance"
)

// Canonical host-rendered quick-action input modes (eliminating raw JSON editing in the UI).
const (
	InputModeActiveFiles      = "active_files"
	InputModeActiveFileText   = "active_file_text"
	InputModeTextInput        = "text_input"
	InputModeActiveExperiment = "active_experiment"
	InputModeNone             = "none"
)

const maxConciseSidebarRunes = 10

// PluginQuickAction describes a 1-click host-rendered UI action mapped to a real plugin JSON-RPC method.
type PluginQuickAction struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Method      string `json:"method"`
	InputMode   string `json:"inputMode"` // "active_files" | "active_file_text" | "text_input" | "active_experiment" | "none"
	Primary     bool   `json:"primary"`
}

// PluginUIContribution describes Remix / VS Code-style Left Rail & contextual workbench integration metadata
// derived deterministically from a plugin's manifest without requiring schema mutations.
type PluginUIContribution struct {
	SidebarIcon  string              `json:"sidebarIcon"`  // "lint"|"format"|"review"|"snippet"|"book"|"grade"|"lens"|"shield"|"storage"|"puzzle"
	SidebarLabel string              `json:"sidebarLabel"` // concise label for Left Nav Rail
	Category     string              `json:"category"`     // "Editor Assistant"|"Evaluation"|"Knowledge"|"Security & Data"
	Summary      string              `json:"summary"`      // plain-language explanation of what this plugin does
	WhereUsed    []string            `json:"whereUsed"`    // e.g. ["Left Rail Panel", "Editor Auto-Lint"]
	QuickActions []PluginQuickAction `json:"quickActions"` // 1-click host-rendered UI actions (no raw JSON editing!)
}

type extUISpec struct {
	Icon         string
	DefaultLabel string
	Category     string
	Summary      string
	WhereUsed    []string
	QuickActions []PluginQuickAction
}

// CanonicalExtensionPoints returns all 10 canonical interactive plugin extension points in display order.
func CanonicalExtensionPoints() []string {
	return []string{
		ExtLinter,
		ExtFormatter,
		ExtReviewer,
		ExtSnippet,
		ExtGuidePack,
		ExtGrader,
		ExtLens,
		ExtRedactor,
		ExtStorage,
		ExtTheme,
	}
}

// DeriveUIContribution derives Remix / VS Code-style Left Rail icon, concise sidebar label,
// category, Korean+English plain-language summary, integration touchpoints, and 1-click
// host-rendered QuickActions for any installed or catalog plugin.
func DeriveUIContribution(pluginID, name string, extensionPoints []string) PluginUIContribution {
	normalizedExts := normalizeExtensionPoints(extensionPoints)

	var matchedSpecs []extUISpec
	var matchedNames []string
	for _, ep := range normalizedExts {
		if sp, ok := lookupExtUISpec(ep); ok {
			matchedSpecs = append(matchedSpecs, sp)
			matchedNames = append(matchedNames, ep)
		}
	}

	if len(matchedSpecs) == 0 {
		label := deriveConciseFallbackLabel(pluginID, name, "Plugin")
		targetName := strings.TrimSpace(name)
		if targetName == "" {
			targetName = strings.TrimSpace(pluginID)
		}
		summary := "좌측 플러그인 패널에서 상태와 권한을 관리할 수 있는 확장 플러그인입니다. (Custom Workbench Extension)"
		if targetName != "" {
			summary = targetName + " — 좌측 플러그인 패널에서 상태와 권한을 확인하고 워크벤치 기능을 확장합니다. (Custom Workbench Extension)"
		}
		return PluginUIContribution{
			SidebarIcon:  IconPuzzle,
			SidebarLabel: label,
			Category:     CategoryEditorAssistant,
			Summary:      summary,
			WhereUsed:    []string{"Left Rail Panel", "Plugins Manager"},
			QuickActions: []PluginQuickAction{},
		}
	}

	primary := matchedSpecs[0]
	sidebarLabel := deriveSidebarLabel(pluginID, name, primary.DefaultLabel)

	whereUsed := make([]string, 0, len(primary.WhereUsed)*len(matchedSpecs))
	seenWhere := make(map[string]bool)
	for _, sp := range matchedSpecs {
		for _, loc := range sp.WhereUsed {
			if !seenWhere[loc] {
				seenWhere[loc] = true
				whereUsed = append(whereUsed, loc)
			}
		}
	}
	if len(whereUsed) == 0 {
		whereUsed = []string{"Left Rail Panel"}
	}

	actions := make([]PluginQuickAction, 0, len(primary.QuickActions)*len(matchedSpecs))
	seenMethod := make(map[string]bool)
	hasPrimary := false
	for _, sp := range matchedSpecs {
		for _, act := range sp.QuickActions {
			if seenMethod[act.Method] {
				continue
			}
			seenMethod[act.Method] = true
			cp := act
			if cp.Primary {
				if !hasPrimary {
					hasPrimary = true
				} else {
					cp.Primary = false
				}
			}
			actions = append(actions, cp)
		}
	}
	if len(actions) > 0 && !hasPrimary {
		actions[0].Primary = true
	}

	summary := primary.Summary
	if len(matchedNames) > 1 {
		summary = summary + " [복합 확장 포인트 / Combined Extension Points: " + strings.Join(matchedNames, ", ") + "]"
	}

	return PluginUIContribution{
		SidebarIcon:  primary.Icon,
		SidebarLabel: sidebarLabel,
		Category:     primary.Category,
		Summary:      summary,
		WhereUsed:    whereUsed,
		QuickActions: actions,
	}
}

func normalizeExtensionPoints(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		canon := canonicalizeExtName(item)
		if canon == "" || seen[canon] {
			continue
		}
		seen[canon] = true
		out = append(out, canon)
	}
	return out
}

func canonicalizeExtName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	switch strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(trimmed, "-", ""), "_", "")) {
	case "linter", "lint":
		return ExtLinter
	case "formatter", "format":
		return ExtFormatter
	case "reviewer", "review":
		return ExtReviewer
	case "snippet", "snippets":
		return ExtSnippet
	case "guidepack":
		return ExtGuidePack
	case "grader", "grade":
		return ExtGrader
	case "lens":
		return ExtLens
	case "redactor", "redact":
		return ExtRedactor
	case "storage":
		return ExtStorage
	case "tutorialpack":
		return ExtTutorialPack
	case "theme", "themes":
		return ExtTheme
	default:
		return trimmed
	}
}

func deriveSidebarLabel(pluginID, name, defaultRoleLabel string) string {
	trimmedName := strings.TrimSpace(name)
	if trimmedName != "" && utf8.RuneCountInString(trimmedName) <= maxConciseSidebarRunes {
		return trimmedName
	}
	if strings.TrimSpace(defaultRoleLabel) != "" {
		return defaultRoleLabel
	}
	return deriveConciseFallbackLabel(pluginID, name, "Plugin")
}

func deriveConciseFallbackLabel(pluginID, name, fallback string) string {
	candidate := strings.TrimSpace(name)
	if candidate == "" {
		id := strings.TrimSpace(pluginID)
		if idx := strings.LastIndex(id, "."); idx >= 0 && idx+1 < len(id) {
			id = id[idx+1:]
		}
		if idx := strings.LastIndex(id, "/"); idx >= 0 && idx+1 < len(id) {
			id = id[idx+1:]
		}
		candidate = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(id, "-", " "), "_", " "))
	}
	if candidate == "" {
		return fallback
	}
	if utf8.RuneCountInString(candidate) <= maxConciseSidebarRunes {
		return candidate
	}
	runes := []rune(candidate)
	return strings.TrimSpace(string(runes[:maxConciseSidebarRunes-1])) + "…"
}

func lookupExtUISpec(ext string) (extUISpec, bool) {
	switch ext {
	case ExtLinter:
		return extUISpec{
			Icon:         IconLint,
			DefaultLabel: "Linter",
			Category:     CategoryEditorAssistant,
			Summary:      "현재 프롬프트·SKILL.md의 모호한 표현(Hedging), 토큰 예산 초과, 하네스 호환성 문제를 정적 검사하고 즉시 적용 가능한 수정안(Candidate Fix)을 제안합니다. (Deterministic Prompt & Skill Linter)",
			WhereUsed:    []string{"Left Rail Panel", "Editor Auto-Lint", "Diagnostics & Candidate Fixes"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "linter-check",
					Label:       "현재 프롬프트 정적 검사 (Run Lint)",
					Description: "현재 편집 중인 프롬프트/SKILL.md 파일을 검사하여 진단 카드와 원클릭 수정 제안을 표시합니다.",
					Method:      "linter/check",
					InputMode:   InputModeActiveFiles,
					Primary:     true,
				},
			},
		}, true

	case ExtFormatter:
		return extUISpec{
			Icon:         IconFormat,
			DefaultLabel: "Format",
			Category:     CategoryEditorAssistant,
			Summary:      "원본을 직접 덮어쓰지 않고 YAML Frontmatter 간격과 마크다운 구조를 정규화한 안전한 편집 후보(Candidate Edits)를 생성합니다. (Candidate-Only Prompt Formatter)",
			WhereUsed:    []string{"Left Rail Panel", "Editor Format Preview", "Candidate Diff Drawer"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "formatter-format",
					Label:       "포맷 정리 미리보기 (Format Preview)",
					Description: "열려 있는 프롬프트/SKILL.md의 Frontmatter 및 공백 정규화 Diff를 미리 생성합니다.",
					Method:      "formatter/format",
					InputMode:   InputModeActiveFiles,
					Primary:     true,
				},
			},
		}, true

	case ExtReviewer:
		return extUISpec{
			Icon:         IconReview,
			DefaultLabel: "Review",
			Category:     CategoryEditorAssistant,
			Summary:      "활성 프롬프트 엔지니어링 가이드셋(Common·Vendor·Model)의 원문 근거(Citation)를 인용해 프롬프트 품질을 리뷰하고 개선 패치를 제안합니다. (Guide-Cited Prompt Reviewer)",
			WhereUsed:    []string{"Left Rail Panel", "Editor Review Tab", "Guide Citation Cards"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "reviewer-review",
					Label:       "가이드 근거 리뷰 실행 (Review Prompt)",
					Description: "활성 가이드셋과 현재 프롬프트를 대조하여 인용 근거가 검증된 리뷰 진단을 실행합니다.",
					Method:      "reviewer/review",
					InputMode:   InputModeActiveFiles,
					Primary:     true,
				},
			},
		}, true

	case ExtSnippet:
		return extUISpec{
			Icon:         IconSnippet,
			DefaultLabel: "Snippets",
			Category:     CategoryKnowledge,
			Summary:      "검증된 제약 조건(MUST/ONLY), 출력 형식 계약(Output Contract), 근거 인용 블록 등 재사용 가능한 프롬프트 스니펫을 조회·확장합니다. (Reusable Prompt & Skill Snippets)",
			WhereUsed:    []string{"Left Rail Panel", "Editor Snippet Picker", "Template Variable Expander"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "snippet-list",
					Label:       "스니펫 목록 불러오기 (Browse Snippets)",
					Description: "사용 가능한 프롬프트·스킬 스니펫 템플릿 목록과 대상 모델 태그를 조회합니다.",
					Method:      "snippet/list",
					InputMode:   InputModeNone,
					Primary:     true,
				},
				{
					ID:          "snippet-expand",
					Label:       "스니펫 변수 치환 확장 (Expand Snippet)",
					Description: "선택한 스니펫 ID에 변수를 채워 에디터에 바로 삽입할 프롬프트 블록을 생성합니다.",
					Method:      "snippet/expand",
					InputMode:   InputModeTextInput,
					Primary:     false,
				},
			},
		}, true

	case ExtGuidePack:
		return extUISpec{
			Icon:         IconBook,
			DefaultLabel: "Guides",
			Category:     CategoryKnowledge,
			Summary:      "Common·Vendor·Model 계층별 프롬프트 엔지니어링 가이드라인(출처 URL·원문 인용·SHA-256 해시 포함)을 워크벤치 가이드 라이브러리로 동기화합니다. (Layered Prompt Engineering Guide Pack)",
			WhereUsed:    []string{"Left Rail Panel", "Guides Library", "Reviewer Citation Grounding"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "guidepack-export",
					Label:       "가이드팩 항목 조회·동기화 (Preview Guide Pack)",
					Description: "플러그인이 제공하는 계층형 프롬프트 가이드 항목을 내보내고 미리 확인합니다.",
					Method:      "guidePack/export",
					InputMode:   InputModeNone,
					Primary:     true,
				},
			},
		}, true

	case ExtGrader:
		return extUISpec{
			Icon:         IconGrade,
			DefaultLabel: "Grader",
			Category:     CategoryEvaluation,
			Summary:      "실행 완료 후 정제된 트레이스(cleanedTrace)와 응답 산출물을 검사하여 결정론적 또는 커스텀 규칙 기반 Pass/Fail 채점을 수행합니다. (Post-Run Cleaned-Trace Grader)",
			WhereUsed:    []string{"Left Rail Panel", "Experiment Case Graders", "Playground & Tutorial Checks"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "grader-grade",
					Label:       "실험 실행 채점 테스트 (Run Grader)",
					Description: "현재 선택된 실험/실행의 정제된 산출물(reply·cleanedTrace)을 대상으로 채점기를 실행합니다.",
					Method:      "grader/grade",
					InputMode:   InputModeActiveExperiment,
					Primary:     true,
				},
			},
		}, true

	case ExtLens:
		return extUISpec{
			Icon:         IconLens,
			DefaultLabel: "Lens",
			Category:     CategoryEvaluation,
			Summary:      "A/B 실험의 Arm A vs Arm B 실행 트레이스 차이를 비교 분석하여 실행 근거가 인용된 주장(Cited Claims)과 후속 개선안을 도출합니다. (A/B Experiment Analysis Lens)",
			WhereUsed:    []string{"Left Rail Panel", "Experiment Analysis Tab", "Claims & Follow-up Loop"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "lens-analyse",
					Label:       "A/B 실험 비교 분석 (Analyse Experiment)",
					Description: "선택된 A/B 실험의 Arm 간 승패 원인을 분석하고 근거 실행이 연결된 Claim을 생성합니다.",
					Method:      "lens/analyse",
					InputMode:   InputModeActiveExperiment,
					Primary:     true,
				},
			},
		}, true

	case ExtRedactor:
		return extUISpec{
			Icon:         IconShield,
			DefaultLabel: "Redact",
			Category:     CategorySecurityAndData,
			Summary:      "외부 모델 호출·내보내기 전에 이메일, 전화번호, 식별자 등 민감정보(PII)를 로컬에서 마스킹하며 오류 시 전송을 즉시 차단(Fail-Closed)합니다. (Fail-Closed Local PII Redactor)",
			WhereUsed:    []string{"Left Rail Panel", "Egress Gate (redacted DataClass)", "Local Redaction Preview"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "redactor-redact",
					Label:       "민감정보 마스킹 미리보기 (Preview Redaction)",
					Description: "현재 프롬프트 텍스트에서 마스킹되는 민감정보 항목과 치환 건수를 로컬에서 미리 점검합니다.",
					Method:      "redactor/redact",
					InputMode:   InputModeActiveFileText,
					Primary:     true,
				},
			},
		}, true

	case ExtStorage:
		return extUISpec{
			Icon:         IconStorage,
			DefaultLabel: "Storage",
			Category:     CategorySecurityAndData,
			Summary:      "age로 암호화된 백업 아카이브 스냅샷만 안전하게 보관·조회합니다(평문 local-only 데이터 전송 원천 차단). (Encrypted Archive Storage Backend)",
			WhereUsed:    []string{"Left Rail Panel", "Settings -> Encrypted Backup", "Snapshot Restore"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "storage-list",
					Label:       "암호화 백업 스냅샷 조회 (List Snapshots)",
					Description: "스토리지 백엔드에 보관된 암호화 백업 스냅샷 목록과 매니페스트 해시를 조회합니다.",
					Method:      "storage/list",
					InputMode:   InputModeNone,
					Primary:     true,
				},
			},
		}, true

	case ExtTutorialPack:
		return extUISpec{
			Icon:         IconBook,
			DefaultLabel: "Tutorial",
			Category:     CategoryKnowledge,
			Summary:      "대화형 프롬프트·스킬 실습 워크숍 패키지를 워크벤치 학습 탭에 제공합니다. (Interactive Workshop Pack)",
			WhereUsed:    []string{"Left Rail Panel", "Learn / Workshops"},
			QuickActions: []PluginQuickAction{},
		}, true

	case ExtTheme:
		return extUISpec{
			Icon:         IconPalette,
			DefaultLabel: "Theme",
			Category:     CategoryAppearance,
			Summary:      "워크벤치의 라이트·다크 OKLCH 컬러 토큰과 시맨틱 강조색을 CSP 안전 JSON 토큰으로 커스터마이징하는 테마 플러그인입니다. (CSP-Safe Pluggable Workbench Theme)",
			WhereUsed:    []string{"Left Rail Panel", "TopBar Theme Picker", "Settings -> Appearance"},
			QuickActions: []PluginQuickAction{
				{
					ID:          "theme-get-tokens",
					Label:       "테마 토큰 미리보기 및 적용 준비 (Load Theme Tokens)",
					Description: "플러그인이 제공하는 라이트·다크 컬러 토큰을 보안 검증 후 불러옵니다.",
					Method:      "theme/getTokens",
					InputMode:   InputModeNone,
					Primary:     true,
				},
			},
		}, true

	default:
		return extUISpec{}, false
	}
}

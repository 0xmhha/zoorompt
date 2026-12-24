# 202. Wave 1B — Built-in Starter Interactive Workshops & Remix / VS Code-Style Plugin UI Contribution Metadata (`internal/tutorial/`, `internal/plugins/`)

- **Date**: 2026-12-24
- **Branch / Track**: `feat/usable-workbench-v1` / Track W1-B
- **Owned Paths**:
  - `internal/tutorial/builtin.go`
  - `internal/tutorial/builtin_test.go`
  - `internal/plugins/ui_meta.go`
  - `internal/plugins/ui_meta_test.go`
  - `docs/history/202-w1b-builtin-tutorials-plugin-ui.md`
- **Status**: **COMPLETE & VERIFIED** (`go test -race -count=1 ./internal/tutorial ./internal/plugins`, `CGO_ENABLED=0 go test -count=1 ./internal/tutorial ./internal/plugins`, and `go vet ./internal/tutorial ./internal/plugins` 100% PASS)

---

## 1. Task Received

1. **Built-in Starter Interactive Workshops (`internal/tutorial/builtin.go` & `internal/tutorial/builtin_test.go`)**:
   - Export `EnsureBuiltinWorkshops(ctx context.Context, mgr *Manager) (int, error)` idempotently seeding 3 rich, hands-on Korean+English interactive workshops through full `tutorial.Manager.ImportWorkshop` validation, CAS starter-version recording, isolated `shareable` project creation, and disk persistence:
     1. `zoorompt-quickstart` (`layer: common`, `target_model: all`, title `"1. 프롬프트·스킬 디버깅 & A/B 최적화 첫걸음"`) — 3 steps (`remove-hedging`, `output-contract`, `debug-and-verify`).
     2. `claude-opus-sonnet-skills` (`layer: vendor`, `target_model: anthropic:claude-code`, title `"2. Claude Code (Opus / Sonnet) SKILL.md 설계 & 하네스 제어"`) — 2 steps (`skill-frontmatter-trigger`, `harness-vs-controlled`).
     3. `antigravity-neon-hydrogen-prompts` (`layer: model`, `target_model: google:antigravity-neon-hydrogen`, title `"3. Antigravity (Neon / Hydrogen) 구조화 프롬프트 & Effort 튜닝"`) — 2 steps (`effort-and-verification`, `tool-discipline`).
   - Verify in `internal/tutorial/builtin_test.go` that EVERY step's `starter` fails its deterministic regex grader and EVERY step's `solution` (`answer`) passes its deterministic regex grader with zero F-37 structural warnings/errors.
2. **Remix / VS Code-Style Plugin UI Contribution Metadata (`internal/plugins/ui_meta.go` & `internal/plugins/ui_meta_test.go`)**:
   - Export pure additive structs `PluginQuickAction` and `PluginUIContribution`.
   - Export `DeriveUIContribution(pluginID, name string, extensionPoints []string) PluginUIContribution` covering all 9 canonical extension points (`linter`, `formatter`, `reviewer`, `snippet`, `guidePack`, `grader`, `lens`, `redactor`, `storage`) and mapping 1-click host-rendered `QuickActions` to all 10 JSON-RPC methods (`linter/check`, `formatter/format`, `reviewer/review`, `snippet/list`, `snippet/expand`, `guidePack/export`, `grader/grade`, `lens/analyse`, `redactor/redact`, `storage/list`).

---

## 2. Files Created

| File | Action | Summary |
|---|---|---|
| `internal/tutorial/builtin.go` | Created | Implemented `EnsureBuiltinWorkshops`, `BuiltinWorkshopIDs`, macOS `/private/tmp` staging guard, and 3 practical multi-step interactive workshops (7 steps total) with Korean+English guides, progressive hints, starter/solution `SKILL.md` files, and deterministic regex `cases.json` suites. |
| `internal/tutorial/builtin_test.go` | Created | Verified seeding, idempotency across repeated calls and manager reloads, partial pre-existing workshop preservation, zero F-37 structural diagnostics on verified answers, and 100% `starter` FAIL / `solution` PASS across all 7 steps via both `grade.EvaluateRun` and `Manager.CheckStep`. |
| `internal/plugins/ui_meta.go` | Created | Implemented `PluginQuickAction`, `PluginUIContribution`, canonical extension/icon/category/input-mode constants, `CanonicalExtensionPoints`, and `DeriveUIContribution` across all 9 canonical extension points plus multi-extension composition and safe `"puzzle"` fallback. |
| `internal/plugins/ui_meta_test.go` | Created | Verified all 9 canonical extension points, all 10 JSON-RPC quick-action methods, Left Nav Rail concise label width (`<= 22` runes), JSON contract serialization (zero `null` slices), multi-extension merging with single `Primary` CTA, fallback behavior, and defensive slice isolation. |
| `docs/history/202-w1b-builtin-tutorials-plugin-ui.md` | Created | Recorded task scope, exported contracts, and verification results for W1-B. |

---

## 3. Exact Exported Symbols & Contracts

### `internal/tutorial` (`internal/tutorial/builtin.go`)
- Constants:
  - `BuiltinWorkshopQuickstartID = "zoorompt-quickstart"`
  - `BuiltinWorkshopClaudeSkillsID = "claude-opus-sonnet-skills"`
  - `BuiltinWorkshopAntigravityID = "antigravity-neon-hydrogen-prompts"`
- Functions:
  - `BuiltinWorkshopIDs() []string`
  - `EnsureBuiltinWorkshops(ctx context.Context, mgr *Manager) (int, error)`

### `internal/plugins` (`internal/plugins/ui_meta.go`)
- Types:
  - `PluginQuickAction` (`id`, `label`, `description`, `method`, `inputMode`, `primary`)
  - `PluginUIContribution` (`sidebarIcon`, `sidebarLabel`, `category`, `summary`, `whereUsed`, `quickActions`)
- Constants:
  - Extension points: `ExtLinter`, `ExtFormatter`, `ExtReviewer`, `ExtSnippet`, `ExtGuidePack`, `ExtGrader`, `ExtLens`, `ExtRedactor`, `ExtStorage`, `ExtTutorialPack`
  - Icons: `IconLint`, `IconFormat`, `IconReview`, `IconSnippet`, `IconBook`, `IconGrade`, `IconLens`, `IconShield`, `IconStorage`, `IconPuzzle`
  - Categories: `CategoryEditorAssistant`, `CategoryEvaluation`, `CategoryKnowledge`, `CategorySecurityAndData`
  - Input modes: `InputModeActiveFiles`, `InputModeActiveFileText`, `InputModeTextInput`, `InputModeActiveExperiment`, `InputModeNone`
- Functions:
  - `CanonicalExtensionPoints() []string`
  - `DeriveUIContribution(pluginID, name string, extensionPoints []string) PluginUIContribution`

---

## 4. Verification Run

- `go test -race -count=1 ./internal/tutorial ./internal/plugins` -> **PASS** (`internal/tutorial` 16.1s, `internal/plugins` 16.8s)
- `CGO_ENABLED=0 go test -count=1 ./internal/tutorial ./internal/plugins` -> **PASS** (`internal/tutorial` 27.7s, `internal/plugins` 24.7s)
- `go vet ./internal/tutorial ./internal/plugins` -> **PASS**
- `TestPackageImportBoundaryAndAppendOnly` (`internal/tutorial`) & `TestImportInvariantZeroRunnersImport` (`internal/plugins`) -> **PASS** (zero disallowed imports, zero SQL `UPDATE`, zero CGo, zero repo artifacts per `N-07`, zero secrets per `N-08`)

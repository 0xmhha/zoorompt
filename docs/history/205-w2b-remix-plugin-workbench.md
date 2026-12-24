# 205 — W2-B: Remix-Style Plugin Rail & Workbench Panel

- **Branch**: `feat/usable-workbench-v1`
- **Role**: W2-B — Remix-Style Plugin Rail & Workbench Engineer
- **Owned Files**:
  - `web/src/components/UnifiedNavRail.tsx` (upgraded)
  - `web/src/views/PluginWorkbenchPanel.tsx` (new)
  - `web/src/views/PluginsGuardView.tsx` (upgraded)
  - `docs/history/205-w2b-remix-plugin-workbench.md` (new)

## Summary of Changes

### 1. `web/src/components/UnifiedNavRail.tsx`
- Added `Playbook` (`⌘7`, `IconPlaybook`) immediately after `Timeline` (`⌘3`) while preserving canonical `⌘1..⌘6` shortcuts for existing destinations.
- Extended `UnifiedNavRailProps` with backward-compatible optional props:
  - `installedPlugins?: InstalledPluginDTO[]`
  - `activePluginInstallId?: string | null`
  - `onSelectPluginPanel?: (installId: string) => void`
- Added a Remix IDE / VS Code Activity Bar-style **Active Plugins** section separated by `.nav-rail-divider`:
  - Filters `status === "approved"` plugins and renders each with `<PluginIcon icon={plugin.ui?.sidebarIcon} size={17} />`, green `.nav-plugin-dot` indicator, concise `sidebarLabel`, informative Korean tooltip, active state highlight (`activeNav === "plugin_panel" && activePluginInstallId === plugin.installId`), and click navigation via `onSelectPluginPanel?.(plugin.installId)`.
  - When 0 plugins are active and the rail is expanded, displays a compact `+ Add Plugin` button navigating to `"plugins"`.

### 2. `web/src/views/PluginWorkbenchPanel.tsx` (NEW)
- Exported `PluginWorkbenchPanelProps` and `PluginWorkbenchPanel` providing a zero-raw-JSON dedicated workspace panel for any installed plugin:
  - **Header Bar**: `<PluginIcon>`, plugin name, version, trust tier, category badge, `<HelpTip>`, ON/OFF switch (`onTogglePluginStatus`), and `"플러그인 관리로 이동"` (`onOpenPluginManager`).
  - **Overview & Context Binding Strip**: plain-language summary, `"적용 위치 (Where Used)"` pills, live bound project/file/version indicator, and `tree_sha256` prefix.
  - **One-Click Interactive Quick Actions**: driven by `plugin.ui?.quickActions` (with deterministic fallback derivation from `extensionPoints`), automatically constructing backend-aligned JSON-RPC params matching `internal/plugins/types.go` (`linter/check`, `formatter/format`, `reviewer/review`, `redactor/redact` with `contentType: "text/markdown"`, `snippet/list`, `snippet/expand`, `guidePack/export`, `grader/grade`, `lens/analyse`, `storage/list`), plus 1-click `"이 가이드 팩을 프로젝트에 가져오기 (Import Guides)"` for `guidePack` plugins.
  - **Rich Human-Readable Result Renderer**:
    - `diagnostics` (Linter/Reviewer): severity badges, file:line jump (`onJumpToLine`), citations, and 1-click `"수정안 적용 (새 버전 저장)"` (`onApplyCandidateFix`).
    - `uiCards`: rendered through sanitized `<DeclarativeUICards />`.
    - `edits` / `formatted` (Formatter): computes live preview via `applyLSPTextEdits` with 1-click `"포맷 결과로 새 버전 저장"` (`onApplyFormattedContent`).
    - `snippets`: structured cards with `"현재 프롬프트 끝에 삽입 (새 버전 저장)"` (`onInsertSnippetText`), variable expansion, and copy button.
    - `entries` (GuidePack): structured layered guide cards with quote, summary, and source URL.
    - `redactedText` / `text`: Before vs Redacted side-by-side comparison (and insert/copy for expanded text).
    - Also renders Grader verdicts (`result`/`reason`/`metrics`), Lens claims & suggested edits, and Storage snapshot tables.
  - **Developer Raw JSON-RPC Drawer**: collapsible `<details>` at the bottom showing last request/response JSON plus a manual JSON-RPC invoker.

### 3. `web/src/views/PluginsGuardView.tsx`
- Preserved 100% of existing props and exported `PluginInvokeMethod`; added optional `onScanCatalogPlugin?: (pluginId: string) => Promise<void>` and `onOpenPluginPanel?: (installId: string) => void`.
- Added top summary banner (`"설치됨 N개 · 왼쪽 메뉴 활성화 M개"`) and `<HelpTip>` explaining process-isolated stdio plugins + 3-layer security guard + left rail panels.
- Upgraded **Installed Plugins** to Remix-style cards with `<PluginIcon>`, category/summary/`whereUsed` pills, clear `.toggle-switch` (`"활성 (왼쪽 메뉴 표시됨)"` vs `"비활성"`), `"패널 열기 →"`, and `"Revoke"`.
- Upgraded **Bundled Catalog (9 Reference Plugins)** with category filter chips, `<PluginIcon>`, summary/`whereUsed` badges, `"설치됨 ✓"` indicator, and 1-click `"스캔 & 설치 준비"` button (using `onScanCatalogPlugin` or falling back to `onScanSource`).
- Positioned the **3-Layer Security Guard Review Panel** directly below the catalog with auto-scroll & checkbox reset on new `scanReport`, Korean 3-layer checklist copy, and `"승인 & 설치 (왼쪽 메뉴에 추가)"` CTA.
- Moved manual local/Git scanner, raw JSON-RPC test runner, and Rule Evidence Ledger into tidy collapsible `<details>` blocks.

## CSS Classes Introduced (CSP-Safe — Zero Inline Styles)
- `UnifiedNavRail`: `.nav-rail-top`, `.nav-rail-divider`, `.nav-plugin-section`, `.nav-section-header`, `.nav-section-count`, `.nav-plugin-list`, `.nav-plugin-item`, `.nav-plugin-icon-wrap`, `.nav-plugin-dot`, `.nav-plugin-add`
- `PluginWorkbenchPanel` & `PluginsGuardView`: `.plugin-workbench-panel`, `.plugin-header-icon`, `.plugin-overview-card`, `.plugin-context-strip`, `.plugin-summary-banner`, `.plugin-card-grid`, `.plugin-card`, `.plugin-card-icon`, `.plugin-catalog-grid`, `.plugin-catalog-card`, `.plugin-guard-review`, `.plugin-dev-details`, `.toggle-switch`, `.toggle-switch.is-on`

## Verification
- `npm --prefix web run typecheck`: **PASS** (`tsc --noEmit`, 0 errors)
- `npm --prefix web test`: **PASS** (2 test files, 41/41 tests passed)
- CSP audit (`grep -n "style="` across all 3 TSX files): **PASS** (0 inline `style` attributes)

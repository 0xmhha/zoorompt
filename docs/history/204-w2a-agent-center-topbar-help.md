# 204 — W2-A: AI Agent Connection Center Modal & TopBar Chrome Upgrade

## Scope & Owned Files
- `web/src/components/AgentConnectModal.tsx` (NEW)
- `web/src/components/TopBar.tsx` (UPGRADED)
- `docs/history/204-w2a-agent-center-topbar-help.md` (NEW)

## What Was Implemented

### 1. `web/src/components/AgentConnectModal.tsx`
- Exported `AgentConnectModalProps` and `AgentConnectModal`:
  ```ts
  export interface AgentConnectModalProps {
    open: boolean;
    runnerDetails: RunnerDetailDTO[];
    runnerConfig: RunnerConfigDTO | null;
    secretsStatus: SecretStatusItem[];
    selectedRunner: string;
    selectedModel: string;
    selectedEffort: EffortLevel;
    loading?: boolean;
    onClose: () => void;
    onRefresh: () => Promise<void>;
    onSelectAgent: (runner: string, model: string, effort?: EffortLevel) => void;
    onTestRunner: (
      runner: string,
      model: string,
      effort?: EffortLevel,
    ) => Promise<RunnerTestResultDTO>;
    onSaveConfig: (cfg: RunnerConfigDTO) => Promise<RunnerConfigDTO | null>;
    onSaveSecret: (provider: string, secretValue: string) => Promise<void>;
  }
  ```
- **Header**: `"AI Agent Connection Center"` with `IconAgent`, inline `<HelpTip>`, Korean priority summary (**1순위 Claude Code Opus/Sonnet · 2순위 Antigravity Neon/Hydrogen** · Claude API · Ollama · OpenAI · Codex), Refresh (`onRefresh`), and Close (`Esc` key & backdrop click supported).
- **Priority-Ordered Runner Cards (`.runner-card`, `.runner-card.active`)**:
  - Live status dot (`dot-pass` when `available && authReady`, `dot-warn` when available but auth required, `dot-fail` when unavailable).
  - Friendly name, runner ID, priority badge (`#1`..`#6`), detected CLI `version`, `resolvedPath`, capability badges (`127.0.0.1`, `harness`, `controlled`), auth readiness pill (`연결 준비됨` / `인증 필요`), `authHint`, and `description`.
  - **Recommended Model Chips (`.runner-model-chips` / `.runner-model-chip`)**: Clickable per-card model picker highlighting priority models (`opus`, `sonnet`, `gemini-4-neon-high`, `gemini-4-hydrogen-high`) and `m.recommended`.
  - **Actions**:
    - `"이 에이전트 사용 (Use Agent)"`: calls `onSelectAgent`, persists default runner/model/effort via `onSaveConfig`, and closes the modal.
    - `"연결 테스트 (Test Live)"`: calls `onTestRunner(r.id, chosenModel, selectedEffort)` and renders an inline `.runner-test-result` banner showing either green `PASS · 응답 모델: <answeredModel> · <latencyMs>ms · "<replyPreview>"` or red `FAIL · <error>` with actionable `<remediation>`.
  - **Collapsible `<details>` per card**:
    - CLI runners (`claudecode`, `antigravity`, `codex`): Custom binary path override (`binaryOverrides[r.id]`) + `"경로 저장 & 재탐지"` (`onSaveConfig` + `onRefresh`).
    - API runners (`claudeapi`, `openai`): Quick Keychain API key `<input type="password">` (`anthropic_api_key` / `openai_api_key`) + `"Keychain에 저장"` (`onSaveSecret` + `onRefresh`). Strictly adheres to N-08: input state is cleared immediately on submit before awaiting the request and cleared on modal close.

### 2. `web/src/components/TopBar.tsx`
- **Backward-Compatible `TopBarProps`** (all new props optional with safe defaults):
  - `runnerDetails?: RunnerDetailDTO[]` (default `[]`)
  - `uiMode?: UIExperienceMode` (default `"guided"`)
  - `onSetUIMode?: (mode: UIExperienceMode) => void`
  - `onOpenAgentCenter?: () => void`
- **Updated `defaultModelForRunner(runnerId)`**:
  - `claudecode` -> `"sonnet"`
  - `claudeapi` -> `"claude-sonnet-4-6"`
  - `antigravity` / `agy` -> `"gemini-4-neon-high"`
  - `openai` -> `"gpt-4o"`
  - `codex` -> `"o4-mini"`
  - `ollama` -> `"llama3.2:latest"`
- **`.topbar-left`**: Added inline `<HelpTip align="left">` beside the privacy class chip (`local-only` / `redacted` / `shareable`) explaining each data class and current project impact.
- **`.topbar-center`**:
  - Priority-sorted runner dropdown backed by `runnerDetails` (falling back to `runners`), with live availability dot (`dot-pass` / `dot-warn`).
  - **Smart Model `<select>`**: Populated from the active runner's `recommendedModels` (with built-in fallbacks for Claude Code, Antigravity, Claude API, Ollama, OpenAI, Codex) plus a `"Custom..."` option that reveals a compact inline `<input>` when selected or when using a custom model ID.
  - Inline `<HelpTip>` beside `harness/controlled` explaining real harness execution vs `--bare` controlled isolation (API key required).
  - Inline `<HelpTip>` beside `effort` (`low`/`medium`/`high`) explaining reasoning depth vs latency/cost.
  - Clickable `"Agents"` pill button (`IconAgent` + live status dot, `data-testid="topbar-agents-btn"`) opening `AgentConnectModal` via `onOpenAgentCenter`.
- **`.topbar-right`**:
  - Added `.guided-mode-pill` (`"간편 모드"` vs `"고급 모드"`, `data-testid="topbar-ui-mode-toggle"`) calling `onSetUIMode`, paired with `<HelpTip align="right">`.
  - Layout preset `<select>` is shown in Advanced mode (`uiMode === "advanced"`) to keep Guided mode uncluttered.

## Constraints & Verification
- **Strict CSP**: Verified zero inline `style=` attributes in `AgentConnectModal.tsx` and `TopBar.tsx`.
- **N-08 Secrets**: Password drafts in `AgentConnectModal.tsx` are cleared immediately on submit and on close; secret values are never echoed or persisted.
- **TypeScript (`npm --prefix web run typecheck`)**: PASS (`tsc --noEmit`, 0 errors).
- **Unit Tests (`npm --prefix web test`)**: PASS (`2 passed`, `41 passed (41)`).

# Product v2 Architecture — Atomic Unified `AgentManager` (`Client` vs `LLM API`), Verified-Only Exposure, `ClientConfigDir` & `~/.zoorompt` Workspace, and HuggingFace / Ollama Extensibility

- **Status**: Author Approved (2026-12-30)
- **Branch**: `feat/unified-agent-manager`
- **Core Architectural Principles**:
  - **Atomic, Single-Responsibility Modules**: Every package and React component owns ONE clear responsibility and composes cleanly upward with zero duplicated dispatch switches.
  - **Strict Interface Contracts**: `AgentClient` (`claudecode`, `codex`, `antigravity`) and `ModelAPIProvider` (`anthropic`, `openai`, `ollama`, `huggingface`) share a common `Provider` interface while enforcing category-specific contracts at compile time so no implementation can silently omit required behavior.
  - **Single Entry Point (`AgentManager`)**: Every subsystem (Editor quick run, Playground A/B, AI Prompt Optimize, Review, Connection Test, Discovery, Doctor) routes through `AgentManager` rather than performing ad-hoc runner lookups or fallback chains.
  - **Verified-Only Active Exposure (Author Decision A1)**: Only providers that pass a real live `Test Connection` round-trip (`verified === true`, matched against current config fingerprint) are selectable in agent/model list boxes. Unverified providers appear in a visually distinct disabled section at the bottom of the dropdown with a direct CTA opening the Agent Connection Center.
  - **Directory Terminology Precision (Author Decision A2)**: Strictly separate three distinct directories:
    1. **`clientConfigDir` (에이전트 설정 홈 · Client Home)**: Client-specific global home directory containing global instructions, skills, plugins, and CLI settings — **`~/.claude`** (Claude Code), **`~/.codex`** (Codex), **`~/.gemini`** (Antigravity). Inspected read-only for metadata during connection testing; **never mutated** during isolated execution (`F-10` / `N-12`).
    2. **`workspaceDir` (프롬프트 워크스페이스 폴더)**: User's prompt/skill authoring workspace directory, defaulting to **`~/.zoorompt`** (configurable). Completely separate from internal app data (`~/Library/Application Support/zoorompt/`, `N-07`).
    3. **`dataDir` (내부 앱 데이터 디렉터리)**: zoorompt's internal SQLite DB, blobs, audit log, and `agent_config.json` (`~/Library/Application Support/zoorompt/`, never inside a git repo).
  - **First-Class HuggingFace & Ollama Extensibility (Author Decision A3)**: Shared atomic OpenAI-compatible HTTP client (`internal/agent/api/openaicompat`) powers OpenAI, **HuggingFace Inference Router (`https://router.huggingface.co/v1`)**, **self-hosted TGI / vLLM OpenAI-compatible endpoints**, and **Ollama (`http://127.0.0.1:11434`, loopback-enforced)**.
- **Security Invariants**: `N-06` (pure Go `CGO_ENABLED=0`), `N-07` (zero raw data/DB in git repo), `N-08` (OS Keychain only for `anthropic_api_key`, `openai_api_key`, `huggingface_token`; never written to `agent_config.json` or logs), `N-10` (strict CSP, zero inline `style=`), `INF-15` (`hf_...` token scanning in `internal/egress/secretscan.go`), `D-20` (Go↔`contract.json`↔Zod `.strict()` parity), `D-21` (`web/dist` === `internal/webui/dist`).

---

## 1. High-Level Atomic Architecture

```mermaid
flowchart TB
    subgraph Callers["API Handlers & Engine Callers"]
        H1["handlers_agents.go (/api/agents/*)"]
        H2["handlers_runners_ext.go (compat /api/runners/*)"]
        H3["handlers_optimize.go (AI Optimize)"]
        H4["handlers_experiments.go (Playground & A/B)"]
        H5["handlers_system.go (Doctor & Secrets)"]
    end

    subgraph Core["internal/agent (Atomic Composable Layer)"]
        Mgr["manager.AgentManager (Single Entry Point)"]
        Cfg["config.Store (agent_config.json 0600\nworkspaceDir · clientConfigDir · verifiedConnections)"]
        CliMgr["client.Manager (AgentClientManager)"]
        ApiMgr["api.Manager (AgentAPIManager)"]
        OAI["api.OpenAICompatClient (Shared Atomic HTTP)"]
    end

    subgraph Clients["AI Agent Clients (contracts.AgentClient)"]
        CC["claudecode (~/.claude)"]
        CX["codex (~/.codex)"]
        AG["antigravity (~/.gemini)"]
    end

    subgraph APIs["LLM API Providers (contracts.ModelAPIProvider)"]
        AN["anthropic (claudeapi)"]
        OP["openai"]
        OL["ollama (127.0.0.1 loopback)"]
        HF["huggingface (Router + TGI/vLLM)"]
    end

    subgraph Security["Trusted Security Core"]
        EG["internal/egress (27-row Gate + Loopback + INF-15)"]
        KC["internal/secrets (OS Keychain: anthropic/openai/huggingface)"]
        RN["internal/runners (Isolated F-10/N-12 Execution Engine)"]
    end

    H1 & H2 & H3 & H4 & H5 --> Mgr
    Mgr --> Cfg
    Mgr --> CliMgr
    Mgr --> ApiMgr
    CliMgr --> CC & CX & AG
    ApiMgr --> AN & OP & OL & HF
    OP & OL & HF --> OAI
    CC & CX & AG --> RN
    AN & OP & OL & HF --> EG
    AN & OP & HF --> KC
```

---

## 2. Backend Atomic Package Contracts (`internal/agent/*`)

### 2.1 `internal/agent/contracts` (Pure Interfaces & Value Types)

Zero dependencies on concrete clients, HTTP transports, or HTTP handlers.

- **`Category`**: `CategoryClient = "client"` | `CategoryAPI = "api"`
- **`AuthKind`**: `AuthCLI = "cli_session"` | `AuthAPIKey = "api_key"` | `AuthHFToken = "hf_token"` | `AuthLoopback = "loopback_local"` | `AuthNone = "none"`
- **`Provider` (Base Contract)**:
  ```go
  type Provider interface {
      ID() string
      Category() Category
      Metadata() ProviderMetadata
      Capabilities() ProviderCapabilities
      ListModels(ctx context.Context, cfg ProviderSettings) ([]ModelOption, error)
      CheckAvailability(ctx context.Context, cfg ProviderSettings) AvailabilityStatus
      ProbeConnection(ctx context.Context, req ProbeRequest) (ConnectionTestResult, error)
      Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error)
  }
  ```
- **`AgentClient` (CLI Agent Contract extending `Provider`)**:
  ```go
  type AgentClient interface {
      Provider
      DefaultBinary() string
      DefaultClientConfigDir() string // "~/.claude", "~/.codex", "~/.gemini"
      InstructionFileNames() []string // e.g. ["CLAUDE.md"], ["AGENTS.md"], ["GEMINI.md", "AGENTS.md"]
      ResolveBinary(override string) (resolvedPath string, found bool)
      InspectClientHome(ctx context.Context, configDirOverride string) ClientHomeInspection
      Execute(ctx context.Context, req ExecuteRequest) (ExecuteResponse, error)
  }
  ```
- **`ModelAPIProvider` (LLM API Contract extending `Provider`)**:
  ```go
  type ModelAPIProvider interface {
      Provider
      DefaultBaseURL() string
      AuthKind() AuthKind
      SecretKeyName() string // "anthropic_api_key" | "openai_api_key" | "huggingface_token" | ""
      SupportsCustomEndpoint() bool
      IsLoopbackOnly(baseURLOverride string) bool
      HealthCheck(ctx context.Context, cfg ProviderSettings) (bool, string)
  }
  ```
- **Inspection & Verification DTOs (strict camelCase JSON)**:
  - `ClientHomeInspection`: `{ configuredPath, resolvedPath, exists, readable, instructionFiles: []string, skillsCount, pluginsCount, statusNote }` (NEVER reads secret values; inspects filenames/directories only!).
  - `WorkspaceCheckResult`: `{ configuredPath, resolvedPath, exists, writable, created, isDefault, statusNote }`.
  - `VerifiedConnectionRecord`: `{ providerId, category, verified, verifiedAt, model, answeredModel, version, latencyMs, replyPreview, configFingerprint, workspaceDir, clientConfigDir }`.
  - `ConnectionTestResult`: `{ ok, providerId, category, model, answeredModel, version, latencyMs, replyPreview, verified, verifiedAt, configFingerprint, clientHome?, workspace?, error?, remediation? }`.

### 2.2 `internal/agent/config` (`AgentConfigStore`)

- Persisted atomically with mode `0600` (`osx.WriteFileAtomic0600`) to `<DataDir>/agent_config.json` (in-memory fallback when `DataDir == ""` for tests).
- Automatic migration read from legacy `<DataDir>/runner_config.json` if `agent_config.json` does not exist yet (zero breakage for existing users!).
- **`AgentConfig` Schema**:
  ```go
  type AgentConfig struct {
      DefaultCategory     contracts.Category                          `json:"defaultCategory"` // "client" | "api"
      DefaultProviderID   string                                      `json:"defaultProviderId"`
      DefaultModel        string                                      `json:"defaultModel"`
      DefaultEffort       string                                      `json:"defaultEffort"`
      WorkspaceDir        string                                      `json:"workspaceDir"` // default "~/.zoorompt"
      Providers           map[string]contracts.ProviderSettings       `json:"providers"`    // per-provider binaryPath, clientConfigDir, baseUrl, defaultModel, endpointMode
      VerifiedConnections map[string]contracts.VerifiedConnectionRecord `json:"verifiedConnections"`
      UpdatedAt           string                                      `json:"updatedAt"`
  }
  ```
- **Config Fingerprint Auto-Invalidation (`ComputeConfigFingerprint`)**:
  - Computes deterministic SHA-256 hex over `(providerId, binaryPath, clientConfigDir, baseUrl, secretConfiguredBool, workspaceDir)`.
  - Whenever `GetProviderView` or `IsVerified(providerId)` evaluates a provider, `verified` is `true` **IFF** a `VerifiedConnectionRecord` exists with `Verified == true` AND `record.ConfigFingerprint == currentFingerprint`!
  - Changing a binary path, switching `clientConfigDir`, changing `baseUrl`, removing/replacing an API key, or changing `workspaceDir` immediately invalidates stale verification until the user runs `Test Connection` again.

### 2.3 `internal/agent/client` (`AgentClientManager`)

- Clean manager holding `map[string]contracts.AgentClient` in deterministic priority order:
  1. **`claudecode`** (`claudecode.go`): default binary `claude`, `clientConfigDir: "~/.claude"`, inspects `CLAUDE.md` / `settings.json` / `skills/` / `plugins/`, delegates isolated execution & direct completion to `runners.ClaudeCodeRunner`.
  2. **`antigravity`** (`antigravity.go`): default binary `agy`, `clientConfigDir: "~/.gemini"`, inspects `GEMINI.md` / `AGENTS.md` / `antigravity-cli/` / `config/plugins/` / `skills/`, delegates to `runners.AntigravityRunner`.
  3. **`codex`** (`codex.go`): default binary `codex`, `clientConfigDir: "~/.codex"`, inspects `AGENTS.md` / `config.toml` / `skills/`, delegates to `runners.CodexRunner`.
- Shared atomic `home_inspect.go` expands `~`, verifies directory existence & readability, lists ONLY allow-listed instruction filenames & counts immediate subdirectories under `skills/` and `plugins/` (strictly capped, zero secret/env/file-body reads).

### 2.4 `internal/agent/api` (`AgentAPIManager` + Shared `OpenAICompatClient`)

- **`openaicompat.go` (Shared Atomic OpenAI-Compatible HTTP Client)**:
  - Single reusable pure-Go HTTP client supporting `/v1/chat/completions` and `/v1/models` with:
    - Mandatory `egress.Gate` authorization (`DestLoopbackModel` when URL host is loopback `127.0.0.1`/`localhost`/`::1`; `DestModelProvider` for HTTPS remote hosts).
    - Strict `egress.NewLoopbackOnlyHTTPClient` when loopback-only (blocking DNS rebinding & 3xx redirects per `RT-10`).
    - Strict HTTPS-only enforcement for non-loopback endpoints (`http://` non-loopback refused fail-closed!).
    - Zero-leak Keychain `Bearer` token injection (token revealed strictly inside request header builder, never logged).
- **4 Atomic `ModelAPIProvider` Implementations** (deterministic order):
  1. **`claudeapi`** (`anthropic.go`): Anthropic Messages API, Keychain `anthropic_api_key`, delegates to `runners.ClaudeAPIRunner`.
  2. **`openai`** (`openai.go`): OpenAI API (`https://api.openai.com/v1`), Keychain `openai_api_key`, custom endpoint override supported.
  3. **`ollama`** (`ollama.go`): Local Ollama (`http://127.0.0.1:11434`), strict loopback-only, live `/api/tags` model discovery, supports both native Ollama & OpenAI-compatible `/v1` mode.
  4. **`huggingface`** (`huggingface.go`):
     - Default remote endpoint: **`https://router.huggingface.co/v1`** (HuggingFace Inference Router, OpenAI-compatible, Keychain **`huggingface_token`**).
     - Also supports custom **self-hosted TGI / vLLM** OpenAI-compatible endpoint URL (e.g., `http://127.0.0.1:8000/v1` — automatically detected as loopback-local with zero token required, OR remote HTTPS endpoint with optional `huggingface_token`)!
     - Recommended starter models: `Qwen/Qwen2.5-72B-Instruct`, `meta-llama/Llama-3.3-70B-Instruct`, `deepseek-ai/DeepSeek-R1`, `mistralai/Mistral-Small-24B-Instruct-2501`, plus live `/v1/models` discovery on custom endpoints!

### 2.5 `internal/agent/manager` (Unified `AgentManager` Facade)

Single orchestrator composing `config.Store` + `client.Manager` + `api.Manager`:
- `GetConfig(ctx) AgentConfig`
- `SaveConfig(ctx, AgentConfig) (AgentConfig, error)` (persists atomically, updates live binary/endpoint overrides on underlying runners/clients, auto-prunes stale fingerprints).
- `CheckWorkspace(ctx, path string, ensureExists bool) (WorkspaceCheckResult, error)` (expands `~` -> default `~/.zoorompt`, checks existence & writability; optional safe `0750` creation on explicit user request, refuses sensitive system paths like `/` or `/etc`).
- `ListProviders(ctx, filter Category /* optional */) ([]ProviderStatusView, error)` — returns unified, sorted status list with `category`, `available`, `authReady`, **`verified`**, `verifiedAt`, `verifiedModel`, `verifiedLatencyMs`, `clientHome` (for clients), `endpointUrl` & `secretKeyName` (for APIs), `models`, and `remediation`.
- `TestConnection(ctx, req TestConnectionRequest) (ConnectionTestResult, error)` — resolves provider via `ClientManager` or `APIManager`, executes live `ProbeConnection` + inspects `clientConfigDir` / `workspaceDir`, and on `ok == true` atomically records `VerifiedConnectionRecord` with current `configFingerprint` in `AgentConfigStore`!
- `Complete(ctx, req CompleteRequest) (CompleteResponse, error)` — **THE single entry point** for AI Prompt Optimize, Review, and direct completions (eliminating the scattered 3-stage fallback in `handlers_optimize.go`!).
- `ResolveDefaultTarget(ctx)` — resolves the active default provider/model (preferring configured default if verified, otherwise first verified provider, otherwise configured default with `verified: false` clearly signaled).

---

## 3. Unified REST Wire Contract & Backward Compatibility

New canonical routes registered in `internal/api/server.go` (implemented in `internal/api/handlers_agents.go`):
1. `GET /api/agents/providers` (optional `?category=client|api&verifiedOnly=true`) -> `AgentProviderListResponseDTO` (`{ items: AgentProviderDTO[], config: AgentConfigDTO, verifiedCount: int, clientCount: int, apiCount: int }`)
2. `GET /api/agents/config` -> `AgentConfigDTO`
3. `PUT /api/agents/config` -> `AgentConfigDTO` (strict unknown-field rejection)
4. `POST /api/agents/test` -> `AgentConnectionTestResultDTO` (accepts `{ providerId, model?, effort?, binaryPath?, clientConfigDir?, baseUrl?, workspaceDir? }`, runs real connection test, persists verified status on pass!)
5. `POST /api/agents/workspace/check` -> `WorkspaceCheckResultDTO` (accepts `{ path, createIfMissing? }`, validates `~/.zoorompt` or custom workspace path)

Backward-compatible routes preserved cleanly by delegating to `s.agentManager`:
- `GET /api/runners/details`, `GET /api/runners/config`, `PUT /api/runners/config`, `POST /api/runners/test` continue working 100% for existing tests/clients, backed directly by `s.agentManager`!
- `POST /api/projects/{projectId}/versions/{versionId}/optimize` routes through `s.agentManager.Complete(...)`!
- `PUT /api/secrets/{provider}` accepts `"huggingface_token"` (plus alias `"huggingface"` / `"hf_token"`), and saving/deleting any API key automatically recalculates provider `configFingerprint` (invalidating stale verification when a key is removed!).

---

## 4. Frontend Atomic Component Architecture (`web/src/components/agent/`)

Every component has ONE crisp responsibility and zero inline `style=` attributes (`N-10`):

1. **`WorkspaceConfigBar.tsx`**:
   - Displays & edits the user's prompt authoring **`workspaceDir`** (default **`~/.zoorompt`**) with `"경로 확인"` / `"폴더 생성 및 확인"` action calling `POST /api/agents/workspace/check`, plus a clear caption explaining the difference from each client's home (`~/.claude`, `~/.codex`, `~/.gemini`).
2. **`ProviderConnectionCard.tsx`**:
   - Reusable atomic card for ONE `AgentProviderDTO`:
     - Header: status dot (`verified` green / `available` amber / `unavailable` red), name, category badge, **`연결 검증됨 (Verified)`** badge with latency & model when verified, or **`미검증 · 테스트 필요`** badge.
     - For `category === "client"`: shows **CLI Binary Path** override input + **`에이전트 설정 홈 (Client Home)`** (`~/.claude` / `~/.codex` / `~/.gemini`) input & live read-only inspection chips (e.g., `CLAUDE.md 감지됨`, `Skills 4개`, `Plugins 2개`).
     - For `category === "api"`: shows **Endpoint URL** (for `openai`, `ollama`, `huggingface` — with quick preset chips for HuggingFace: `HF Router (원격)` vs `로컬 TGI/vLLM (127.0.0.1)`) + Keychain API key/token inline save (`anthropic_api_key`, `openai_api_key`, `huggingface_token`, masked `type="password"`, cleared on unmount per `N-08`).
     - Action footer: Model selector + **`연결 테스트 (Test Connection)`** button + **`기본 에이전트로 선택`** button (enabled immediately upon verification) + live reply preview & remediation banner!
3. **`AgentCenterModal.tsx`**:
   - Clean modal container composing `WorkspaceConfigBar` + 2 explicit category tabs:
     - Tab 1: **`AI Agent Clients (CLI)`** (`Claude Code`, `Antigravity`, `Codex`)
     - Tab 2: **`LLM API Providers`** (`Anthropic API`, `OpenAI API`, `Ollama (Local)`, `HuggingFace / TGI·vLLM`)
   - Summary counter pill: `"검증된 연결 N개 · Client X / API Y"`.
4. **`VerifiedAgentSelector.tsx`**:
   - Single atomic reusable selector rendered in **`TopBar.tsx`** (and summary chips in `EditorPlaygroundView.tsx`) enforcing **Author Decision A1**:
     - `<optgroup label="검증된 AI Agent Clients (Verified)">` — selectable ONLY when `verified === true`.
     - `<optgroup label="검증된 LLM APIs (Verified)">` — selectable ONLY when `verified === true`.
     - `<optgroup label="미검증 · 연결 테스트 필요 (선택 불가)">` — unverified providers rendered with `disabled` attribute so they are visible for discoverability yet impossible to accidentally run!
     - Bottom actionable option `"＋ 에이전트 연결 / 테스트 설정 열기..."` (value `"__open_agent_center__"`) that immediately opens `AgentCenterModal`!
     - When `verifiedCount === 0`: displays a clear amber prompt pill `"미연결 · 연결 테스트 필요"` opening `AgentCenterModal`.

---

## 5. Verification Matrix

### 5.1 Backend Unit & Security Tests
- **`AM-UNIT-01` (`internal/agent/config`)**: Default `workspaceDir` resolves to `~/.zoorompt`; atomic `0600` persistence; legacy `runner_config.json` migration; `configFingerprint` invalidates `verified` immediately when binaryPath, clientConfigDir, baseUrl, workspaceDir, or key status changes.
- **`AM-UNIT-02` (`internal/agent/client`)**: `claudecode`, `codex`, `antigravity` all satisfy `contracts.AgentClient` at compile time; `InspectClientHome` detects `CLAUDE.md`/`AGENTS.md`/`GEMINI.md` and skill counts inside temp mock home dirs without reading secret files.
- **`AM-UNIT-03` (`internal/agent/api`)**: `anthropic`, `openai`, `ollama`, `huggingface` all satisfy `contracts.ModelAPIProvider`; shared `OpenAICompatClient` routes HF Router (`https://router.huggingface.co/v1` with `Bearer hf_...`), custom local TGI/vLLM (`http://127.0.0.1:...` via `DestLoopbackModel` blocking 3xx redirects), refuses non-loopback plain `http://` fail-closed, and parses `/v1/models` + `/v1/chat/completions`.
- **`AM-UNIT-04` (`internal/egress` & `internal/secrets`)**: `secrets.HuggingFaceToken` stored/retrieved cleanly without JSON/fmt leakage; `egress.ScanSecrets` detects `hf_...` live tokens (`INF-15`).
- **`AM-UNIT-05` (`internal/agent/manager`)**: Unified `AgentManager` dispatches `TestConnection` (persists `VerifiedConnectionRecord`), `Complete`, `ListProviders` (Client vs API grouping + fingerprint check), and `CheckWorkspace` under `-race`.
- **`AM-API-01..06` (`internal/api/handlers_agents_test.go`)**: Strict HTTP tests for all 5 `/api/agents/*` endpoints, `contract.json` validation, Keychain `huggingface_token` save/status, and `handlers_optimize.go` routing through `AgentManager`.

### 5.2 Frontend Unit & Live Headless Chrome E2E (`1440×900`)
- **`AM-UI-01..05`**: Zod `.strict()` schema tests for all Phase 4 Agent DTOs (`schemas.test.ts`); `VerifiedAgentSelector.test.tsx` verifying verified-only selectable `<option>`s, disabled unverified `<optgroup>`, `"__open_agent_center__"` CTA, and zero inline `style=`.
- **`E2E-AM-01..06`** (compiled `./zoorompt serve`, real Headless Chrome `1440×900` in Light Mode):
  1. Initial state (`0` verified): TopBar `VerifiedAgentSelector` shows unverified providers disabled + `"미연결"` indicator.
  2. Open `AgentCenterModal`: verify `WorkspaceConfigBar` (`~/.zoorompt` default + live check) and 2 crisp tabs (**`AI Agent Clients`** showing `~/.claude`, `~/.gemini`, `~/.codex` inspection vs **`LLM API Providers`** showing Anthropic, OpenAI, Ollama, **HuggingFace / TGI·vLLM**).
  3. Configure HuggingFace local TGI/vLLM mock loopback server (or Ollama mock) inside the isolated E2E harness -> click **`연결 테스트`** -> live round-trip passes (`ok: true`, latency, reply preview) -> **`연결 검증됨 (Verified)`** badge appears!
  4. Close modal -> TopBar `VerifiedAgentSelector` now lists the verified provider as **selectable** while unverified providers remain cleanly **disabled** at the bottom!
  5. Reload page -> verified state persists from `agent_config.json`; modify endpoint URL -> verification automatically invalidates!
  6. Zero console/page/CSP/5xx errors, zero inline `style=`, zero horizontal overflow (`1440/1440`), and visual inspection of every live screenshot.

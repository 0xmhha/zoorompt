# 201 — W1-A: Live Claude Code 2.1.357 & Antigravity 1.6.3 Runners, Trace Normalizers, DirectModelClient & Model Discovery

- **Date:** 2026-12-24
- **Branch:** `feat/usable-workbench-v1`
- **Role:** W1-A (AI Runners & Trace Live-Wiring Engineer)

## 1. Received Scope & Live Empirical Findings

Wired `internal/runners` and `internal/trace` for live local execution with `claude` (v2.1.357) and `agy` (v1.6.3) installed under `~/.local/bin`, without API keys when using OAuth and while preserving 100% of existing security, isolation, egress, and pure-Go invariants (N-06, N-07, N-08, D-09, D-10a, D-18, RT-04, F-05, F-07).

## 2. Changes Implemented

### 2.1 Binary Auto-Discovery & Runtime Override (`internal/runners/runner.go`, `claudecode.go`, `antigravity.go`, `registry.go`)
- Exported `ResolveBinaryPath(tool, override string) string`:
  - Honors explicit path overrides (containing a path separator) verbatim.
  - Searches `PATH`, `$HOME/.local/bin`, `$HOME/.claude/local`, `/opt/homebrew/bin`, and `/usr/local/bin`.
  - Prefers real executable binaries over `cmux-cli-shims` / `cmux.app/Contents/Resources/bin` wrapper shims (falling back to a shim only if no real binary exists).
- Updated `safeDefaultPATH()` to append `$HOME/.local/bin`, `$HOME/.claude/local`, `/opt/homebrew/bin`, `/usr/local/bin`, `/usr/bin`, `/bin` when absent.
- Added thread-safe `SetBinaryPath(path string)` and `ResolvedPath() string` on `*ClaudeCodeRunner`, `*AntigravityRunner`, and `*CodexRunner` (for `CodexRunner`, implemented in `runner.go` without touching `codex.go`).
- Exposed `ResolvedPath string` (`json:"resolvedPath,omitempty"`) on `RunnerInfo` populated by `Registry.ListInfo`.
- Added `(*Registry).SetBinaryOverride(runnerName, binaryPath string) error` to hot-swap CLI binary overrides live without restarting `zoorompt serve` (also invalidating the Antigravity model cache).

### 2.2 Alias-Aware Answering Model Verification (`internal/runners/runner.go`)
- Updated `verifyAnsweredModels(requestedModel string, answered []string) bool` to recognize canonical alias families:
  - `opus` ↔ `claude-opus-*` (and `claude-3-opus-*`)
  - `sonnet` ↔ `claude-sonnet-*` (e.g. `claude-sonnet-5-6`, `claude-3-7-sonnet-*`)
  - `haiku` ↔ `claude-haiku-*`
  - `neon` ↔ `gemini-4-neon-*` / `gemini-pro-orchestrator-neon`
  - `hydrogen` ↔ `gemini-4-hydrogen-*`
  - `carbon` ↔ `gemini-4-carbon-*`
  - Family prefixes (`gemini-4-neon`, `gemini-4-hydrogen`, `gemini-4-carbon`, `claude-opus`, `claude-sonnet`, `claude-haiku`) and exact 8-digit date-pinned snapshots (`YYYYMMDD`).
- Still flags cross-family mismatches (`opus` vs `claude-sonnet-5-6`, `neon` vs `gemini-4-hydrogen-low`, `gpt-4o` vs `gpt-4o-mini`, `claude-sonnet-4-6` vs `claude-haiku-4-5`).
- Added Claude 5, short aliases, and Gemini 4 Neon/Hydrogen/Carbon entries to `defaultPriceTable`.

### 2.3 Trace Normalization & Built-in Baseline (`internal/trace/*.go`, `internal/runners/claudecode.go`)
- `internal/trace/types.go`, `normalize.go`, `classify.go`:
  - Added `BuiltinPlugins []string` on `LoadedMetadata`.
  - Updated `parseSystemInit` (`parsePluginsSlice`) to detect object-shaped plugins with `path == "builtin"` or `source` ending in `"@builtin"`.
  - Updated `EvaluateIsolation` so CLI-reported built-in plugins never false-positive `isolation_unexpected_plugin` while rogue non-builtin user plugins still fail as `env_failed`.
- Updated `DefaultClaudeBuiltinBaseline()` in `internal/runners/claudecode.go` to `2.1.357` with all 28 bundled skills and 14 `cc-plugin-*` built-in plugins.
- `internal/trace/normalize.go` & `scrub.go`:
  - Updated `NormalizeAntigravityStream` to fully parse live `agy 1.6.3` NDJSON `event: "init" | "step_update" | "result" | "error"` frames (accumulating multi-chunk `text_delta` per `step_index`, parsing tool steps, extracting `AnsweredModels`, `FinalReply`, `Steps`, `Usage` tokens including `cache_read_tokens`, `DurationMS` from `duration_seconds`, `NumTurns`, and `ERROR`/`FAILED` status) while retaining 100% compatibility with legacy `type: "init"|"message"|"tool_use"|"tool_result"|"result"` frames.
  - Updated `shouldDropFrameFromCleanedTrace` in `internal/trace/scrub.go` to drop `event: "init"` frames from `cleaned_trace` (D-10a, RT-09).

### 2.4 Live OAuth Wiring & Skill/Prompt Auto-Wrapping (`internal/runners/claudecode.go`, `antigravity.go`)
- **Claude Code OAuth HOME:** When `auth_mode == oauth` (and `ClaudeCodeConfig.IsolateOAuthHome == false`) and `$REAL_HOME/.claude.json` or `$REAL_HOME/.claude` exists, `BuildEnv` passes real `HOME` + `USER` without `CLAUDE_CONFIG_DIR` (and zero parent secrets) so macOS Keychain OAuth lookup works while `--setting-sources ""`, `--strict-mcp-config`, `--no-session-persistence`, `--no-chrome`, and `cwd=<slot>/work` enforce isolation. Preserves `HOME=<slot>/home` + `CLAUDE_CONFIG_DIR=<slot>/home/.claude` for `api_key`, `api_key_helper`, `IsolateOAuthHome: true`, and CI/test environments lacking `~/.claude.json`.
- **Claude Code Skill & Plain-Prompt Wrapping:**
  - Bare `SKILL.md` (with or without YAML frontmatter) without `.claude-plugin/plugin.json` is auto-wrapped into `<slot>/plugin/.claude-plugin/plugin.json` + `<slot>/plugin/skills/<skillName>/SKILL.md` (prepending minimal frontmatter if absent) and registered in `AllowedSkills`/`AllowedPlugins`.
  - Plain prompts (no manifest, no `SKILL.md`) or harness `SystemPrompt` write `<slot>/append-system-prompt.txt` (`Prepared.AppendSystemPromptFile`) and pass `--append-system-prompt-file <file>` in `harness` mode without an invalid `--plugin-dir`.
- **Antigravity OAuth Symlink & Skill Wrapping:**
  - When `auth_mode == oauth`, symlinks ONLY `$REAL_HOME/.gemini/antigravity-cli/antigravity-oauth-token` (metadata `os.Stat` only; file bytes are NEVER read or logged per N-08) into `<slot>/home/.gemini/antigravity-cli/antigravity-oauth-token`, keeping `HOME=<slot>/home` and `.gemini/config/plugins/` completely isolated.
  - Bare `SKILL.md` without `.antigravity-plugin/plugin.json` or `plugin.json` is auto-wrapped into `.gemini/config/plugins/<name>/.antigravity-plugin/plugin.json` + `skills/<name>/SKILL.md`.

### 2.5 Zero-Tool `DirectModelClient.Complete` on CLI Runners (`internal/runners/claudecode.go`, `antigravity.go`)
- Implemented `DirectModelClient` (`Complete(ctx context.Context, req DirectRequest) (DirectResponse, error)`) on both `*ClaudeCodeRunner` and `*AntigravityRunner` (compile-time verified via `var _ DirectModelClient = ...`).
- Enforces `egress.Gate.Prepare` (or INF-15 secret scan when `PreAuthorized == true`) strictly before process spawn and respects redacted payloads.
- `ClaudeCodeRunner.Complete`: runs `claude -p <user> --tools "" --output-format stream-json --verbose --setting-sources "" --strict-mcp-config --mcp-config <empty> --no-session-persistence --no-chrome --permission-mode dontAsk --permission-prompts none` (plus `--append-system-prompt-file`, `--model`, `--effort`, `--max-budget-usd` when set) via OAuth with zero API keys.
- `AntigravityRunner.Complete`: runs `agy --no-server --output-format stream-json -p <combined>` (plus `--model`, `--effort`) inside an ephemeral temp slot with symlinked OAuth token and zero API keys.

### 2.6 Model Listing & Cached Live Discovery (`internal/runners/runner.go`, `antigravity.go`)
- Exported `type ModelOption struct { ID string; Label string; Tier string; Recommended bool }`.
- Added `(*Registry).ListModels(ctx context.Context, runnerName string) []ModelOption`:
  - `claudecode`: priority presets `opus`, `sonnet`, `claude-opus-4-6`, `claude-sonnet-4-6`, `haiku`.
  - `antigravity`: live `agy --no-server models` / `agy models` probe cached 60s (`(*AntigravityRunner).ListModels`) with fallback presets `gemini-4-neon-high`, `gemini-4-neon-xhigh`, `gemini-4-neon-medium`, `gemini-4-hydrogen-high`, `gemini-4-hydrogen-medium`, `gemini-4-hydrogen-low`.
  - `ollama`: live `(*OllamaRunner).ListLocalModels(ctx)` discovery.
  - `claudeapi`, `openai`, `codex`: curated presets.

## 3. Verification

- `go test -race -count=1 ./internal/runners ./internal/trace` — **PASS** (100% existing + new tests green, zero data races).
- `CGO_ENABLED=0 go build ./...` — **PASS** (pure Go verified, N-06).
- `TestPackageImportBoundary` in both `internal/runners` and `internal/trace` — **PASS**.

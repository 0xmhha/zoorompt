# 022. Wave 2.1 Track 2C — Plugin Host, 3-Layer Security Guard & Sample Python Plugins (`internal/plugins`, `examples/plugins/`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 2.1 / Track 2C
- **Owned Paths**: `internal/plugins/`, `examples/plugins/`, `docs/history/022-wave2c-plugins.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/plugins` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement the external stdio JSON-RPC 2.0 plugin host (`internal/plugins`) enforcing:
- Layer 1 Install Guard static security scanner (`F-49`, `RT-08`, `B-08`, `D-10e`, `F-32`)
- Layer 2 Trust tiers (`core`, `verified`, `reviewed-local`, `unverified`), upgrade permission escalation re-approval, and lifecycle (`InstallPlugin`, `DisablePlugin`, `ReenablePlugin`, `RevokePlugin`, `ListCatalog`)
- Layer 3 Stdio JSON-RPC 2.0 runtime host with LSP `Content-Length` framing (16 MiB cap, fail-fast termination), pre-spawn `tree_sha256` verification & quarantine (`-32008`), data-class process isolation & clean restart (`D-10e`, `RT-09`), reverse-RPC ACL & rate limiter (`host/readBlob` `-32003`, `host/requestLlmCall` `-32006`/`-32002`/`-32009`, `host/log`), `$/progress` & `$/cancelRequest` timeouts (`-32004`), and 3-crash-in-60s auto-quarantine
- Fail-closed `HostRedactorAdapter` implementing `egress.Redactor` (`D-12`, `-32007`)
- All 7 lifecycle events via `BroadcastEvent` (`F-31`, `F-32`, `D-10a`, `D-12`)
- Candidate fix static security scanner (`ScanCandidateFixes`, `N-11`, `RT-07`) and declarative `uiCards[]` sanitizer (`SanitizeUICards`, `F-41`, `RT-03`)
- Zero-dependency pure Python 3 reference plugins under `examples/plugins/` plus full conformance coverage across all 9 external extension points (`F-30`).
- Hard import invariant (`F-32`): ZERO imports of `internal/runners` (uses narrow `LLMCompleter` interface).

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/plugins/types.go` | JSON-RPC error codes (`-32001`..`-32009`, `-32800`), sentinel errors & `*RPCError`, contract-aligned DTOs (`Manifest`, `Permissions`, `ScanReport`, `Diagnostic`, `CandidateFix`, `FixSecurityFinding`, `UICard`, `CatalogEntry`), narrow `LLMCompleter`, all 9 extension point RPC params/results, all 7 event payloads, and `PluginInvoker` interface. |
| `internal/plugins/guard.go` | `ValidateGitSourcePinned`, `ComputeTreeSHA256` (rejects all symlinks/special files), `ScanPluginSource` (all §4.1 hard invariants, `F-32` no-`runner`, `D-10e` no-`network.hosts`, `B-08` `entrypoint` + `runtimeCheck` shell-wrapper/inline-eval/path-escape validation, static source indicator scanner), and `CheckUpgradePermissionEscalation`. |
| `internal/plugins/fixscan.go` | `ScanCandidateFixes` (`N-11`, `RT-07`: `remote_shell_pipe`, `sensitive_credential_path`, `keychain_secret_extraction`, `destructive_shell_command`, `encoded_command_execution`, `prompt_exfiltration_url`) and `sanitizeDiagnostics` (scans candidate fixes & caps plugin `evidence.level` at `"guide-only"` per `F-34`). |
| `internal/plugins/uicards.go` | `SanitizeUICards` (`F-41`, `RT-03`: allow-lists `callout`, `metric-table`, `key-value`, `markdown-sanitized`; fixed-point strips `<script>`, `<iframe>`, `<img>`, raw HTML tags, `javascript:`/`vbscript:`/`data:` URIs, markdown images, and remote `http(s)://` URLs). |
| `internal/plugins/rpc.go` | Strict LSP `Content-Length` `FrameReader`/`FrameWriter` (16 MiB cap, fail-fast on stray stdout or malformed headers), per-method timeout lookup (`04-plugin-api.md` §2.3), and sliding-window `RateLimitConfig` / limiter (`-32009`). |
| `internal/plugins/host.go` | `Host`, `HostConfig`, lifecycle (`ScanInstall`, `InstallPlugin`, `DisablePlugin`, `ReenablePlugin`, `RevokePlugin`, `ListCatalog`, `ProcessInfo`, `Close`), pre-spawn `tree_sha256` & quarantine (`-32008`), data-class process restart (`D-10e`), clean `cmd.Env` + `PYTHONDONTWRITEBYTECODE=1` + `osx.ConfigureProcessGroup` + `osx.BuildPluginSandboxCommand`, reverse-RPC handler (`host/readBlob`, `host/requestLlmCall` routing strictly via host-derived `DestModelProvider|DestLoopbackModel` + `PurposeJudge|Review|Analyse`, `host/log`), 3-crash-in-60s quarantine, all extension-point `Invoke*` methods, and `HostRedactorAdapter` (`egress.Redactor`). |
| `internal/plugins/events.go` | `BroadcastEvent` for all 7 events (`F-31`), strict raw-artifact scrubbing on `event/run.completed` (`replyBlob`, `cleanedTraceBlob`, `writtenFiles` only), and `egress.Gate.Prepare` (Rows 21–22) with fail-closed `D-12` redaction for networked/synced-write plugins. |
| `internal/plugins/guard_test.go` | `TestRT08_InstallGuardAndTOCTOUTampering` (all 6 `malicious_plugin_manifests.json` cases + `B-08`/`F-32`/`D-10e`/`D-12` extras + symlink rejection + source indicators + 1-byte TOCTOU tamper -> `-32008` quarantine + audit), `TestValidateGitSourcePinnedAndUpgradeEscalationAndLifecycle`, `TestImportInvariantZeroRunnersImport` (Go AST check), `TestBuildPluginSandboxCommandProfile`. |
| `internal/plugins/fixscan_test.go` | `TestRT07_CandidateFixSecurityScanner` against `testdata/fixtures/security/malicious_candidate_fix.json` + all additional `N-11` rules. |
| `internal/plugins/uicards_test.go` | `TestRT03_UICardsSanitizer` verifying HTML/script/iframe/img/JS-URI/remote-URL stripping and kind filtering. |
| `internal/plugins/events_test.go` | `TestBroadcastAllEventsAndRunCompletedScrubbingAndD12Redaction` across all 7 events, `run.completed` scrubbing, and `D-12` fail-closed redaction (blocked without redactor, redacted with `redactor-python`). |
| `internal/plugins/conformance_test.go` | `TestRT09_PluginRawTraceOutsideLLMAndClassRestart` (`-32003`, `-32006` + Row 23 audit, `local-only` -> `shareable` restart with distinct PID & `ZOOROMPT_DATA_DIR`, clean env, `-32001`, `-32002`, `-32009`) and `TestPythonPluginsConformanceAllExtensionPoints` (real Python 3 subprocesses across all 9 extension points + stray stdout fail-fast + 16 MiB cap + `-32004` timeout + 3-crash auto-quarantine). |
| `examples/plugins/linter-python/{zoorompt-plugin.json,main.py}` | Reference Python 3 linter (`F-29`, `F-37`: Korean hedging + `candidateFixes[]`, token budget, cross-harness check, `uiCards[]`, `$/progress`, `host/log`). |
| `examples/plugins/redactor-python/{zoorompt-plugin.json,main.py}` | Reference Python 3 fail-closed redactor (`D-12`: masks emails/phones/IDs, rejects `application/octet-stream` with `-32007`). |
| `examples/plugins/formatter-python/{zoorompt-plugin.json,main.py}` | Reference Python 3 candidate-only frontmatter/whitespace formatter (`F-33`). |
| `examples/plugins/grader-python/{zoorompt-plugin.json,main.py}` | Reference Python 3 post-run grader reading `cleanedTraceBlob` via `host/readBlob` (`F-30`, `D-10a`). |
| `examples/plugins/storage-python/{zoorompt-plugin.json,main.py}` | Reference Python 3 `age`-ciphertext-only storage plugin (`storage/push`, `storage/pull`, `storage/list`, forbids `local-only`). |

---

## 3. Key Types & Interfaces Implemented

- **Narrow LLM Boundary (`F-32`)**: `LLMCompleter { Complete(ctx context.Context, req LLMRequest) (LLMResponse, error) }` — zero dependency on `internal/runners`.
- **Cross-Module Plugin Invoker**: `PluginInvoker` satisfied by `*plugins.Host`, exposing `InvokeLinter`, `InvokeFormatter`, `InvokeReviewer`, `InvokeSnippetList`, `InvokeSnippetExpand`, `InvokeGuidePack`, `InvokeGrader`, `InvokeLens`, `InvokeStoragePush`, `InvokeStoragePull`, `InvokeStorageList`, `InvokeRedactor`, and `BroadcastEvent`.
- **Fail-Closed Redactor Adapter (`D-12`)**: `*HostRedactorAdapter` implements `egress.Redactor` (`Redact(ctx, contentType, payload) ([]byte, error)`).
- **Static Security & Sanitization Helpers**: `ValidateGitSourcePinned`, `ComputeTreeSHA256`, `ScanPluginSource`, `CheckUpgradePermissionEscalation`, `ScanCandidateFixes`, `SanitizeUICards`.

---

## 4. Tests Run & Results

- `go vet ./internal/plugins` — **PASS**
- `go test -race -count=1 -v ./internal/plugins` — **PASS (100% of all suites and subtests)**
  - `TestRT09_PluginRawTraceOutsideLLMAndClassRestart` — PASS
  - `TestPythonPluginsConformanceAllExtensionPoints` (all 7 subtests covering all 9 extension points + framing/timeout/3-crash quarantine) — PASS
  - `TestBroadcastAllEventsAndRunCompletedScrubbingAndD12Redaction` — PASS
  - `TestRT07_CandidateFixSecurityScanner` — PASS
  - `TestRT08_InstallGuardAndTOCTOUTampering` (18 subtests including all 6 fixture manifests & 1-byte TOCTOU tamper) — PASS
  - `TestValidateGitSourcePinnedAndUpgradeEscalationAndLifecycle` — PASS
  - `TestImportInvariantZeroRunnersImport` — PASS
  - `TestBuildPluginSandboxCommandProfile` — PASS
  - `TestRT03_UICardsSanitizer` — PASS
- `CGO_ENABLED=0 go test -count=1 ./internal/plugins` — **PASS**
- Static verification: 0 imports of `internal/runners`, 0 SQL `UPDATE` statements, all 5 `examples/plugins/*/zoorompt-plugin.json` valid JSON, 0 `__pycache__`/DB artifacts in repo.

---

## 5. Handoff Notes for Downstream Waves (2.2 – 4)

1. **Wave 2.2 (`internal/grade`, `internal/review`, `internal/backup`)**:
   - `internal/grade` can depend on `plugins.PluginInvoker` (`InvokeGrader`) and pass `plugins.LLMCallContext{RunProvider, RunAuthMode, AuthorConfirmedConsent}` so `D-10a` same-provider/same-auth judge rules apply automatically on plugin `host/requestLlmCall`.
   - `internal/review` can call `plugins.ScanCandidateFixes(edits)` directly for `N-11` scanning of proposed edits and invoke optional reviewer plugins via `InvokeReviewer` (which already enforces `F-17` verbatim citation verification & `uncited` downgrade).
   - `internal/backup` can invoke custom storage backends via `InvokeStoragePush(ctx, installID, maxProjectClass, StoragePushParams{..., IsEncryptedArchive: true}, consentConfirmed)`, which enforces `egress` Row 16 (`D-10b` consent + ciphertext-only) before invoking the plugin.
2. **Wave 2.3 (`internal/analyse`, `internal/engine`)**:
   - `internal/analyse` can invoke `InvokeLens` and reuse `plugins.ScanCandidateFixes` + `plugins.SanitizeUICards`.
   - `internal/engine` should wire `plugins.PluginInvoker.BroadcastEvent` using strongly typed `RunCompletedEventPayload` (strictly post-run after process exit & `private/` deletion) and the other 6 canonical event payload structs.
3. **Wave 3.2 & Wave 4 (`internal/api`, `cmd/zoorompt`)**:
   - Wire `gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}` so every `redacted` egress path (`sync`, cross-provider `judge`, external `analyse`, networked plugin events, shared exports) automatically enforces fail-closed `D-12` redaction.
   - Adapt `ClaudeAPIRunner`/`OllamaRunner`/`OpenAIRunner` to `plugins.LLMCompleter` in `cmd/zoorompt` or `internal/api` without importing `internal/runners` inside `internal/plugins`.
   - Note on macOS nested sandboxes: `HostConfig.DisableOSSandbox` defaults to `false` (enabling `osx.BuildPluginSandboxCommand` Seatbelt wrapper in production), and tests running inside already-sandboxed environments should set `DisableOSSandbox: true`.

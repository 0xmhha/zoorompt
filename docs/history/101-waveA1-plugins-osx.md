# 101. Wave A1 — Plugin Host Hardening, Child `rlimit`, Commit-Pinned Git Cloner, Security Alerts & Full 9-Plugin Reference Suite (`internal/osx`, `internal/plugins`, `examples/plugins/`)

- **Date**: 2026-12-23
- **Branch / Track**: `feat/e2e-wiring-and-hardening` / Track A1
- **Owned Paths**: `internal/osx/`, `internal/plugins/`, `examples/plugins/`, `docs/history/101-waveA1-plugins-osx.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1` + `CGO_ENABLED=0` darwin/linux/windows builds 100% PASS)

---

## 1. Task Received

Implement the Track A1 P0 & P1 security hardening, real Git cloning, resource caps, security alert hooks, and missing reference plugins strictly inside `internal/osx/`, `internal/plugins/`, and `examples/plugins/`:
1. **Fix `TrustVerified` security loophole (`P1`, `F-49`, `D-06`)**: Prevent spoofing `TrustVerified` with bogus `publisher`+`signature` fields while Ed25519 registry verification is deferred; emit non-blocking `signature_unverified_registry_deferred` warning in Install Guard and cap trust tier at `TrustReviewedLocal` (author-reviewed) or `TrustUnverified` (otherwise).
2. **Real child-process `rlimit` enforcement (`P1`, `F-49`, `D-17`, `N-12`, `04-plugin-api.md §1`)**: Add additive `PluginRlimitConfig` (`RLIMIT_NOFILE`, `RLIMIT_FSIZE`, `RLIMIT_CPU`; omitting aggressive `RLIMIT_AS` for macOS arm64 dyld/Python compatibility) to `internal/osx/` and apply it cleanly to plugin subprocesses while preserving 100% backward compatibility with existing `osx.*` signatures and `sandbox-exec`.
3. **Real commit-pinned Git cloning (`P0`, `F-28`, `D-06`)**: Add `GitCloner` interface + production `ExecGitCloner` (hook-free, shallow single-commit fetch, clean env, `GIT_TERMINAL_PROMPT=0`, 30s timeout, strict 40-hex commit verification, `.git` stripping for deterministic `tree_sha256`), wired into `Host.ScanSource` / `Host.ScanInstall` and `Host.InstallPlugin`.
4. **Security Alert Sink hook on `plugins.Host` (`P0`, `05-api-contract.md §5`)**: Add optional `SecurityAlertSink func(code, pluginID, message string, auditSeq int64)` to `HostConfig` (plus thread-safe runtime setters) invoked on pre-spawn `tree_sha256` failure (`PLUGIN_INTEGRITY_FAILED`), crash-loop quarantine (`PLUGIN_CRASH_QUARANTINED`), and suspicious candidate fixes (`SUSPICIOUS_CANDIDATE_FIX`, `N-11`).
5. **Complete 9 reference Python 3 plugins (`P1`, `F-30`) + default commit-pinned catalog (`P0`, `F-41`)**: Add pure-stdlib Python 3 `reviewer-python`, `snippet-python`, `guidepack-python`, and `lens-python` plugins plus `examples/plugins/catalog.json` listing all 9 reference plugins, and add full E2E conformance tests.

---

## 2. Files Created / Modified

| File | Action | Summary |
|---|---|---|
| `internal/osx/osx.go` | Modified | Added `DefaultPluginMaxOpenFiles` (256), `DefaultPluginMaxFileSizeBytes` (64 MiB), `DefaultPluginMaxCPUTimeSec` (300 s), `PluginRlimitConfig` (`DefaultPluginRlimitConfig`, `WithDefaults`), and unified `PluginSandboxConfig` with additive optional `Rlimits *PluginRlimitConfig`. |
| `internal/osx/process_unix.go` | Modified | Added `BuildPluginRlimitCommand` (clamps against current hard rlimits via `syscall.Getrlimit`, handles macOS bash 3.2 1024-byte vs POSIX 512-byte `ulimit -f` blocks, runs `/bin/sh -c 'ulimit ...; exec "$@"' zoorompt-rlimit <cmd> <args...>` preserving PID and verbatim argv), `BuildPluginExecCommand`, and integrated optional `cfg.Rlimits` into `BuildPluginSandboxCommand`. |
| `internal/osx/process_other.go` | Modified | Added non-Unix no-op stubs for `BuildPluginRlimitCommand` and `BuildPluginExecCommand` matching Unix signatures (`CGO_ENABLED=0` Windows compatible). |
| `internal/osx/osx_test.go` | Modified | Added `TestPluginRlimitCommandEnforcedInChildPython` verifying exact `RLIMIT_NOFILE`, `RLIMIT_FSIZE`, `RLIMIT_CPU` inside live Python 3, shell-metacharacter argv preservation, and Seatbelt+rlimit wrapping. |
| `internal/plugins/types.go` | Modified | Added `ErrGitCloneFailed`, `GitCloner` interface (`CloneAtCommit(ctx, repoURL, commitSHA, destDir) error`), additive `Version`/`LocalPath` on `CatalogEntry`, and additive `Hash` on `GuidePackEntry`. |
| `internal/plugins/git_clone.go` | Created | Implemented `ValidateGitSourcePinnedWithOptions` (rejects unpinned refs, non-https/ssh schemes, embedded credentials, leading `-`, `..` traversal; opt-in local `file://` for isolated tests) and `ExecGitCloner` / `NewExecGitCloner()` (`git init` + `remote add origin --` + `fetch --depth=1` with `core.hooksPath=/dev/null`, `protocol.file.allow=never|user`, `submodule.recurse=false`, `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_CONFIG_GLOBAL=/dev/null`, `checkout --detach`, `rev-parse HEAD` verification, and `.git` cleanup). |
| `internal/plugins/guard.go` | Modified | Delegated `ValidateGitSourcePinned` to `ValidateGitSourcePinnedWithOptions(..., false)` and added `signature_unverified_registry_deferred` (`warn`) finding whenever `manifest.Signature != nil` (`F-49`, `D-06`). |
| `internal/plugins/host.go` | Modified | Added `GitCloner`, `Rlimits`, and `SecurityAlertSink` to `HostConfig`; added thread-safe `SetProgressSink` / `SetSecurityAlertSink`; added `Host.ScanSource(ctx, sourceDir, gitURL)` (and delegated `ScanInstall` to it) + Git-only cloning in `InstallPlugin`; eliminated `TrustVerified` spoofing loophole (capping at `TrustReviewedLocal` when author-reviewed or `TrustUnverified` otherwise, with defense-in-depth persistence guard); switched `spawnProcess` to `osx.BuildPluginExecCommand`; wired `SecurityAlertSink` for `PLUGIN_INTEGRITY_FAILED`, `PLUGIN_CRASH_QUARANTINED`, and `SUSPICIOUS_CANDIDATE_FIX` with exact `auditSeq`. |
| `internal/plugins/guard_test.go` | Modified | Added `TestTrustVerifiedSpoofingPrevented`, `TestGitClonerScanAndInstallAndRefusal` (real `git init --object-format=sha1` repo, hook-execution sentinel check, exact commit checkout vs HEAD, unpinned/credential/file:// refusals), `TestSecurityAlertSinkHooks` (all 3 alert triggers + `auditSeq > 0`), and `TestDefaultBundledCatalogAndAll9ReferencePlugins`. |
| `internal/plugins/conformance_test.go` | Modified | Added `TestReferencePythonPluginsReviewerSnippetGuidePackLens` (live E2E for all 4 new reference plugins) and `TestPluginChildRlimitsEnforcedLive` (verifies `resource.getrlimit` for `NOFILE`/`FSIZE`/`CPU` + PID preservation inside a `Host`-spawned Python 3 plugin). |
| `examples/plugins/reviewer-python/{zoorompt-plugin.json,main.py}` | Created | Pure-stdlib Python 3 `reviewer/review` reference plugin reading blobs via `host/readBlob`, citing verbatim guide spans, proposing safe `candidateFixes[]`, and emitting `uiCards[]`. |
| `examples/plugins/snippet-python/{zoorompt-plugin.json,main.py}` | Created | Pure-stdlib Python 3 `snippet/list` and `snippet/expand` reference plugin with 4 bilingual prompt-engineering templates and safe `{{var}}` substitution. |
| `examples/plugins/guidepack-python/{zoorompt-plugin.json,main.py}` | Created | Pure-stdlib Python 3 `guidePack/export` reference plugin exporting layered (`common`, `vendor/anthropic`, `vendor/openai`, `model/claude-sonnet-4-6`) entries with URL, `fetchedAt`, verbatim `quote`, `text`, `sha256:` `hash`, and `since` filtering. |
| `examples/plugins/lens-python/{zoorompt-plugin.json,main.py}` | Created | Pure-stdlib Python 3 `lens/analyse` reference plugin comparing Arm A/B outcomes and `cleanedTraceBlob`s via `host/readBlob` to emit cited `claims[]`, safe `suggestedEdits[]`, structured `output`, and `uiCards[]`. |
| `examples/plugins/catalog.json` | Created | Commit-pinned default catalog listing all 9 reference Python 3 plugins with valid `apiVersion`, 40-hex `commitSha`, `repoUrl`, `localPath`, `extensionPoints`, and `requestedPermissions`. |

---

## 3. Key Exported Types & APIs for Downstream Waves (Wave B)

- **`internal/osx`**:
  - `PluginRlimitConfig`, `DefaultPluginRlimitConfig()`, `(PluginRlimitConfig).WithDefaults()`
  - `PluginSandboxConfig.Rlimits *PluginRlimitConfig` (additive; existing struct literals remain 100% compatible)
  - `BuildPluginRlimitCommand(cfg PluginRlimitConfig, command string, args []string) (string, []string)`
  - `BuildPluginExecCommand(cfg PluginSandboxConfig, disableSandbox bool, command string, args []string) (string, []string)`
- **`internal/plugins`**:
  - `GitCloner` interface (`CloneAtCommit(ctx context.Context, repoURL, commitSHA, destDir string) error` — structurally matches `tutorial.GitCloner` too)
  - `ExecGitCloner`, `NewExecGitCloner()` (defaulted automatically when `HostConfig.GitCloner == nil`)
  - `ValidateGitSourcePinnedWithOptions(rawURL string, allowLocalFile bool) (repoURL, commitSHA string, err error)`
  - `HostConfig.GitCloner`, `HostConfig.Rlimits`, `HostConfig.SecurityAlertSink func(code, pluginID, message string, auditSeq int64)`
  - `(*Host).SetProgressSink(ProgressSink)` and `(*Host).SetSecurityAlertSink(func(code, pluginID, message string, auditSeq int64))` — thread-safe setters designed for `cmd/zoorompt/runtime.go` to wire `srv.Hub().Publish("plugin.progress", ...)` and `srv.Hub().Publish("security.alert", ...)` after `api.NewServer` initialization
  - `(*Host).ScanSource(ctx context.Context, sourceDir, gitURL string) (ScanReport, error)` (`ScanInstall` delegates to it)
  - `CatalogEntry.LocalPath` & `CatalogEntry.Version`; `GuidePackEntry.Hash`

---

## 4. Tests Run & Results

- `go vet ./internal/osx/... ./internal/plugins/...` — **PASS**
- `go test -race -count=1 ./internal/osx/... ./internal/plugins/...` — **PASS**
  - `internal/osx`: all 7 tests PASS (including `TestPluginRlimitCommandEnforcedInChildPython`)
  - `internal/plugins`: all 12 top-level suites (40+ subtests) PASS:
    - `TestTrustVerifiedSpoofingPrevented` — PASS
    - `TestGitClonerScanAndInstallAndRefusal` — PASS
    - `TestSecurityAlertSinkHooks` — PASS
    - `TestDefaultBundledCatalogAndAll9ReferencePlugins` — PASS
    - `TestReferencePythonPluginsReviewerSnippetGuidePackLens` (`reviewer_python`, `snippet_python`, `guidepack_python`, `lens_python`) — PASS
    - `TestPluginChildRlimitsEnforcedLive` — PASS
    - All existing RT-03 / RT-07 / RT-08 / RT-09 / event / conformance suites — PASS
- Cross-OS `CGO_ENABLED=0` builds:
  - `CGO_ENABLED=0 go build ./...` (darwin/arm64) — **PASS**
  - `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./internal/osx/... ./internal/plugins/...` — **PASS**
  - `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/osx/... ./internal/plugins/...` — **PASS**

---

## 5. Handoff Notes for Wave B (`internal/api`, `cmd/zoorompt`, `web`)

1. **`cmd/zoorompt/runtime.go`**:
   - After `api.NewServer(...)` creates `srv`, call `pluginHost.SetProgressSink(...)` to publish `"plugin.progress"` (`api.WSPluginProgressPayload`) and `pluginHost.SetSecurityAlertSink(...)` to publish `"security.alert"` (`api.WSSecurityAlertPayload`) onto `srv.Hub()`.
   - Wire `api.Dependencies.CatalogPath` to resolve bundled `examples/plugins/catalog.json` (or an embedded copy) so `GET /api/plugins/catalog` serves all 9 reference plugins out of the box.
   - `plugins.NewExecGitCloner()` is already defaulted inside `plugins.NewHost` (zero config required).
2. **`internal/api/handlers_extensions.go`**:
   - `handleScanPlugin` already benefits from real Git cloning via `ScanInstall`, and can switch to `s.deps.Plugins.ScanSource(r.Context(), srcDir, gitURL)` to propagate HTTP request cancellation.
   - `handleInstallPlugin` should permit `srcDir == ""` whenever `gitURL != ""` (passing `GitURL` straight into `s.deps.Plugins.InstallPlugin`), since `InstallPlugin` now clones commit-pinned Git sources directly.
   - `handleListPluginCatalog` can expose `CatalogEntry.LocalPath` and `CatalogEntry.Version` and should map `e.Publisher != nil && e.Signature != nil` conservatively (`reviewed-local` while `D-06` verification is deferred) so UI catalog badges align with the host's trust cap.

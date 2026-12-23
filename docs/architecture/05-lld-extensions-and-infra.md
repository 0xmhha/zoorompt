# 05. Low-Level Design (LLD) — Extensions, Plugins, Sync, Publish, Tutorial, API & CLI

> **Scope**: Detailed module designs, structs, security invariants, function signatures, and post-implementation verification methods for:
> `internal/plugins` + `examples/plugins/`, `internal/review`, `internal/analyse`, `internal/backup`, `internal/sync`, `internal/publish`, `internal/tutorial`, `internal/api`, `internal/webui`, and `cmd/zoorompt`.

---

## 1. `internal/plugins` & `examples/plugins/` — Stdio JSON-RPC Host & 3-Layer Security Guard (Wave 2C)

### 1.1 Core Data Types & Functions
```go
type Manifest struct {
    APIVersion      int               `json:"apiVersion"`
    ID              string            `json:"id"`
    Name            string            `json:"name"`
    Version         string            `json:"version"`
    Description     string            `json:"description"`
    Publisher       *string           `json:"publisher"`
    Signature       *PluginSignature  `json:"signature"`
    Entrypoint      Entrypoint        `json:"entrypoint"`
    ExtensionPoints []string          `json:"extensionPoints"`
    Permissions     Permissions       `json:"permissions"`
    Rules           []RuleManifest    `json:"rules"`
}
type ScanReport struct {
    Verdict      string        `json:"verdict"` // "pass" | "warn" | "block"
    TreeSHA256   string        `json:"treeSha256"`
    Findings     []ScanFinding `json:"findings"`
    Manifest     Manifest      `json:"manifest"`
}
type UICard struct {
    Kind     string     `json:"kind"` // callout | metric-table | key-value | markdown-sanitized
    Title    string     `json:"title"`
    Severity string     `json:"severity,omitempty"`
    Body     string     `json:"body,omitempty"`
    Columns  []string   `json:"columns,omitempty"`
    Rows     [][]string `json:"rows,omitempty"`
    Entries  []KVEntry  `json:"entries,omitempty"`
}
type FixSecurityFinding struct { Severity string; Rule string; File string; Line int; Detail string }

func ScanPluginSource(sourceDir, gitURL string, homeDir string) (ScanReport, error) // Install Guard (F-49, RT-08)
func ComputeTreeSHA256(dir string) (string, error)
func ScanCandidateFixes(edits []TextEdit) []FixSecurityFinding // N-11, RT-07
func SanitizeUICards(raw []UICard) []UICard // F-41, RT-03 (strips scripts, raw HTML, remote URLs/imgs)
```

### 1.2 Host Manager & 3-Layer Guard Invariants (`F-49`, `D-17`, `D-10e`, `RT-08`, `RT-09`)
1. **Layer 1 — Install Guard (`ScanPluginSource`)**:
   - Rejects any git URL without an exact 40-hex commit SHA (`UNPINNED_GIT_URL`).
   - Enforces all §4.1 hard manifest invariants: `prompt.changed` forbids `network=true` or `llmCalls=true`; `local-only` forbids `network=true` and synced `files.write` (via `osx.IsRemoteOrSyncedPath` with `~/` expansion); `redactor` forbids `network=true` and `llmCalls=true`; `storage` forbids plaintext `local-only`.
   - **Entrypoint & `runtimeCheck` containment (`B-08`)**: validates BOTH `entrypoint.command`/`args` AND `entrypoint.runtimeCheck`; normalizes `filepath.Base(cmd)` rejecting `sh`, `bash`, `zsh`, `dash`, `cmd`, `powershell`, `osascript`, `env`, `eval`; bans inline-eval flags (`-c`/`-e` on `python*`, `node`, `ruby`, `perl`); blocks `..` traversal and symlinks escaping plugin root.
   - Static indicator scan: flags undeclared network imports, `~/.ssh`/`~/.aws`/`~/.claude`/`security` CLI access, and `base64 -d | sh` obfuscation.
   - `ComputeTreeSHA256` explicitly rejects any symlink inside the installed snapshot and hashes sorted relative file paths + contents.
   - Upgrade re-approval (`04-plugin-api.md` §3.2): detects widened permissions or changed `tree_sha256` and blocks activation until re-scanned and re-approved.
2. **Layer 2 — Trust Tiers & Review**: `core`, `verified`, `reviewed-local`, `unverified` (blocked by default unless explicitly overridden to `shareable` + `network=false` + `files.write=[]`), plus immediate `revoked` blocking.
3. **Layer 3 — Runtime Process Manager (`*plugins.Host`)**:
   - Pre-spawn verifies active `plugin_event` is NOT `revoked`/`quarantined`/`disabled` AND recomputes `tree_sha256` (`-32008 IntegrityCheckFailed` + appends `plugin_event(quarantined)` + `audit`).
   - Empty `cmd.Env` + `ZOOROMPT_DATA_DIR=<data>/plugins/<id>/state/<data_class>`; restarts process cleanly whenever `data_class` changes (`D-10e`).
   - LSP `Content-Length` framing with 16 MiB cap & fail-fast termination on stray stdout; per-method timeouts; 3-crash-in-60s quarantine; reverse-RPC rate limiter (`-32009`).
   - Reverse RPCs: `host/readBlob` enforces active-task blob hash ACL (`-32003`); `host/requestLlmCall` rejects outside active request (`-32006`) and derives `data_class`/`purpose` strictly on host.
   - `event/run.completed` exposes ONLY `replyBlob`, `cleanedTraceBlob`, `writtenFiles` (never raw `trace`, `stderr`, or `loaded_list`).
   - `HostRedactorAdapter` implements `egress.Redactor` (`D-12`) invoking `redactor/redact` fail-closed (`-32007`).

### 1.3 Sample Reference Plugins (`examples/plugins/`, `F-29`, `F-30`)
- `examples/plugins/linter-python/`: Real zero-dependency Python 3 stdio JSON-RPC 2.0 plugin implementing `initialize`, `linter/check` (token budget + Korean hedging + cross-harness compatibility checks per `F-29`/`F-37`), `candidateFixes[]`, `uiCards[]`, `$/progress`, `$/cancelRequest`, `host/log`, and `shutdown`/`exit`.
- `examples/plugins/redactor-python/`: Deterministic Python 3 local PII/email/phone redactor (`network=false`, `llmCalls=false`, refuses unsupported binary MIME types fail-closed per `D-12`).
- `examples/plugins/formatter-python/`: Candidate-only Markdown frontmatter/spacing formatter (`F-33`).
- `examples/plugins/grader-python/`: Custom deterministic post-run `grader/grade` plugin (`F-30`, reads `cleanedTraceBlob` via `host/readBlob`).
- `examples/plugins/storage-python/`: Sample `storage/push`, `storage/pull`, `storage/list` backup plugin (`age`-ciphertext only, forbids plaintext `local-only`, `D-10b`/`D-10e`).
- Plus Go conformance fixture helpers for `reviewer`, `snippet`, `guidePack`, and `lens` extension points so EVERY single extension point of `F-30` has a passing conformance test!

### 1.4 Verification Method (`internal/plugins`)
- `TestRT08_InstallGuardAndTOCTOUTampering`: runs all 6 manifests in `testdata/fixtures/security/malicious_plugin_manifests.json` (all blocked with exact rules), installs Python linter, modifies 1 byte on disk, asserts pre-spawn returns `-32008`, quarantines, and audits.
- `TestRT09_PluginRawTraceAndClassSwitch`: verifies `host/readBlob` rejects raw trace hash (`-32003`), `host/requestLlmCall` outside active request returns `-32006`, and switching `local-only` → `shareable` restarts process with distinct PID and `ZOOROMPT_DATA_DIR`.
- `TestRT07_CandidateFixSecurityScanner`: feeds `testdata/fixtures/security/malicious_candidate_fix.json`, asserts `curl | sh` and `~/.ssh/id_rsa` flagged high severity.
- `TestPythonLinterAndRedactorConformance`: real subprocess E2E with Python 3 plugins (`F-29`, `D-12`).

---

## 2. `internal/review` & `internal/analyse` (Wave 2D)

### 2.1 `internal/review` (`F-16`–`F-19`)
- `ComposeGuideSet(ctx, st, targetModel) (store.GuideSet, []store.GuideEntry, error)`: deterministically composes `common` + `vendor/<vendor>` + `model/<model>` sorted by entry hash.
- `RunReview(ctx, req ReviewRequest) (ReviewResult, error)`:
  1. Checks `store.FindCachedReview` by `(project_id, version_id, guide_set_id, model, effort, lens_version)` — returns cached result with 0 LLM calls on hit (`F-19`).
  2. Authorizes via `egress.Gate.Prepare(DestModelProvider/Loopback, PurposeReview, TriggeredByEvent=req.TriggeredByEvent)` (`D-10a` rejects event-triggered reviews!).
  3. Runs isolated zero-tool `DirectModelClient` with nonce-delimited prompt content (`N-11`).
  4. **Citation Verification (`F-17`)**: Every finding's `entry_hash` MUST exist in the composed `guide_set` AND its `quoted_span` MUST occur verbatim in that entry's text; any mismatch is downgraded to `entry_hash = "uncited"`.
  5. Scans any proposed fix edits via `plugins.ScanCandidateFixes` (`N-11`), saves append-only `review` + `review_finding`.

### 2.2 `internal/analyse` (`F-20`–`F-24`, `F-34`)
- `RegisterLens(ctx, st, lens store.Lens) error` (data-only versioned lenses, `F-20`).
- `RunAnalysis(ctx, req AnalysisRequest) (AnalysisResult, error)`:
  - Computes effective experiment `data_class` (`D-10f`).
  - Routes through `egress.Gate.Prepare(DestLoopbackModel if local else DestModelProvider, PurposeAnalyse, ...)` — guarantees `local-only` analysis ONLY runs on verified loopback Ollama (`D-10a`, `D-10d`, `D-16`), while `redacted` fails closed without a working `Redactor` (`D-12`).
  - Runs zero-tool `DirectModelClient` with nonce-delimited inputs, verifies every `claim.cited_runs` belongs to `experiment_id`, scans `suggestedEdits` (`N-11`), saves `analysis` + `claim` + `claim_event(hypothesis)`.
- `CreateSuggestionVersion(ctx, req SuggestionRequest) (store.PromptVersion, error)`: creates immutable candidate `prompt_version` + `version_lineage(origin_kind="suggestion")` + **`version_floor` (`D-10f`)** carrying the source claim/review's `data_class` so suggestions can NEVER launder a `local-only` finding into a `shareable` version!
- `LinkClaimFollowup(ctx, st, claimID, followupExpID string, rule ClaimLinkRule) (store.ClaimEvent, error)`: evaluates followup experiment's verdict and appends `claim_event(verified | refuted)` (`F-22`).
- `ComputeRuleEvidenceLevel(ctx, st, pluginID, ruleID string) (RuleEvidenceSummary, error)` (`F-34`, `Q-04`, ADR-002): host-computes `"guide-only" | "one-experiment" | "reproduced"` (2+ distinct verified `answered_models` with adoption-line strict win), marks old `plugin_version_ref` stale, flags contradictions without dropping level.

### 2.3 Verification Method (`internal/review`, `internal/analyse`)
- `TestReviewIsolationAST`: parses Go AST of `internal/runners` & `internal/engine` asserting ZERO imports of `internal/review` (`F-18`).
- `TestGuideComposeCitationUncitedAndCache`: verifies 3-layer composition, fabricated quote downgraded to `uncited`, second call hits cache with 0 LLM calls.
- `TestLocalOnlyAnalysisBlocksExternalAllowsLoopback`: verifies external provider denied, loopback Ollama allowed (`D-10a`, `D-10d`).
- `TestSuggestionInheritsVersionFloor`: verifies candidate from `local-only` claim carries `version_floor = local-only` (`D-10f`).

---

## 3. `internal/backup` & `internal/sync` (Wave 2E)

### 3.1 `internal/backup` (`F-26`, `D-10b`, `N-12`, `RT-11`)
- Uses pure-Go `filippo.io/age` (X25519) + `github.com/klauspost/compress/zstd` (`CGO_ENABLED=0`, ADR-005).
- `RunBackup(ctx, req BackupRequest) (BackupSummary, error)`:
  1. Inspects target path via `osx.IsRemoteOrSyncedPath` (`D-10b`).
  2. Routes through `egress.Gate.Prepare(DestBackupLocal | DestBackupRemote | DestBackupStoragePlugin, PurposeBackup, maxProjectClass, AuthorConfirmedConsent=req.ConfirmedRemoteAndRecovery, IsEncryptedArchive=true)`.
  3. Snapshots SQLite safely under concurrent writes via `VACUUM INTO ?` into temp file.
  4. Streams `zoorompt.db` + `backup-manifest.json` (per-table counts + blob hash index) + incremental delta blobs (skipping hashes present in `req.PreviousManifestHashes`) into `tar` → `zstd` → `age.Encrypt`.
- `VerifyRestore(ctx, archivePath string, identity *age.X25519Identity, expectedCounts map[string]int64) (VerifyReport, error)`:
  - Decrypts & decompresses into clean temp restore root.
  - **Tar-Slip & Symlink Containment (`N-12`, `RT-11`)**: rejects ANY entry with `..`, absolute path, `TypeSymlink`/`TypeLink`, special device, or `private/` segment BEFORE extracting!
  - Opens restored SQLite read-only, verifies exact per-table row counts AND recomputes SHA-256 of every restored blob.

### 3.2 `internal/sync` (`F-27`, `D-07`, `D-12`, `RT-12`)
- `PreflightCheckRLS(ctx, gate *egress.Gate, checker RLSInspector) error`:
  - Queries `pg_class.relrowsecurity` for all **39 synced tables** (excluding `audit`).
  - Routes preflight authorization through `egress.Gate.Prepare(DestCloud, PurposeSync, CloudRLSAllEnabled=(missing==0))` (Row 12 vs Row 13).
  - If even 1 table lacks RLS → returns `ErrRLSDisabled` (`403 RLS_DISABLED`) with ZERO rows/blobs sent and logs `audit` (`RT-12`)!
- `RunSync(ctx, req SyncRequest) (SyncReport, error)`:
  - Executes `PreflightCheckRLS` first.
  - Computes effective `data_class` (`D-10f`) per record/blob: skips `local-only` (0 bytes sent); passes `redacted` through `egress.Gate.Prepare` (fail-closed `D-12` redaction → publish-only redacted copy per ADR-003); pushes/pulls `shareable` rows by ID (`ON CONFLICT DO NOTHING`) and S3 blobs by SHA-256 via `ObjectStore` interface (implemented for S3-compatible HTTP + in-memory fake for tests).

### 3.3 Verification Method (`internal/backup`, `internal/sync`)
- `TestBackupIncrementalAndRestoreVerification`: live concurrent writes + full backup + incremental 2nd backup (skips existing blobs) + clean restore verification.
- `TestRT11_BackupTarSlipAndSymlinkRejection`: craft malicious `.tar.zst.age` with `../../etc/evil` and symlink entry → assert abort with 0 files written outside temp root (`RT-11`).
- `TestRT12_CloudSyncRLSRefusalAndLocalOnlyExclusion`: disable RLS on 1 of 39 tables → assert abort with 0 rows sent + `audit` row; enable all 39 → assert two stores converge while `local-only` project sends 0 rows/blobs (`RT-12`).

---

## 4. `internal/publish` & `internal/tutorial` (Wave 3B)

### 4.1 `internal/publish` (`F-42`, `F-43`, `F-44`, `D-14`, `RT-12`)
- `BuildPackage(ctx, st, versionID, targetFormat, outDir string) (PackageReport, error)`:
  - Generates deterministic target layouts matching DB `release.target_format CHECK ('claude-plugin','codex-skill','agy-plugin')`:
    - `claude-plugin`: `.claude-plugin/plugin.json`, `marketplace.json`, skills files
    - `codex-skill`: `.agents/skills/<name>/SKILL.md` + resources
    - `agy-plugin`: `.antigravity-plugin/plugin.json` + skills files
  - Validates output with built-in schema checks (and optional target CLI validator when present); checks `osx.IsRemoteOrSyncedPath(outDir)` for `D-10b`/`D-12` rules.
- `PublishGitHub(ctx, req GitHubPublishRequest) (store.Release, error)`:
  - Computes `maxClass = max(EffectiveVersionClass(versionID), every cited experiment/claim/case)`.
  - Calls `egress.Gate.Prepare(DestGitHub, PurposePublish, maxClass)` — **Row 17 denies `redacted` & `local-only` with `ErrShareableOnlyRequired` (`RT-12`)**.
  - Rejects direct default-branch push (`main`/`master`) and `ForcePush == true`.
  - Builds `provenance_blob` citing ONLY `shareable` experiments/claims (non-shareable counts summarized anonymously, never named/quoted).
  - Uses Keychain `KeyGitHubToken` strictly in Authorization header (never URL/argv), invokes pluggable `GitHubClient` interface, saves `release` + `audit`.
- `CheckLiveClient(ctx, clientName, targetDir string) (LiveClientStatus, error)` (read-only default) & `InstallLiveClient(ctx, req LiveInstallRequest) (store.DeploymentSmokeTest, error)` (requires `ConfirmCommand == true`, refuses event triggers, captures `prior_state` & exact `undo_command`, runs non-destructive smoke check completely separate from `slot-k`).

### 4.2 `internal/tutorial` (`F-45`, `F-46`, `D-15`)
- `ImportWorkshop(ctx, req ImportWorkshopRequest) (Workshop, error)`:
  - Validates 40-hex commit SHA for Git URLs (`UNPINNED_GIT_URL`), parses `config.yml` (`common`/`vendor`/`model` tags, ordered steps), enforces `osx.ContainPath` refusing `private/` and symlinks.
  - **Untrusted workshop guards (`D-15`)**: refuses workshops declaring `mcp_servers` or uninstalled/unapproved `plugin` graders; never auto-installs plugins.
- `CheckStep(ctx, req CheckStepRequest) (StepCheckResult, error)`:
  - Requires `ApproveAllowedTools == true` if step declares `allowedTools`, enforces `N-05` cost cap, runs `engine.RunTutorialCheck` (`run_kind="tutorial"`, excluded from verdicts), evaluates graders, appends `tutorial_progress`.
- `ExportExperimentAsStep(ctx, req ExportStepRequest) (ExportedStep, error)` (`F-46`):
  - Enforces `egress.Gate.Prepare(DestExportTutorial, PurposeExport, maxClass)` — **Row 20 allows `shareable` ONLY**. Writes importable workshop step (`config.yml`, `README.md`, `starter/`, `cases/`, `answer/`).

### 4.3 Verification Method (`internal/publish`, `internal/tutorial`)
- `TestPublishShareableOnlyAndNoForcePush` (`RT-12`): `redacted` cited experiment returns `ErrShareableOnlyRequired` + `audit`; default-branch / force push rejected; `shareable` succeeds with anonymized counts.
- `TestLiveClientReadOnlyAndOptInUndo`: read-only changes 0 files; opt-in without `ConfirmCommand` fails; with confirmation records `prior_state`, `undo_command`, and `deployment_smoke_test`.
- `TestTutorialUntrustedGuardsAndRoundTripExport`: workshop with `mcp_servers` or uninstalled plugin grader refused; 3-step workshop fails wrong edit & passes valid edit (`run_kind=tutorial`, excluded from verdicts); `F-46` export re-imports cleanly under `F-45`.

---

## 5. `internal/api`, `internal/webui` & `cmd/zoorompt` (Wave 3C & Wave 4)

### 5.1 `internal/api` (`05-api-contract.md`, `RT-01`, `RT-02`, `RT-03`)
- Implements ALL endpoints from `docs/specs/05-api-contract.md` §4.1–§4.7 plus `GET/POST /api/rule-evidence?pluginId=...&ruleId=...` (`F-34`), `POST /api/emergency-stop` (`INF-04`), and `GET /api/health` returning `doctor` + `capabilities` (`INF-12`, `INF-14`).
- **Hardened Middleware (Audit-Fixed)**:
  - `127.0.0.1:0` listener (`net.Listen("tcp4", "127.0.0.1:0")`), writes `session.json` (`0600`).
  - Constant-time token comparison (`subtle.ConstantTimeCompare`), per-IP/session brute-force rate limiter (`429`) on `POST /api/auth/exchange` (`RT-01`).
  - `Host` exact match (`127.0.0.1:<port>`), `Origin` exact match (`http://127.0.0.1:<port>` if present; required on `/ws` browser upgrades).
  - Browser cookie sessions: reject `Sec-Fetch-Site: cross-site` on ALL methods and require `Sec-Fetch-Site: same-origin` on mutating methods; valid `Authorization: Bearer` (CLI/Electron) allowed cleanly when `Sec-Fetch-Site` is absent or `none`.
  - Zero `Access-Control-Allow-*` headers; mandatory `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, strict CSP (`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws://127.0.0.1:<port>; object-src 'none'; frame-ancestors 'none'; base-uri 'none'` — note: CodeMirror 6 `style-mod` requires either per-request nonce or `'unsafe-inline'` for `style-src` ONLY while `script-src 'self'` and `default-src 'self'` remain strictly locked!).
  - Single-use 30 s `#code` exchange → `HttpOnly; SameSite=Strict` cookie + single-use 30 s `wsTicket` (`RT-01`).
  - WebSocket `/ws` (`github.com/coder/websocket`, pure Go): closes with `4401` if no valid `{"type":"auth","ticket":"..."}` within 2,000 ms; ALL server frames use unified `{type, seq, at, payload}` envelope; 1,000-event ring buffer replay on `{"type":"resume","lastSeq":N}`.
  - Raw artifact endpoint `/api/runs/{runId}/artifacts/raw?kind=...&path=...`: validates canonical path, sets `Content-Disposition: attachment` AND **`Content-Security-Policy: sandbox; default-src 'none'`** (`RT-03`, blocks external image beacons!).
  - Blind vote endpoint `/api/experiments/{expId}/blind-pairs/next`: server randomizes `shown_first`, binds opaque single-use `pairId -> {caseId, shownFirst}` server-side, strips `arm`, `versionId`, `label` completely (`F-13`).
  - Export endpoint `/api/experiments/{expId}/export?format=csv|json|html&target=local|share`: routes through `egress` (`D-12` for `redacted` share; `shareable`-only for `INF-16` static script-free HTML).

### 5.2 `internal/webui` & `cmd/zoorompt` (Wave 4)
- `internal/webui/embed.go`: embeds `dist/` via `//go:embed all:dist` (built from `web/` into `internal/webui/dist/` with zero CDN/external assets).
- `cmd/zoorompt/main.go`: complete subcommands: `serve`, `import`, `run`, `status`, `verdict`, `context`, `doctor`, `version`.

### 5.3 Verification Method (`internal/api`, `cmd/zoorompt`)
- `TestRT01_AuthBootstrapReplayAndExpiry`: replay `#code` → `401`, expired `#code` → `401`, `session.json` is `0600`.
- `TestRT02_DNSRebindingCSRFFetchSiteAndWSAuth`: wrong `Host`/`Origin`/`Sec-Fetch-Site` → `403`, zero CORS headers, WS without auth closes `4401` within 2 s.
- `TestRT03_ArtifactSandboxAndCSP`: raw `xss_artifact.html` served with `Content-Disposition: attachment` + `CSP: sandbox`; index served with strict `default-src 'self'`.
- `TestBlindVoteZeroArmLeak`: marshal full JSON response of `/blind-pairs/next` and assert ZERO occurrences of `"arm"`, `"versionId"`, or version labels.
- `TestContractGoldenSchemas`: validate Go API DTOs against `api/schema/` golden fixtures (`D-11`).

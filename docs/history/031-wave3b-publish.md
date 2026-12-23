# 031. Wave 3.1 Track 3B-pub — Cross-Vendor Packager, `shareable`-Only GitHub Publisher & Live Agent Client (`internal/publish`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 3.1 / Track 3B-pub
- **Owned Paths**: `internal/publish/`, `docs/history/031-wave3b-publish.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/publish` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/publish` covering:
1. Cross-Vendor Release Packager (`internal/publish/packager.go`, `F-42`, `D-14`, `D-10b`, `D-12`, `N-12`): deterministic layouts for all 3 canonical DB formats (`claude-plugin`, `codex-skill`, `agy-plugin`), reading immutable bytes via `diff.ReadVersionFiles`, enforcing `osx.IsRemoteOrSyncedPath` + `egress.Gate.Prepare(DestExportLocal | DestExportShare, PurposeExport, effectiveClass)`, `osx.ContainPath` on every written file, and built-in deterministic schema validation (`ValidatePackage`, `ValidatePackageDir`, optional `CLIValidator`).
2. `shareable`-Only GitHub PR/Tag/Release Publisher with Provenance (`internal/publish/github.go`, `F-43`, `D-14`, `RT-12`, `N-08`): `GitHubClient` interface (`CreateBranchAndPR`, `CreateTagOrRelease`), `HTTPGitHubClient` using Keychain `secrets.GitHubToken` strictly in `Authorization: Bearer` header (never URL/argv, redirects refused, error bodies scrubbed via `secrets.RedactText`), `FakeGitHubClient`, strict refusal of `ForcePush`, direct default-branch push (`main`/`master`/`BaseBranch`), and event triggers; full `D-10f` `EffectiveReleaseClass` check routed through `egress.Gate.Prepare(DestGitHub, PurposePublish, maxClass)` (Row 17 denies `redacted` & `local-only` with `egress.ErrShareableOnlyRequired` + `audit` row); shareable-only `provenance_blob` with anonymous `excludedNonShareableCount`; and immutable `store.Release` persistence.
3. Live Agent Client Read-Only Check & Opt-In Install + Undo + Smoke Test (`internal/publish/liveclient.go`, `F-44`, `D-14`): strictly read-only `CheckLiveClient`, read-only confirmation preview `PlanLiveInstall`, explicit opt-in `InstallLiveClient` refusing missing `ConfirmCommand`, event triggers, and any `runs/slot-*` target/backup (direct, nested, or symlinked); capturing `prior_state` and deterministic `undo_command` BEFORE writing; snapshotting prior state on upgrade; running non-destructive post-install digest + schema smoke verification; and persisting CAS log blob + immutable `store.DeploymentSmokeTest`.

Strict package boundary enforced: allowed internal imports ONLY (`internal/osx`, `internal/secrets`, `internal/store`, `internal/egress`, `internal/diff`); zero SQL `UPDATE` statements (`N-04`/`D-18`); `go.mod`/`go.sum` untouched; pure Go (`CGO_ENABLED=0`).

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/publish/packager.go` | Cross-vendor packager (`BuildPackage`, `RecordLocalRelease`, `ValidatePackage`, `ValidatePackageDir`, `ValidTargetFormat`, `CLIValidator`), deterministic manifest digests (`diff.FormatManifest`), `osx.IsRemoteOrSyncedPath` + `egress.Gate` Row 18/19 (`D-10b`/`D-12`) enforcement, and `osx.ContainPath` atomic file writer (`N-12`). |
| `internal/publish/github.go` | `shareable`-only GitHub publisher (`PublishGitHub`, `GitHubClient`, `HTTPGitHubClient`, `NewHTTPGitHubClient`, `FakeGitHubClient`, `NewFakeGitHubClient`, `Provenance` DTOs), `ForcePush` / default-branch / event-trigger guards, `EffectiveReleaseClass` + `egress` Row 17 (`RT-12`) & `INF-15` secret scanning, Keychain Bearer auth (`N-08`), CAS `provenance_blob`, and `store.SaveRelease`. |
| `internal/publish/liveclient.go` | Live agent client integration (`CheckLiveClient`, `PlanLiveInstall`, `InstallLiveClient`, `NormalizeClientName`, `LiveInstaller` + safe contained default FS installer), `runs/slot-*` contamination refusal, pre-write `prior_state` & deterministic `undo_command` capture + upgrade backup snapshot, non-destructive digest/schema smoke verification, and `store.SaveDeploymentSmokeTest`. |
| `internal/publish/publish_test.go` | Comprehensive race-tested suite: `TestBuildPackageAllThreeVendorsAndValidation`, `TestRT12_PublishGitHubShareableOnlyAndNoForcePush`, `TestLiveClientReadOnlyAndOptInInstallUndoSmoke`, and `TestReadContainedDirRejectsSymlinkAndPrivate`. |
| `docs/history/031-wave3b-publish.md` | This structured wave handoff report. |

---

## 3. Key Types, Constants & Interfaces Implemented

### 3.1 Cross-Vendor Packager (`packager.go`)
- **Target format constants** (exact match to SQL `CHECK`): `TargetClaudePlugin = "claude-plugin"`, `TargetCodexSkill = "codex-skill"`, `TargetAgyPlugin = "agy-plugin"`.
- **Sentinel errors**: `ErrUnsupportedTargetFormat`, `ErrInvalidPackage`, `ErrInvalidSkillName`.
- **Interfaces & DTOs**: `CLIValidator`, `BuildPackageRequest`, `PackagedFile`, `PackageValidationIssue`, `ValidationResult`, `PackageReport`.
- **Functions**:
  - `ValidTargetFormat(format string) bool`
  - `BuildPackage(ctx context.Context, st *store.Store, gate *egress.Gate, req BuildPackageRequest) (PackageReport, error)`
  - `RecordLocalRelease(ctx context.Context, st *store.Store, projectID string, pkg PackageReport) (store.Release, error)`
  - `ValidatePackage(targetFormat string, files map[string][]byte) ValidationResult`
  - `ValidatePackageDir(targetFormat, dir string) (ValidationResult, error)`

### 3.2 `shareable`-Only GitHub Publisher (`github.go`)
- **Mode constants**: `PublishModePR = "pr"`, `PublishModeTag = "tag"`, `PublishModeRelease = "release"`; `DefaultGitHubAPIBaseURL = "https://api.github.com"`.
- **Sentinel errors**: `ErrForcePushForbidden`, `ErrDefaultBranchPushForbidden`, `ErrPublishApprovalRequired`, `ErrInvalidOwnerRepo`, `ErrInvalidPublishMode`, `ErrInvalidGitRef`, `ErrGitHubTokenMissing`.
- **Interfaces & Types**: `GitHubClient` (`CreateBranchAndPR`, `CreateTagOrRelease`), `HTTPGitHubClient` (`NewHTTPGitHubClient`), `FakeGitHubClient` (`NewFakeGitHubClient`), `CreatePRInput`, `CreatePRResult`, `CreateTagOrReleaseInput`, `CreateTagOrReleaseResult`, `GitHubPublishRequest`, `Provenance`, `ProvenanceExperiment`, `ProvenanceVerdict`, `ProvenanceClaim`, `ProvenanceCase`.
- **Function**:
  - `PublishGitHub(ctx context.Context, req GitHubPublishRequest) (store.Release, error)`

### 3.3 Live Agent Client (`liveclient.go`)
- **Client constants**: `ClientClaude = "claude"`, `ClientCodex = "codex"`, `ClientAntigravity = "agy"`.
- **Sentinel errors**: `ErrConfirmationRequired`, `ErrSlotContaminationRefused`, `ErrUnsupportedClient`, `ErrSmokeCheckFailed`.
- **Interfaces & DTOs**: `LiveInstaller`, `LiveClientStatus`, `LiveInstallRequest`, `LiveInstallPlan`.
- **Functions**:
  - `NormalizeClientName(clientName string) (normClient, targetFormat string, err error)`
  - `CheckLiveClient(ctx context.Context, clientName, targetDir string) (LiveClientStatus, error)`
  - `PlanLiveInstall(ctx context.Context, req LiveInstallRequest) (LiveInstallPlan, error)`
  - `InstallLiveClient(ctx context.Context, st *store.Store, req LiveInstallRequest) (store.DeploymentSmokeTest, error)`

---

## 4. Tests Run & Results

- `go vet ./internal/publish` — **PASS**
- `go test -race -count=1 -v ./internal/publish` — **100% PASS** (4 top-level tests, 19 subtests):
  - `TestBuildPackageAllThreeVendorsAndValidation`: all 3 vendor layouts (`claude-plugin`, `codex-skill`, `agy-plugin`), deterministic manifest digest, executable `0755` preservation, single-file `SKILL.md` synthesis, optional `CLIValidator`, negative schema & `N-12` checks, `D-10b`/`D-12` synced folder egress enforcement (`local-only` denied, `redacted` fail-closed without redactor, `redacted` succeeds with redactor writing redacted bytes only, local non-synced allows `local-only`).
  - `TestRT12_PublishGitHubShareableOnlyAndNoForcePush`: `RT-12` `shareable` version citing 1 `redacted` experiment returns `egress.ErrShareableOnlyRequired` + writes `audit` row with 0 GitHub calls & 0 releases; `local-only` version, `local-only` `version_floor`, and `local-only` cited experiment all rejected; default branch (`main`/`master`/`refs/heads/main`/`BaseBranch`), `ForcePush=true`, and `TriggeredByEvent=true` all rejected; pure `shareable` PR & Release succeed with verified `provenance_blob` containing anonymous `excludedNonShareableCount: 2` and zero non-shareable IDs/quotes; `HTTPGitHubClient` sends Keychain token strictly in `Authorization: Bearer` header, never in URL/body, scrubs error responses (`N-08`), refuses HTTP redirects & URL credentials, and `INF-15` blocks accidental live credentials inside skill files.
  - `TestLiveClientReadOnlyAndOptInInstallUndoSmoke`: read-only `CheckLiveClient` alters 0 files/timestamps; missing `ConfirmCommand` or `TriggeredByEvent=true` fails with `ErrConfirmationRequired`; targeting `runs/slot-*` directly, nested, via symlink, or via `BackupDir` fails with `ErrSlotContaminationRefused`; confirmed fresh install & upgrade install record `prior_state`, deterministic `undo_command`, backup snapshot, and `deployment_smoke_test(passed)` with CAS `log_blob`; tampered install records `deployment_smoke_test(failed)` and returns `ErrSmokeCheckFailed`; Codex and Antigravity live installs pass end-to-end.
  - `TestReadContainedDirRejectsSymlinkAndPrivate`: verifies `osx.ErrPrivatePathRefused` on `private/` entries.
- `CGO_ENABLED=0 go test -count=1 ./internal/publish` — **PASS**
- Import boundary audit (`go list -f '{{.Imports}}' ./internal/publish`): strictly stdlib + `gopkg.in/yaml.v3` + `internal/{diff,egress,osx,secrets,store}`.
- Append-only audit (`grep -rn -i '\bUPDATE\b' internal/publish/*.go | grep -v '_test.go'`): **0 matches**.

---

## 5. Handoff Notes for Downstream Waves (`internal/api`, `cmd/zoorompt`, QA)

1. **`POST /api/publish/package` (`internal/api`, Wave 3C)**:
   - Call `publish.BuildPackage(ctx, st, gate, req)` (optionally followed by `publish.RecordLocalRelease` if the author wants a local release handle for live-client smoke testing).
   - Map `errors.Is(err, egress.ErrEgressDenied)` → `403 EGRESS_DENIED`, `errors.Is(err, egress.ErrRedactionFailed)` → `403 REDACTION_FAILED`, `errors.Is(err, egress.ErrSecretDetected)` → `403 SECRET_DETECTED`, `errors.Is(err, publish.ErrInvalidPackage)` / `publish.ErrUnsupportedTargetFormat` → `400 VALIDATION_ERROR`.
2. **`POST /api/publish/github` (`internal/api`, Wave 3C)**:
   - Wire `publish.NewHTTPGitHubClient(secretStore, "")` into `publish.GitHubPublishRequest{Store: st, Gate: gate, Client: ghClient, ...}` and call `publish.PublishGitHub(ctx, req)`.
   - Map `errors.Is(err, egress.ErrShareableOnlyRequired)` → `403 SHAREABLE_ONLY_REQUIRED` (`RT-12`), `errors.Is(err, egress.ErrSecretDetected)` → `403 SECRET_DETECTED`, and `ErrForcePushForbidden` / `ErrDefaultBranchPushForbidden` / `ErrPublishApprovalRequired` → `400 VALIDATION_ERROR` (or `403 EGRESS_DENIED` per API contract).
3. **`GET` / `POST /api/publish/live-client` (`internal/api`, Wave 3C)**:
   - `GET`: call `publish.CheckLiveClient(ctx, clientName, targetDir)` (strictly read-only); optionally call `publish.PlanLiveInstall` to present the exact command, `prior_state`, and `undo_command` for UI confirmation.
   - `POST`: call `publish.InstallLiveClient(ctx, st, req)` passing explicit `ConfirmCommand: body.ConfirmCommand` (and `TriggeredByEvent: false`); map `ErrConfirmationRequired` / `ErrSlotContaminationRefused` to `400 VALIDATION_ERROR` / `403 EGRESS_DENIED`.
4. **In-Memory HTTP Transport in Tests**:
   - `HTTPGitHubClient.HTTPClient` can accept a custom `Transport` (as demonstrated in `publish_test.go`) for sandboxed environments where loopback socket binds are disallowed, while retaining full production `CheckRedirect` refusal and Keychain `Authorization: Bearer` header injection.

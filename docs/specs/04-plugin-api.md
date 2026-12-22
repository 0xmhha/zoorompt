# zoorompt plugin API

Status: draft for review (updated 2026-12-22); cites D-01 to D-18 (approved).
Implements [`01-requirements.md`](01-requirements.md) (`F-28` to `F-34`, `F-41`, `F-49`, `N-02`, `N-11`, `N-12`) and
[`02-design.md`](02-design.md) (sections 11, 12, 13). Decisions are cited as `D-nn` from
[`00-decisions.md`](00-decisions.md).

This specification fixes:
1. the plugin manifest, catalog discovery metadata, Security Guard & trust tiers, and installation provenance (`F-28`, `F-41`, `F-49`, `D-06`, `D-17`),
2. the permission, data-class isolation, redaction, and process-restart model (`N-01`, `N-02`, `D-10e`, `D-12`, `F-31`),
3. the stdio JSON-RPC 2.0 transport, framing, pre-spawn integrity verification, lifecycle, timeouts, progress, and cancellation (`F-29`, `F-49`),
4. every extension point contract, including `redactor` and reserved `tutorialPack` (`F-30`, `F-32`, `F-45`, `D-12`),
5. the LSP-shaped diagnostic, security-scanned candidate-fix, and declarative UI contribution formats (`F-29`, `F-33`, `F-34`, `F-41`, `N-11`).

---

## 1. Execution model and isolation (`D-06`, `D-10e`, `F-29`, `F-32`)

Every external plugin runs as a **separate child process** spawned by `internal/plugins`.

- **No in-process plugins**: Plugins may be written in any language (Go, Python, TypeScript/Node, Rust, etc.) as long as they speak JSON-RPC 2.0 over `stdin`/`stdout`.
- **Pre-spawn integrity & trust check (`F-49`, `D-17`)**: Before every spawn, the host verifies the plugin is neither `revoked` nor `quarantined` and recomputes the installed directory's `tree_sha256`. Any tampering immediately blocks execution with `-32008 IntegrityCheckFailed`, quarantines the plugin, and appends an `audit` row.
- **One process per plugin, split by data class (`D-10e`)**: The host runs at most one active process per installed plugin at a time, bound to a single `data_class` (`shareable`, `redacted`, or `local-only`). Whenever a request or event arrives with a `data_class` different from the running process's bound class, the host cleanly shuts down (`shutdown` → `exit`) and restarts the plugin process bound to the new class before dispatching the request.
- **State folder split by data class (`D-10e`)**: `ZOOROMPT_DATA_DIR` is set to `<data>/plugins/<id>/state/<data_class>` (mode `0700`) so disk state never mixes across data classes.
- **Clean environment**: The host builds `cmd.Env` from an empty map and passes only `PATH` (minimal system path), `HOME=<plugin-temp-dir>`, `TMPDIR=<plugin-temp-dir>`, `ZOOROMPT_PLUGIN_ID`, `ZOOROMPT_API_VERSION=1`, `ZOOROMPT_DATA_CLASS=<data_class>`, and `ZOOROMPT_DATA_DIR=<data>/plugins/<id>/state/<data_class>`. No user shell variables or API keys are inherited (`N-08`).
- **Zero-secret rule**: Plugins never receive LLM API keys, OAuth tokens, or cloud credentials. Any LLM call a plugin is permitted to make goes through the host reverse-RPC `host/requestLlmCall`, which routes through `internal/egress` (deriving `data_class` and `purpose` on the host, checking cost cap, reading Keychain, and writing an `audit` row).
- **Resource caps & OS sandbox (best effort, macOS first — `D-08`, `R-03`, `N-12`)**: The host enforces OS resource caps (`rlimit` CPU/memory/FD) and per-request reverse-RPC rate limits (`-32009 RateLimitExceeded`). On macOS, `internal/osx` wraps plugin execution with a generated `sandbox-exec` Seatbelt profile restricting filesystem reads/writes to the plugin install directory, its active `<data_class>` state directory, and any explicitly granted file scopes, and denying network sockets unless `permissions.network.allowed == true`. Because `sandbox-exec` is deprecated, **host-side enforcement is always the primary control**.
- **Trust boundary for runners (`F-32`)**: Runners (`claudecode`, `claudeapi`, Phase 4 `ollama`, Phase 7 `openai`, `codex`, `antigravity`) are compiled-in trusted core extensions implementing the Go `Runner` interface (`02-design.md` §5.1). External plugins cannot register as runners in v1 and cannot inspect or inject input into an in-progress run.

---

## 2. Transport, framing, and lifecycle

### 2.1 Framing

Communication uses **JSON-RPC 2.0** over `stdin` (Host → Plugin) and `stdout` (Plugin → Host) with **LSP-style `Content-Length` framing**:

```text
Content-Length: <byte-length>\r\n
\r\n
<UTF-8 JSON-RPC 2.0 payload>
```

- **Protocol-only stdout**: `stdout` carries **only** valid framed JSON-RPC messages. All plugin logs must go to `stderr` (captured into `<data>/logs/plugin-<id>.log`) or `host/log`.
- **Fail-fast framing**: A malformed header, non-numeric or negative `Content-Length`, or frame exceeding the **16 MiB** ceiling immediately terminates the plugin process under the crash policy (§2.3); the host never attempts stream resynchronization.
- **Large blobs**: Payloads above 256 KiB (traces, written files) are not inlined; the host pushes blob hashes in request params and the plugin reads needed slices via `host/readBlob`.

### 2.2 Process lifecycle and optional progress

```mermaid
sequenceDiagram
    participant Host as zoorompt Host (internal/plugins)
    participant Plug as Plugin Process (bound to data_class)

    Host->>Host: Verify trust tier, non-revoked, and tree_sha256 integrity (-32008)
    Host->>Plug: spawn (clean env, rlimit, ZOOROMPT_DATA_DIR=.../state/{data_class}, sandbox)
    Host->>Plug: request "initialize" { apiVersion, pluginId, dataClass, grantedPermissions }
    Plug-->>Host: result { name, version, capabilities, extensionPoints }
    Host->>Plug: notification "initialized" {}

    loop Active Session (same data_class)
        Host->>Plug: request "{extPoint}/{method}" (per-method timeout)
        opt Optional Progress (reviewer / lens / grader / storage)
            Plug->>Host: notification "$/progress" { token, message, percentage?, spentUsd? }
        end
        opt Reverse Host RPC (only inside an active request, rate-limited)
            Plug->>Host: request "host/readBlob" or "host/requestLlmCall"
            Host-->>Plug: result (host-derived data_class & purpose, egress & ACL checked)
        end
        Plug-->>Host: result (or JSON-RPC error)
    end

    opt Data Class Switch or Shutdown
        Host->>Plug: request "shutdown" {} (timeout: 3s)
        Plug-->>Host: result null
        Host->>Plug: notification "exit" {}
        Note over Host,Plug: If process does not exit within 2s: SIGTERM -> wait 2s -> SIGKILL
    end
```

- **Optional `$/progress` notification**: Long-running plugins (`reviewer`, `lens`, `grader`, `storage`) may send `$/progress` notifications (`{ token, message, percentage?, spentUsd? }`) to update UI status and cost meters during execution.

### 2.3 Per-method timeouts and crash policy

Timeouts are scoped by extension point:

| Method / Phase | Default Timeout | Max Configurable | On Timeout |
|---|---:|---:|---|
| `initialize` | 5 s | 15 s | Mark plugin `failed`, terminate process |
| `linter/check` | 2 s | 5 s | Send `$/cancelRequest`, drop stale diagnostics |
| `redactor/redact` | 5 s | 15 s | Cancel, **fail closed** (block external send, `D-12`) |
| `formatter/format` | 5 s | 15 s | Cancel, surface non-blocking error |
| `snippet/*`, `guidePack/*` | 5 s | 15 s | Cancel, return error to caller |
| `grader/grade` | 60 s | 300 s | Cancel, record `grader_result.result = "error"` |
| `reviewer/review`, `lens/analyse` | 180 s | 600 s | Cancel, stop cost meter, record cancelled |
| `storage/*` | 120 s | 600 s | Cancel, abort transfer cleanly |
| `shutdown` | 3 s | 3 s | Escalate `SIGTERM` → `SIGKILL` |

- **Crash backoff**: Unexpected process exit (or framing violation) triggers lazy restart on next demand with exponential backoff (1 s, 2 s, 4 s). After 3 crashes within 60 seconds, the plugin enters `quarantined` state until manually re-enabled by the author.

---

## 3. Plugin manifest (`zoorompt-plugin.json`)

Every plugin root directory must contain `zoorompt-plugin.json`.

### 3.1 Manifest schema

```json
{
  "$schema": "https://zoorompt.dev/schemas/plugin-manifest.v1.json",
  "apiVersion": 1,
  "id": "com.example.ko-clarity-linter",
  "name": "Korean Prompt Clarity Linter",
  "version": "0.1.0",
  "description": "Flags ambiguous Korean hedging expressions and proposes concrete candidate edits.",
  "license": "MIT",
  "homepage": "https://github.com/example/ko-clarity-linter",
  "publisher": null,
  "signature": null,
  "entrypoint": {
    "command": "python3",
    "args": ["main.py"],
    "runtimeCheck": ["python3", "--version"]
  },
  "extensionPoints": ["linter", "formatter"],
  "permissions": {
    "network": {
      "allowed": false
    },
    "files": {
      "read": [],
      "write": []
    },
    "llmCalls": {
      "allowed": false,
      "maxUsdPerCall": 0
    },
    "dataClasses": ["local-only", "redacted", "shareable"],
    "events": ["prompt.changed", "prompt.saved"]
  },
  "rules": [
    {
      "id": "ko-clarity/no-vague-hedging",
      "title": "Avoid vague hedging in directives",
      "defaultSeverity": "warning",
      "defaultEvidenceLevel": "guide-only"
    }
  ]
}
```

> **Note (`D-10e`)**: `network.hosts` allow-lists are intentionally omitted in v1 because nothing enforces per-host filtering until a host-side outbound proxy exists. Network permission is a boolean (`network.allowed`) enforced at the OS sandbox layer (`sandbox-exec`) and checked at install time against `dataClasses`.

### 3.2 Provenance & installation rules (`D-06`, `F-28`)

1. **Allowed install sources**:
   - Local directory path — copied or linked with manifest content hash recorded in `plugin.manifest_blob`.
   - Git repository URL **strictly pinned to a full 40-character hexadecimal commit SHA** (`https://...#<40-hex-sha>` or `--commit <40-hex-sha>`). Unpinned URLs, branch names (`main`), or mutable tags (`v1.0.0`) are **refused**.
2. **Reserved provenance fields (`D-06`)**: `publisher` (`string | null`) and `signature` (`{ algorithm, publicKeyId, value } | null`) are schema-validated if present and reserved for a future signed registry without bumping `apiVersion`.
3. **Approval gate**: Installation displays the Install Guard Risk Report (§3.3) plus every requested permission (`network.allowed`, `files.read`, `files.write`, `llmCalls`, `dataClasses`, `events`) and requires explicit author approval before recording `plugin_review` and appending an `approved` row (with `granted_permissions`) to `plugin_event` (`D-18`).
4. **Upgrade re-approval**: Any upgrade that expands permissions (enabling network, widening `files`, raising `maxUsdPerCall`, adding a `dataClass` or `event`) or changes `tree_sha256` blocks activation until re-scanned and re-approved.

### 3.3 Install Guard static security scanner (`F-49`, `N-12`, `D-17`)

Before the permission approval screen opens, `internal/plugins/install` runs deterministic checks and stores `scan_report_blob` in `plugin_review`:

1. **Manifest invariants**: Enforces all §4.1 hard invariants (hard block on violation).
2. **Entrypoint & path containment**: Rejects `..`, symlink escapes outside plugin root, shell wrapper invocations (`sh -c`, `bash -c`, `cmd /c`, `eval`), and unexpected executables.
3. **Suspicious indicator scan**: Scans plugin scripts/sources for direct network imports/calls when `network.allowed == false`, sensitive path access (`~/.ssh`, `~/.aws`, `~/.claude`, Keychain `security` CLI), obfuscated execution (`base64 -d | sh`, dynamic `exec`), and undeclared binaries, classifying findings as `block` (hard refusal) or `warn` (Risk Report).
4. **Integrity digest lock**: Computes canonical `tree_sha256` across all plugin files and locks it on the immutable `plugin` install record (`plugin.install_id` PK, `D-18`) for pre-spawn verification (§1). Upgrades append a new `plugin` install row (`install_id`) and a new `plugin_event(upgraded)` row instead of mutating prior records.

### 3.4 Trust tiers & Security Review workflow (`F-49`, `D-17`)

| Trust Tier | Criteria | Allowed Capabilities |
|---|---|---|
| `core` | Compiled-in Go extensions (`internal/runners`) | Trusted runner execution (`F-32`) |
| `verified` | Signed by trusted publisher (`publisher`/`signature`) + passed registry review + not revoked | Full declared permissions subject to author approval & `D-10e` |
| `reviewed-local` | Passed Install Guard (`verdict != block`) + author completed security review checklist (`plugin_review`) + locked `tree_sha256` | Full declared permissions subject to author approval & `D-10e` |
| `unverified` | Failed review checklist or missing signature/review sign-off | Blocked by default; explicit override allows only `shareable` + `network=false` + `files.write=[]` |

Revoked plugins (author action or future advisory feed) are blocked immediately before spawn and logged in `audit`.

---

## 4. Permissions, data classes, and event filtering (`D-10c`, `D-10e`, `D-12`, `F-31`, `N-01`, `N-02`)

### 4.1 Hard invariants enforced by the host

| Invariant | Enforcement |
|---|---|
| **Deterministic linter rule (`F-31`)** | Any plugin subscribed to `prompt.changed` MUST declare `network.allowed == false` and `llmCalls.allowed == false`. Rejected at install time otherwise. |
| **`local-only` manifest gate (`D-10e`)** | Any manifest listing `"local-only"` in `permissions.dataClasses` MUST declare `network.allowed == false` and MUST NOT declare any `files.write` scope resolving (after symlinks) under a synced/remote path (`~/Library/Mobile Documents`, `~/Library/CloudStorage`, Dropbox, OneDrive, non-local mounts — same check as `02-design.md` §14). Rejected at install time otherwise. |
| **`storage` plugin gate (`D-10b`, `D-10e`)** | A `storage` plugin MUST NOT list `"local-only"` in `dataClasses` (it never receives plaintext `local-only` records or blobs). It transfers ONLY locally `age`-encrypted archive paths (`02-design.md` §14), and when a full backup snapshot includes `local-only` projects, the host enforces the `D-10b` author consent + confirmed recovery code gate before calling `storage/push`. |
| **`redacted` data rule (`D-12`)** | Any `redactor` plugin MUST declare `network.allowed == false` and `llmCalls.allowed == false`. `redacted` data follows the `local-only` rules wherever `local-only` may go (including `host/requestLlmCall` for `judge` to the run's provider and `auth_mode` or a loopback model, author-started `review`, loopback `analyse`; plugins never make `run` calls, `F-32`). Before dispatching any `redacted` request, event, or `host/requestLlmCall` to a plugin with `network.allowed == true` or a synced-folder `files.write` scope (or to a destination/purpose `local-only` may not reach), the host runs `redactor/redact` first and passes ONLY the redacted output/blob hash; no redactor, an error, or a timeout fails closed (`-32007`). |
| **Post-run read-only & cleaned-trace isolation (`F-32`, `D-10a`)** | No event is dispatched while a runner child process is alive. `event/run.completed` fires strictly after process exit, slot collection, and `private/` folder removal, and exposes ONLY cleaned artifacts (`replyBlob`, `cleanedTraceBlob`, declared `writtenFiles`) — NEVER raw `trace`, `stderr`, or `loaded_list`. |
| **Push-only scoping & blob ACL (`D-10e`)** | The host pushes everything a call needs in request params. `host/readBlob(hash)` succeeds ONLY for blob hashes explicitly referenced in the currently active request or event delivered to that plugin process. No pull/search RPCs (`host/getChangeUnits`, etc.) exist. |
| **Host-derived LLM policy (`D-10a`, `D-10e`)** | `host/requestLlmCall` accepts neither `dataClass` nor `purpose`. The host derives both from the active host-to-plugin request, refuses calls outside an active request, and applies `02-design.md` §13 (`D-10a`, `D-10d`). |
| **Audit logging** | Every install, permission change, `host/requestLlmCall`, and egress authorization appends a row to `audit` (`02-design.md` §11). |

### 4.2 Event catalog (`F-31`)

Events are sent as JSON-RPC notifications (`method: "event/<name>"`) only to plugins subscribed to the event and granted the payload's effective `data_class` (`D-10f`).

| Event | Trigger | Allowed Subscribers | Payload Summary |
|---|---|---|---|
| `event/prompt.changed` | Editor buffer edit (debounced 250 ms) | Deterministic linters only (`network=false`, `llmCalls=false`) | `{ projectId, baseVersionId, file, text }` |
| `event/prompt.saved` | New immutable `prompt_version` stored | Subscribed plugins permitted for effective `dataClass` (`redacted` → redacted blob if networked/synced) | `{ projectId, versionId, parentId, kind, manifestBlob }` |
| `event/experiment.before` | Experiment validated, before first run | Read-only observers | `{ experimentId, projectId, changeId, environmentId, caseIds, runsPerCase, costCap }` |
| `event/run.completed` | Single run exited & artifacts cleaned | Post-run graders/observers (**cleaned artifacts only**) | `{ runId, experimentId, caseId, arm, status, replyBlob, cleanedTraceBlob, writtenFiles, behaviourEventCount }` |
| `event/experiment.completed` | All runs finished/cancelled & verdicts stored | Analysers/notifiers | `{ experimentId, status, verdictSummary, totalCostUsd }` |
| `event/analysis.completed` | Analysis & claims stored | Suggestion/notification observers | `{ analysisId, experimentId, lens, lensVersion, claimIds }` |
| `event/backup.scheduled` | Backup schedule tick | Storage/backup plugins | `{ backupId, target, archivePath, manifestHash }` |

---

## 5. Extension point RPC contracts (`F-30`, `D-12`)

### 5.1 `linter` — Deterministic static checks (`F-29`, `F-34`)

- **Tables fed**: none (diagnostics and candidate fixes are transient; where `F-34` lint-rule evidence links live is open in `Q-04`, decided before phase 4).
- **Method**: `linter/check`
- **Params**:
```json
{
  "projectId": "01J...",
  "versionId": "sha256:...",
  "files": [{ "path": "SKILL.md", "text": "...", "languageId": "markdown" }],
  "targetModel": "claude-sonnet-4-6",
  "changeUnits": []
}
```
- **Result**: `{ "diagnostics": [ /* ZooromptDiagnostic (§7) */ ] }`

### 5.2 `formatter` — Candidate-only formatting (`F-33`)

- **Tables fed**: none directly (accepting edits creates a new `prompt_version`).
- **Method**: `formatter/format`
- **Params**: `{ "versionId": "sha256:...", "files": [{ "path": "SKILL.md", "text": "..." }], "options": { "tabSize": 2 } }`
- **Result**:
```json
{
  "edits": [
    {
      "file": "SKILL.md",
      "range": { "start": { "line": 0, "character": 0 }, "end": { "line": 2, "character": 0 } },
      "newText": "---\nname: example\n---\n"
    }
  ],
  "summary": "Normalized frontmatter spacing"
}
```
- **Host behaviour (`F-33`)**: Never edits in place. Opens a Candidate Diff preview; accepting creates a new immutable `prompt_version` (`parent_id = versionId`) and offers to start an A/B experiment.

### 5.3 `reviewer` — Guide-cited prompt review (`F-17`, `F-18`, `F-19`)

- **Tables fed**: `review`, `review_finding`.
- **Host-derived LLM purpose (`D-10a`)**: `review` (only allowed when author-initiated, never triggered from an event).
- **Method**: `reviewer/review`
- **Params**:
```json
{
  "versionId": "sha256:...",
  "files": [{ "path": "SKILL.md", "blobHash": "sha256:..." }],
  "guideSet": {
    "id": "sha256:...",
    "targetModel": "claude-sonnet-4-6",
    "entries": [{ "hash": "sha256:...", "layer": "common", "sourceUrl": "...", "text": "..." }]
  },
  "reviewerModel": "claude-opus-4-6",
  "effort": "high"
}
```
- **Result**: `{ "diagnostics": [ /* ZooromptDiagnostic with citation */ ], "summary": "...", "costUsd": 0.04 }`
- **Host verification (`F-17`)**: Each finding's `citation.entryHash` must exist in `guideSet.entries` and `citation.quotedSpan` must appear verbatim in that entry's text; failures are stored as `uncited`.

### 5.4 `snippet` — Reusable prompt/skill building blocks

- **Tables fed**: **none**. Snippets are plugin-owned templates bundled in the plugin install directory (read-only) or stored in the plugin's own `ZOOROMPT_DATA_DIR`. They are authoring aids, not append-only experimental evidence (`N-04`); once expanded into a prompt and saved, the resulting prompt is stored as a normal `prompt_version` (`F-01`). Because `ZOOROMPT_DATA_DIR` is split per `data_class` (`D-10e`), a snippet saved while working in a `local-only` project is intentionally not visible in a `shareable` project.
- **Methods**:
  - `snippet/list` → `{ "snippets": [{ "id", "title", "prefix", "description", "tags", "targetModels", "body" }] }`
  - `snippet/expand` (`{ "snippetId", "variables" }`) → `{ "text": "..." }`

### 5.5 `guidePack` — Versioned guide entries (`F-16`)

- **Tables fed**: `guide_entry`, `guide_set`.
- **Method**: `guidePack/export` (`{ "since": null }`)
- **Result**: `{ "packVersion": "2026.12.1", "entries": [{ "layer", "title", "sourceUrl", "fetchedAt", "quote", "text" }] }`
- The host hashes each entry and inserts it append-only into `guide_entry`.

### 5.6 `grader` — Custom post-run evaluation (`F-04`, `F-32`)

- **Tables fed**: `grader_result`.
- **Host-derived LLM purpose (`D-10a`)**: `judge` (receives cleaned turns only — no `system/init`, stderr, or local paths when `host/requestLlmCall` is invoked).
- **Method**: `grader/grade`
- **Params**:
```json
{
  "runId": "01J...",
  "caseId": "sha256:...",
  "graderConfig": { "threshold": 0.9 },
  "artifacts": {
    "replyBlob": "sha256:...",
    "cleanedTraceBlob": "sha256:...",
    "writtenFiles": [{ "path": "output.html", "blob": "sha256:..." }]
  },
  "behaviourEvents": []
}
```
- **Trace given to graders (`D-10a`)**: the host passes only `cleanedTraceBlob`, the model and tool turns with `system/init`, stderr, and local paths removed, the same payload as a `judge` call. The raw trace is never referenced, so `host/readBlob` cannot reach it (`-32003`).
- **Result**: `{ "result": "pass" | "fail" | "error", "reason": "...", "metrics": {}, "judgeModel": null, "judgeEffort": null }`

### 5.7 `lens` — Experiment & diff analysis lens (`F-20`, `F-21`, `F-22`)

- **Tables fed**: `lens`, `analysis`, `claim`.
- **Host-derived LLM purpose (`D-10a`)**: `analyse` (`local-only` restricted to loopback models per `D-10d`).
- **Method**: `lens/analyse`
- **Params**: `{ "experimentId", "lensName", "lensVersion", "analyserModel", "effort", "changeUnits": [], "verdicts": [], "runRefs": [{ "runId", "arm", "caseId", "status", "envFailureReason", "cleanedTraceBlob" }] }`. As for graders (§5.6), only the cleaned trace is passed; the raw trace is never referenced, so `host/readBlob` cannot reach it.
- **Result**:
```json
{
  "summary": "...",
  "output": { "findings": [] },
  "claims": [{ "text": "...", "citedRuns": ["01J..."] }],
  "suggestedEdits": [{ "title": "...", "rationale": "...", "edits": [] }],
  "costUsd": 0.12
}
```
The host verifies that every `citedRuns` ID belongs to `experimentId` and saves `suggestedEdits` only as optional candidate versions (`F-23`).

### 5.8 `storage` — Custom backup backend (`F-26`, `F-30`, `D-10e`)

- **Tables fed**: none (writes `audit` rows via host).
- **Constraints (`D-10b`, `D-10e`)**: Must NOT declare plaintext `"local-only"` in `dataClasses`. Receives only `age`-encrypted, `zstd`-compressed archive files produced by `internal/backup` (`02-design.md` §14); pushing a full snapshot containing `local-only` projects requires the `D-10b` author consent and confirmed recovery code gate.
- **Methods**:
  - `storage/push` (`{ "archivePath", "manifestHash", "incremental": true }`) → `{ "remoteRef", "bytesTransferred" }`
  - `storage/pull` (`{ "remoteRef", "destPath" }`) → `{ "manifestHash", "bytesVerified": true }`
  - `storage/list` → `{ "snapshots": [{ "remoteRef", "createdAt", "manifestHash", "sizeBytes" }] }`

### 5.9 `runner` — Trusted core extension (`F-32`, `F-35`, `F-36`)

Runners are **not** external stdio plugins in v1. They compile into `internal/runners` and implement the Go `Runner` interface (`02-design.md` §5.1). External plugins observe runner outputs strictly post-run via `event/run.completed` and `grader/grade`.

### 5.10 `redactor` — Fail-closed redaction (`N-02`, `D-12`, phase 4)

- **Status**: in `F-30` from phase 4 (`D-12`). Redaction applies only where `local-only` data may not go and `shareable` data may (cloud sync, external `analyse` and F-23 suggestions, cross-provider `judge`, plugins with network or synced-folder writes, exports for sharing). Note: GitHub releases (`F-43`, `D-14`) require `shareable` versions only and do not publish redacted outputs, because redacting alters the content hash. `run` payloads, and `judge` payloads to the run's provider and `auth_mode` or a loopback model, are not redacted, so experiments measure the recorded version; a cross-provider `judge` payload is. A `redacted` project with no redactor behaves as `local-only`.
- **Tables fed**: none (writes an `audit` row on every redaction pass).
- **Constraints (`D-12`)**: Must declare `network.allowed == false` and `llmCalls.allowed == false`. Runs locally before a `redacted` payload goes to one of the destinations above. Any error, crash, timeout, or unsupported content type fails closed and blocks the send.
- **Method shape (finalized in phase 4)**: `redactor/redact`
  - **Params**: `{ "contentType": "text/plain" | "application/json", "text": "..." }` (or `{ "blobHash": "sha256:..." }`)
  - **Result**: `{ "redactedText": "...", "replacements": 3, "rulesVersion": "1.0.0" }` (the multi-blob and structured-content contract is finalized in phase 4).

### 5.11 `tutorialPack` — Reserved declarative workshop provider (`F-45`, `D-15`)

- **Status**: Name reserved only; not built in phase 7 (`D-15`), because Git and folder workshops already satisfy `F-45`. If opened later, it would supply structured Git-backed or bundled prompt-engineering workshops (`config.yml`, starter prompt/skill, cases/graders, hints, verified answer + A/B rationale) rendered inside the isolated tutorial workspace (`run_kind = tutorial`).
- **Tables fed**: `tutorial_progress` (written by the host, never directly by the plugin).
- **Method shape (reserved)**: `tutorialPack/list` → `{ "workshops": [{ "id", "name", "level", "tags", "stepCount" }] }`, `tutorialPack/getStep` (`{ "workshopId", "stepId" }`) → `{ "readme", "starterFiles", "cases", "hints", "answerFiles", "evidenceSummary" }`.

---

## 6. Plugin → Host reverse RPC methods (`D-10e`)

Plugins may invoke **only** the following host methods (no pull/query methods such as `host/getChangeUnits` exist; the host pushes required inputs in request params):

| Method | Required Permission | Params & Enforcement |
|---|---|---|
| `host/readBlob` | Active task references the hash | `{ "hash": "sha256:...", "offset": 0, "limit": 262144 }` → `{ "dataBase64", "totalBytes", "eof" }`. Rejects any hash not referenced in the active request/event (`-32003`). |
| `host/requestLlmCall` | `permissions.llmCalls.allowed == true` + active request | `{ "provider", "model", "effort", "messages", "maxTokens" }`. **No `dataClass` or `purpose` field**: host derives both from the active request, refuses calls outside an active request (`-32006`), checks `D-10a`/`D-10d`/`maxUsdPerCall`, injects Keychain secret, and writes an `audit` row. |
| `host/log` | None | `{ "level": "debug" \| "info" \| "warn" \| "error", "message": "...", "fields": {} }` → logged to plugin log file (never printed to stdout). |

---

## 7. LSP diagnostic and candidate fix format (`F-29`, `F-33`, `F-34`)

Diagnostics conform to the Language Server Protocol `Diagnostic` object, with zoorompt provenance in `data`:

```json
{
  "file": "SKILL.md",
  "range": {
    "start": { "line": 14, "character": 2 },
    "end": { "line": 14, "character": 38 }
  },
  "severity": 2,
  "code": "ko-clarity/no-vague-hedging",
  "source": "com.example.ko-clarity-linter",
  "message": "Avoid ambiguous hedging ('가능하면'); specify an explicit condition or hard constraint.",
  "data": {
    "citation": {
      "entryHash": "sha256:9f86...",
      "layer": "common",
      "sourceUrl": "https://docs.anthropic.com/...",
      "quotedSpan": "Be explicit and direct about constraints."
    },
    "evidence": {
      "level": "guide-only",
      "experimentIds": []
    },
    "candidateFixes": [
      {
        "title": "Replace '가능하면' with explicit MUST constraint (Create Candidate Version)",
        "rationale": "Eliminates ambiguity in tool selection",
        "edits": [
          {
            "file": "SKILL.md",
            "range": { "start": { "line": 14, "character": 2 }, "end": { "line": 14, "character": 8 } },
            "newText": "반드시"
          }
        ]
      }
    ]
  }
}
```

- `severity`: LSP enum (`1` Error, `2` Warning, `3` Information, `4` Hint).
- `data.citation`: `null` or `{ "uncited": true }` when a reviewer finding lacks a verified guide entry (`F-17`).
- `data.evidence.level`: `"guide-only"` | `"one-experiment"` | `"reproduced"` (`F-34`). The host computes the level; a level sent by a plugin is never shown above `guide-only`. How evidence links are stored and counted across models is open in `Q-04` (open; candidate agreed for review: append-only `rule_evidence` with `plugin_version_ref` (git commit, or manifest/folder hash for folder installs), `supported_arm`, direction `supports`/`contradicts`/`withdrawn`; only the author links; the host computes the level; re-checked against phase 1 traces and decided before phase 4).
- `data.candidateFixes`: Statically scanned for suspicious directives (`N-11`) and applied **only** via the Candidate Diff preview flow (`F-33`).

### 7.1 Declarative UI contributions (`F-41`)

Because external plugins run as isolated stdio processes (never injecting JavaScript into the React UI), `grader`, `lens`, `reviewer`, and `linter` responses may attach an optional `uiCards[]` array using a strict host-rendered declarative schema with **no remote resources of any kind** (no raw HTML, no `<script>`, no `<img>` or external media, no iframes, no URL-loading elements). The local web UI enforces `Content-Security-Policy: default-src 'self'` (`02-design.md` §2) so a plugin card can never trigger browser network traffic that bypasses `internal/egress` (`N-01`).

```json
{
  "uiCards": [
    {
      "kind": "metric-table",
      "title": "Prompt Constraint Coverage",
      "columns": ["Rule", "Arm A", "Arm B", "Delta"],
      "rows": [["No install attempts", "0/3", "3/3", "+3"]]
    },
    {
      "kind": "callout",
      "severity": "info",
      "title": "First divergence at turn 2",
      "body": "Arm B invoked Bash pip install after R3 was removed."
    }
  ]
}
```

Supported `kind` values: `"callout"`, `"metric-table"`, `"key-value"`, `"markdown-sanitized"` (rendered through a strict allow-list sanitizer that strips images, embeds, raw HTML, and any element capable of fetching a remote URL; external links are not auto-fetched).

### 7.2 Plugin catalog entry format (`F-41`, `D-06`)

Commit-pinned plugin catalogs (local JSON or Git-hosted directory) list entries with `{ "id", "name", "description", "repoUrl", "commitSha", "apiVersion", "extensionPoints", "requestedPermissions", "publisher", "signature" }`. The host always verifies the 40-hex `commitSha` and runs the normal permission approval gate (§3.2) before install.

---

## 8. Standard error codes

| Code | Name | Meaning |
|---|---|---|
| `-32700` .. `-32603` | JSON-RPC Standard | Parse error, Invalid Request, Method not found, Invalid params, Internal error |
| `-32800` | `RequestCancelled` | Cancelled via `$/cancelRequest` (LSP standard) |
| `-32001` | `PermissionDenied` | Host rejected reverse RPC due to missing grant or data-class policy (`D-10a`/`D-10e`) |
| `-32002` | `CostCapExceeded` | `host/requestLlmCall` would exceed plugin or experiment cost cap |
| `-32003` | `BlobOutOfScope` | `host/readBlob` requested a hash not referenced in the active request/event |
| `-32004` | `TimeoutExceeded` | Plugin failed to respond within the method timeout |
| `-32005` | `InvalidCitation` | Reviewer finding failed guide-set citation verification |
| `-32006` | `NoActiveRequest` | `host/requestLlmCall` invoked outside an active host-to-plugin request (`D-10e`) |
| `-32007` | `RedactionFailed` | `redactor/redact` failed, timed out, or refused an unsupported content type; send blocked (fail closed, `D-12`) |
| `-32008` | `IntegrityCheckFailed` | Pre-spawn `tree_sha256` mismatch or plugin revoked; process blocked and quarantined (`F-49`) |
| `-32009` | `RateLimitExceeded` | Plugin exceeded reverse-RPC call/log rate limit (`N-12`) |

---

## 9. Conformance and sample plugin verification (`F-29`, `F-30`)

Every extension point has a sample plugin under `examples/plugins/<extension-point>/` and automated Go integration tests in `internal/plugins/conformance_test.go`:

1. **Cross-language stdio & framing test (`F-29`)**: A zero-dependency Python 3 linter plugin (`examples/plugins/linter-python/`) completes `initialize` → `linter/check` → returns valid `ZooromptDiagnostic` with `candidateFixes` → handles `shutdown`/`exit`; emitting stray text to `stdout` or an oversize frame terminates the process under crash policy.
2. **Data-class & `D-10e` isolation tests (`F-28`, `F-31`)**:
   - Unpinned git URL installation is refused.
   - `prompt.changed` linter requesting `network.allowed = true` is refused.
   - Manifest listing `local-only` with `network.allowed = true` or synced `files.write` is refused.
   - Switching a plugin from `local-only` to `shareable` restarts the process with a distinct `ZOOROMPT_DATA_DIR`.
   - `host/requestLlmCall` outside an active request returns `-32006`; `host/readBlob` for an unrelated hash returns `-32003`.
3. **Redacted data test (`D-12`)**: A `redacted` payload reaches a networked plugin only as successful redactor output and is blocked when no redactor is configured or it returns an error or timeout; a `judge` call under `D-10a` receives it unredacted.
4. **Run & cleaned-trace isolation test (`F-32`, `D-10a`)**: While a mock runner executes, zero run events are emitted; `event/run.completed` arrives only after process exit and never exposes raw `trace`, `stderr`, or `loaded_list`.
5. **Candidate-only fix test (`F-33`, `N-11`)**: Accepting a `formatter` or `linter` `candidateFix` creates a new `prompt_version` with `parent_id` pointing to the original version while leaving the original blob untouched; suspicious shell/exfiltration directives trigger security warnings.
6. **Install Guard, integrity & `storage` consent tests (`F-49`, `D-10b`, `D-17`)**: Path traversal / `sh -c` entrypoints are rejected at install; post-install file tampering triggers `-32008` and quarantine; revoked plugin refuses spawn; `storage/push` on a snapshot containing `local-only` projects blocks without `D-10b` consent and confirmed recovery code.

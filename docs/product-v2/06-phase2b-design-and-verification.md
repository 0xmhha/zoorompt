# zoorompt Phase 2B — Detailed Design & Verification Specification

> **Status**: Frozen Engineering Baseline (`Phase 2B`)  
> **Governing Decisions**: `D-01`–`D-26` (`docs/specs/00-decisions.md`)  
> **Companion Specs**: [`03-usecases-and-feature-spec.md`](03-usecases-and-feature-spec.md) · [`04-technical-design.md`](04-technical-design.md) · [`05-verification-plan.md`](05-verification-plan.md)  
> **Features Covered**: **`F-51`** (Structural Placement & Positional Impact Debugger) · **`F-52`** (Google Drive Encrypted Storage Plugin via Host-Brokered OAuth) · **`F-53`** (Strict `default: OFF` Opt-In Feedback & Contribution Gate) · **`F-54`** (CoffeeWithMe Creator Sponsorship & Enterprise Hide Config) · **`F-57`** (AI Client Academy Hub: Anthropic · OpenAI · Google Core Tracks)

---

## 1. Phase 2B Scope, Invariants & Approved Decisions

Phase 2B delivers five cohesive capabilities on top of the Phase 2A Pluggable Theme (`F-50`) and Cognitive UX baseline while preserving 100% of `zoorompt`'s architectural and security invariants:

| Feature ID | Capability | Governing Decisions & Non-Negotiables | Phase 2B Deliverable Summary |
|---|---|---|---|
| **`F-51`** | **Structural Placement & Positional Impact Debugger** | `N-04`, `N-05`, `D-18`, `D-20` | Deterministic EN/KR prompt block AST, 4-position zero-lexical-drift permutation generator (`top`, `middle`, `bottom`, `inline`), N-arm sensitivity sweeps, `PlacementImpactReport` heatmap, and Timeline `PlacementDebuggerPanel.tsx` |
| **`F-52`** | **Google Drive Encrypted Storage Plugin** | `D-10b`, `D-10e`, `D-23`, `N-07`, `N-08`, `N-12` | Host-brokered reverse-RPC `host/storageDriveRequest` (`internal/backup/drive_broker.go` + `internal/plugins/drive_broker.go`), mandatory `AgeHeaderPrefix` check, outbound-only Keychain OAuth injection (`drive.file`, `TLS >= 1.2`, redirects refused), and 13th catalog plugin `examples/plugins/storage-gdrive/` (`network.allowed: false`) |
| **`F-53`** | **Opt-In Feedback & Contribution Gate** | `D-10c`, `D-10f`, `D-12`, `D-24`, `D-25`, `N-01`, `N-02`, `N-08`, `INF-15` | Strict `default: OFF` gate (`<DataDir>/privacy_config.json`), Row 25 `DestContribution` egress policy, `local-only` unconditional block, fail-closed `redacted` redaction, byte-exact JSON preview + SHA-256 consent binding, and append-only `contribution_receipts` |
| **`F-54`** | **CoffeeWithMe Creator Sponsorship** | `N-01`, `N-03`, `N-10`, `D-25` | Zero-tracker external `https://` sponsorship links (`coffeewithme.io`, `github.com/sponsors`, zero query params/fragments), optional manifest `funding` field, and `hideSponsorshipLinks` enterprise toggle |
| **`F-57`** | **AI Client Academy Hub** | `D-15`, `F-16`, `INF-14`, `N-03`, `N-04`, `N-05`, `N-10`, `N-12` | Curated **Anthropic**, **OpenAI**, and **Google** official tracks (3 modules per provider with `F-16` `sourceUrl` & citation SHA-256), `$0` keyless deterministic grading + live isolated `slot-k` runner execution, append-only `academy_progress`, and Tutorials `AcademyHubPanel.tsx` |

### 1.1 Non-Negotiable Invariants Enforced Across All Phase 2B Modules

1. **Pure-Go Single Binary (`N-06`, `D-03`, `D-21`)**: `CGO_ENABLED=0`; zero CGo dependencies; Vite SPA bundle synced identically between `web/dist` and `internal/webui/dist`.
2. **Strictly Append-Only Persistence (`N-04`, `D-18`)**: Zero SQL `UPDATE` or `DELETE` statements anywhere in `internal/` or `migrations/`. Mutable local preferences (`privacy_config.json`, `theme_config.json`) use atomic `0600` files (`osx.WriteFileAtomic0600`) under `<DataDir>/`.
3. **Single Egress Gate (`N-01`, `N-02`, `D-10a`–`D-10f`, `D-12`)**: Every network-bound transfer passes through `internal/egress.Gate.Prepare`, enforces effective `data_class` (`D-10f` `max(...)`), runs `INF-15` live secret detection, and records a machine-local `audit` entry.
4. **Zero Secret or Raw Data Leakage (`N-07`, `N-08`)**: Keychain credentials never enter plugin processes, SQLite, logs, or error messages. Every test uses `t.TempDir()`; repository fixtures under `testdata/` are strictly hand-made and anonymized.
5. **Strict Nonce CSP & Loopback Isolation (`N-03`, `N-10`, `F-32`)**: `127.0.0.1:0` bind, `Sec-Fetch-Site: same-origin` enforcement, zero `'unsafe-inline'`, zero third-party embeds, and acyclic package boundaries (`internal/plugins` never imports `internal/runners`).

### 1.2 Phase 2B System Architecture

```mermaid
flowchart LR
  subgraph UI["Embedded React 19 SPA (Strict Nonce CSP N-10)"]
    TL["Timeline View: PlacementDebuggerPanel.tsx (F-51)"]
    TUT["Tutorials View: AcademyHubPanel.tsx (F-57)"]
    SET4["Settings Tab 4: Privacy, Preview Modal & Sponsorship (F-53, F-54)"]
    PLG["Plugins Catalog & Inspector: storage-gdrive #13 (F-52, F-54)"]
  end

  subgraph CORE["Trusted Pure-Go Host (127.0.0.1:0, CGO_ENABLED=0)"]
    API["HTTP/WS Handlers (handlers_placement, handlers_contribution, handlers_academy)"]
    DIFF["Placement AST & Variant Engine (internal/diff/placement.go)"]
    ENG["Isolated Slot Runner & Grader (internal/engine + internal/grade)"]
    ACAD["Academy Curriculum & Grader (internal/tutorial/academy.go)"]
    DBROK["Host Drive Broker (internal/backup/drive_broker.go + internal/plugins/drive_broker.go)"]
    GATE["27-Row Egress Gate (internal/egress/policy.go + INF-15 + D-12)"]
    DB["Append-Only SQLite (43 Tables, 43 BEFORE UPDATE Triggers) + privacy_config.json (0600)"]
    KC["OS Keychain (internal/secrets: GoogleDriveToken)"]
  end

  subgraph SUBPROC["Zero-Network Stdio JSON-RPC 2.0 Plugin"]
    GDPLUG["examples/plugins/storage-gdrive (ext: storage, network.allowed: false)"]
  end

  subgraph EXT["External Endpoints (TLS >= 1.2, Redirects Refused)"]
    GAPI["Google Drive API v3 (googleapis.com, drive.file scope)"]
    CLOUD["zoorompt-cloud-private (Row 25 Opt-In Ingest; Rows 26-27 Reserved)"]
    BROWSER["OS External Browser (F-54 CoffeeWithMe & F-57 Official Docs Links)"]
  end

  TL <--> API
  TUT <--> API
  SET4 <--> API
  PLG <--> API

  API --> DIFF
  DIFF --> ENG
  API --> ACAD
  ACAD --> ENG
  API --> DB
  API --> GATE

  API --> DBROK
  DBROK <-->|"storage/* & host/storageDriveRequest"| GDPLUG
  DBROK --> KC
  DBROK --> GATE
  GATE -->|"Row 16: age ciphertext + Bearer injected outbound"| GAPI
  GATE -->|"Row 25: default OFF + SHA-256 consent + INF-15"| CLOUD
  SET4 -.->|"Passive OS Browser Link (noopener)"| BROWSER
  TUT -.->|"Passive OS Browser Link (noopener)"| BROWSER
```

---

## 2. Append-Only Schema Migration (`004_phase2b_extensions.sql`)

### 2.1 Schema Totals & Lockstep Parity Contract

Baseline migrations (`001_initial.sql`, `002_rule_evidence.sql`, `003_rls_policies.sql`) define **40 tables** (39 cloud-synced RLS tables + 1 machine-local `audit` table). Phase 2B adds a 1:1 mirrored migration pair:

- `migrations/sqlite/004_phase2b_extensions.sql`
- `migrations/postgres/004_phase2b_extensions.sql`

| Schema Metric | Pre-Phase 2B (`001`–`003`) | Added in `004_phase2b_extensions.sql` | Phase 2B Total | Enforced By |
|---|---:|---:|---:|---|
| **Total Tables** (SQLite == Postgres) | 40 | +3 (`placement_sweeps`, `academy_progress`, `contribution_receipts`) | **43** | `internal/store/migrations_parity_test.go` |
| **Synced Cloud Tables** (excl. `audit`) | 39 | +3 | **42** | `internal/sync/schema.go`, `internal/sync/rls.go` |
| **`BEFORE UPDATE` Abort Triggers** | 40 | +3 (`trg_no_update_<tbl>`) | **43** | `migrations_parity_test.go`, `.github/workflows/ci.yml` |
| **Postgres RLS-Enabled Tables** | 39 | +3 (`ENABLE ROW LEVEL SECURITY`) | **42** | `internal/sync/rls.go`, `migrations_parity_test.go` |
| **Postgres Append-Only RLS Policies** | 39 pairs (`SELECT` + `INSERT`) | +3 pairs (`FOR SELECT` + `FOR INSERT`; zero `UPDATE`/`DELETE`/`ALL`) | **42** | `internal/sync/rls.go`, `migrations_parity_test.go` |

`internal/sync/rls.go`, `internal/sync/schema.go`, `internal/store/migrations_parity_test.go`, and `.github/workflows/ci.yml` MUST be updated in lockstep so both offline parity unit tests and live Postgres CI verification enforce the exact 43 / 42 counts.

### 2.2 SQLite DDL (`migrations/sqlite/004_phase2b_extensions.sql`)

```sql
-- 004_phase2b_extensions.sql
-- Phase 2B strictly append-only tables for F-51, F-53, and F-57 (N-04, D-18).
-- Zero UPDATE statements. Zero DELETE statements.

CREATE TABLE IF NOT EXISTS placement_sweeps (
    id                 TEXT PRIMARY KEY,
    sweep_group_id     TEXT NOT NULL,
    project_id         TEXT NOT NULL REFERENCES project(id),
    base_version_id    TEXT NOT NULL REFERENCES prompt_version(id),
    target_block_id    TEXT NOT NULL,
    target_role        TEXT NOT NULL,
    arms_json          TEXT NOT NULL,
    status             TEXT NOT NULL CHECK (status IN ('created', 'running', 'completed', 'cancelled', 'failed')),
    sensitivity_score  REAL,
    litm_delta         REAL,
    recommended_pos    TEXT,
    report_json        TEXT,
    created_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS academy_progress (
    id                 TEXT PRIMARY KEY,
    provider_track     TEXT NOT NULL CHECK (provider_track IN ('anthropic', 'openai', 'google')),
    module_id          TEXT NOT NULL,
    step_id            TEXT NOT NULL,
    event_kind         TEXT NOT NULL CHECK (event_kind IN ('started', 'checked_pass', 'checked_fail', 'completed')),
    eval_mode          TEXT NOT NULL CHECK (eval_mode IN ('deterministic', 'live_runner')),
    run_id             TEXT REFERENCES run(id),
    score              REAL NOT NULL,
    feedback_summary   TEXT NOT NULL,
    evidence_hash      TEXT NOT NULL,
    created_at         TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS contribution_receipts (
    id                   TEXT PRIMARY KEY,
    contribution_kind    TEXT NOT NULL CHECK (contribution_kind IN ('feedback', 'experiment', 'placement_sweep', 'rule_evidence')),
    source_id            TEXT NOT NULL,
    data_class           TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted')),
    redactor_version     TEXT,
    payload_sha256       TEXT NOT NULL,
    payload_bytes        INTEGER NOT NULL CHECK (payload_bytes > 0),
    consent_confirmed_at TEXT NOT NULL,
    destination          TEXT NOT NULL CHECK (destination IN ('contribution', 'attestation')),
    submission_status    TEXT NOT NULL CHECK (submission_status IN ('queued_local', 'submitted')),
    remote_receipt_id    TEXT,
    created_at           TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_placement_sweeps_project
    ON placement_sweeps(project_id, sweep_group_id, created_at);

CREATE INDEX IF NOT EXISTS idx_academy_progress_track
    ON academy_progress(provider_track, module_id, step_id, created_at);

CREATE INDEX IF NOT EXISTS idx_contribution_receipts_source
    ON contribution_receipts(contribution_kind, source_id, created_at);

-- Mandatory N-04 / D-18 BEFORE UPDATE immutability triggers (brings total to 43)
CREATE TRIGGER IF NOT EXISTS trg_no_update_placement_sweeps
BEFORE UPDATE ON placement_sweeps
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;

CREATE TRIGGER IF NOT EXISTS trg_no_update_academy_progress
BEFORE UPDATE ON academy_progress
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;

CREATE TRIGGER IF NOT EXISTS trg_no_update_contribution_receipts
BEFORE UPDATE ON contribution_receipts
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;
```

> **Append-Only State Transition Note (`placement_sweeps`)**: Because `UPDATE` is forbidden (`N-04`), lifecycle transitions (`created` → `running` → `completed` / `failed` / `cancelled`) append a new immutable row sharing `sweep_group_id` with a fresh monotonic ULID `id`. Read queries materialize the latest state per `sweep_group_id` via `ORDER BY id DESC LIMIT 1` (identical to `experiment_event` and `claim_event`).

### 2.3 Postgres Mirrored DDL & RLS (`migrations/postgres/004_phase2b_extensions.sql`)

Mirrors every column name, nullability rule, `CHECK` constraint (`DOUBLE PRECISION` for `REAL`, `INTEGER` for `INTEGER`, `TEXT` for `TEXT`), and index 1:1 with SQLite, then attaches Postgres immutability triggers and append-only RLS policies:

```sql
-- Immutability triggers reusing raise_append_only_abort() from 001_initial.sql (43 total)
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'placement_sweeps',
        'academy_progress',
        'contribution_receipts'
    ]
    LOOP
        IF NOT EXISTS (
            SELECT 1 FROM pg_trigger WHERE tgname = 'trg_no_update_' || tbl
        ) THEN
            EXECUTE format(
                'CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION raise_append_only_abort()',
                'trg_no_update_' || tbl,
                tbl
            );
        END IF;
    END LOOP;
END $$;

-- Strictly append-only RLS policies (42 total synced RLS tables; zero UPDATE/DELETE/ALL policies)
ALTER TABLE placement_sweeps ENABLE ROW LEVEL SECURITY;
ALTER TABLE academy_progress ENABLE ROW LEVEL SECURITY;
ALTER TABLE contribution_receipts ENABLE ROW LEVEL SECURITY;

CREATE POLICY rls_select_placement_sweeps ON placement_sweeps FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY rls_insert_placement_sweeps ON placement_sweeps FOR INSERT TO CURRENT_USER WITH CHECK (true);

CREATE POLICY rls_select_academy_progress ON academy_progress FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY rls_insert_academy_progress ON academy_progress FOR INSERT TO CURRENT_USER WITH CHECK (true);

CREATE POLICY rls_select_contribution_receipts ON contribution_receipts FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY rls_insert_contribution_receipts ON contribution_receipts FOR INSERT TO CURRENT_USER WITH CHECK (true);
```

---

## 3. Egress Gate Policy Table Extensions (`internal/egress/policy.go`, Rows 25–27)

`internal/egress/policy.go` extends the v1 24-row truth table to **27 rows**. Every new row defaults to **`OFF`** and fails closed prior to network I/O.

### 3.1 New Destinations, Purposes, Request Fields & Error Codes

```go
const (
	DestContribution  DestinationKind = "contribution"   // Row 25 (F-53)
	DestCommunityFeed DestinationKind = "community_feed" // Row 26 (F-55 hook, default OFF)
	DestAttestation   DestinationKind = "attestation"    // Row 27 (F-56 hook, default OFF)
)

const (
	PurposeContribute Purpose = "contribute"
	PurposeFetchFeed  Purpose = "fetch_feed"
	PurposeAttest     Purpose = "attest"
)

const (
	CodeContributionDisabled            = "CONTRIBUTION_DISABLED"
	CodeCommunityFeedDisabled           = "COMMUNITY_FEED_DISABLED"
	CodeAttestationDisabled             = "ATTESTATION_DISABLED"
	CodePlaintextForbiddenInAttestation = "PLAINTEXT_FORBIDDEN_IN_ATTESTATION"
	CodeConsentPayloadHashMismatch      = "CONSENT_PAYLOAD_HASH_MISMATCH"
)
```

Additional `egress.Request` fields evaluated by `Gate.Prepare`:
- `ContributionOptInEnabled bool` (loaded from `<DataDir>/privacy_config.json`, default `false`)
- `CommunityFeedOptInEnabled bool` (default `false`)
- `AttestationOptInEnabled bool` (default `false`)
- `PreviewPayloadSHA256 string` and `ConsentPayloadSHA256 string` (both 64-hex SHA-256; must be non-empty and byte-equal to `sha256(outboundBytes)` for Row 25)
- `AttestationHashOnlyVerified bool` (must be `true` with zero free-text fields for Row 27)

### 3.2 Truth Table Specification (Rows 25–27)

| Row | `DestinationKind` | `Purpose` | Default Gate | `shareable` | `redacted` (`D-12`) | `local-only` (`D-10a`–`D-10f`) | Mandatory Pre-Flight Checks |
|---:|---|---|---|---|---|---|---|
| **25** | `DestContribution` | `PurposeContribute` | **`OFF`** (`DENY` `CodeContributionDisabled` if `!ContributionOptInEnabled`) | `ALLOW_CONSENT` | `REDACT_OR_FAIL_CLOSED` (`-32007` if redactor missing/fails) + `ALLOW_CONSENT` | **`DENY`** (`CodeEgressDenied`, unconditional) | 1. `OfflineMode == false`<br/>2. `D-10f` effective `data_class != local-only`<br/>3. `D-12` redaction on `redacted`<br/>4. `egress.ScanSecrets` (`INF-15`) == clean<br/>5. `AuthorConfirmedConsent == true` **AND** `ConsentPayloadSHA256 == sha256(finalPayload)` |
| **26** | `DestCommunityFeed` | `PurposeFetchFeed` | **`OFF`** (`DENY` `CodeCommunityFeedDisabled` if `!CommunityFeedOptInEnabled`) | `ALLOW_CONSENT` | `ALLOW_CONSENT` *(read-only GET, 0 user payload bytes)* | `ALLOW_CONSENT` *(read-only GET, 0 user payload bytes)* | 1. `OfflineMode == false`<br/>2. Outbound body length == `0`; allow-listed query keys only (`ZeroPIIVerified`)<br/>3. `TLS >= 1.2`, HTTP redirects refused |
| **27** | `DestAttestation` | `PurposeAttest` | **`OFF`** (`DENY` `CodeAttestationDisabled` if `!AttestationOptInEnabled`) | `ALLOW_CONSENT` | `ALLOW_CONSENT` *(32-byte commitment hashes only)* | **`DENY`** (`CodeEgressDenied`, unconditional) | 1. `OfflineMode == false`<br/>2. `D-10f` effective `data_class != local-only`<br/>3. `AttestationHashOnlyVerified == true` (else `CodePlaintextForbiddenInAttestation`)<br/>4. `AuthorConfirmedConsent == true` |

---

## 4. Module-Level Low-Level Design (LLD) & API Contracts

### 4.1 `F-51`: Structural Placement & Positional Impact Debugger

#### A. Go Domain Model (`internal/diff/placement.go`)

1. **Deterministic Block AST (`AnalyzePromptBlocks`)**:
   - Parses single- or multi-file Markdown / `SKILL.md` manifests (preserving YAML frontmatter boundaries) into an ordered `PromptAST`:
     - `PromptBlock`: `{ BlockID, File, Index, BlockKind, Role, RoleConfidence, StartLine, EndLine, TokenEstimate, StartOffsetRatio, EndOffsetRatio, Zone, NormHash, Text }`.
     - `BlockRole`: `"header_role" | "constraints" | "examples" | "context" | "output_contract" | "safety_rules" | "unclassified"` classified via deterministic bilingual EN/KR structural & modal-keyword rules (`MUST`, `NEVER`, `CRITICAL`, `반드시`, `절대`, `금지`, XML `<constraints>`/`<examples>` tags, JSON schema fences).
     - `Zone`: `"primacy"` (`StartOffsetRatio < 0.20`), `"middle"` (`0.20 <= StartOffsetRatio < 0.80`), `"recency"` (`StartOffsetRatio >= 0.80`).
2. **Permutation Generator & Zero-Lexical-Drift Invariant (`GeneratePlacementVariants`)**:
   - Relocates target `blockId` across up to 4 canonical slots:
     - `top`: immediately after frontmatter and `header_role` block(s).
     - `middle`: at the block boundary closest to cumulative token ratio `0.50`.
     - `bottom`: final block in the file.
     - `inline`: immediately adjacent to its semantically coupled block (`constraints` ↔ `output_contract`, `safety_rules` ↔ `context`, `examples` ↔ `output_contract`).
   - **Hard Invariant**: Before returning any candidate variant $V_{\text{pos}}$, `GeneratePlacementVariants` runs `ComputeChangeUnits(baseText, variantText)` and verifies:
     $$\text{count}(\text{add}) = 0 \;\land\; \text{count}(\text{remove}) = 0 \;\land\; \text{count}(\text{modify}) = 0$$
     Only `reorder` (and optional blank-line `format` normalization) may appear; any lexical mutation aborts fail-closed (`ErrPlacementLexicalDrift`).
3. **Impact Aggregation (`ComputePlacementImpactReport`)**:
   - Aggregates per-arm pass rates, Wilson 95% confidence intervals (`ciLow`, `ciHigh`), mean latency/tokens, and per-grader decile adherence cells (`heatmapCells`):
     - `positionSensitivityScore = max(passRate) - min(passRate)` (`>= 0.20` flags `"position_sensitive"`).
     - `lostInTheMiddleDelta = ((passRate_top + passRate_bottom) / 2.0) - passRate_middle`.
     - `recommendedPosition`: highest `passRate` arm (ties broken by narrower CI, then higher cache-friendly prefix stability: `bottom` > `inline` > `middle` > `top` for dynamic blocks; `top` for static rules).

#### B. Golden Fixtures (`testdata/fixtures/placement/`)

- `testdata/fixtures/placement/en_multi_section_prompt.md` — anonymized English multi-section agent prompt with known `header_role`, `context`, `constraints`, `examples`, and `output_contract` offsets.
- `testdata/fixtures/placement/ko_en_bilingual_skill.md` — anonymized Korean/English `SKILL.md` with YAML frontmatter and bilingual constraint clauses.

#### C. REST API (`internal/api/handlers_placement.go`) & UI (`PlacementDebuggerPanel.tsx`)

| Method & Path | Purpose | Key Request / Response Contract |
|---|---|---|
| `POST /api/projects/{projectId}/placement/analyze-blocks` | `$0` local AST analysis | Req: `{ "versionId": string, "file"?: string }` → Res: `PromptASTDTO` (`blocks[]`, `totalTokens`) |
| `POST /api/projects/{projectId}/placement/preview-variants` | `$0` variant preview + diff verification + `N-05` cost estimate | Req: `{ "versionId": string, "targetBlockId": string, "positions"?: string[], "caseIds": string[], "runsPerCase": number, "environmentId": string }` → Res: `{ "variants": PlacementVariantPreviewDTO[], "zeroLexicalDriftVerified": true, "estimatedCostUsd": number, "estimatedTokens": number }` |
| `POST /api/projects/{projectId}/placement/sweeps` | Create content-addressed arm versions & execute sweep (`N-05` cap required) | Req: `{ "versionId": string, "targetBlockId": string, "targetRole"?: string, "positions": string[], "caseIds": string[], "runsPerCase": number, "environmentId": string, "graders": GraderSpecDTO[], "maxCostUsd": number }` → Res: `PlacementSweepSummaryDTO` |
| `GET /api/projects/{projectId}/placement/sweeps` | List materialized sweeps for project | Res: `{ "sweeps": PlacementSweepSummaryDTO[] }` (latest row per `sweep_group_id`) |
| `GET /api/placement/sweeps/{sweepId}` | Fetch full `PlacementImpactReport` | Res: `PlacementImpactReportDTO` (`arms[]`, `positionSensitivityScore`, `lostInTheMiddleDelta`, `recommendedPosition`, `heatmapCells[]`) |

- **UI Surface**: `web/src/components/PlacementDebuggerPanel.tsx` mounted in **Timeline (`⌘3`)** alongside Synced Diff (`F-14`). Authors select any `PromptBlock` pill, preview the zero-drift `reorder` variants and `N-05` cost ceiling, run or inspect a sweep, view the decile × grader adherence heatmap, and click any arm to jump into its Synced Diff and Decision Timeline.

---

### 4.2 `F-52`: Google Drive Encrypted Storage Plugin via Host-Brokered OAuth (`D-23`)

#### A. Host-Brokered Reverse-RPC Architecture (`internal/backup/drive_broker.go` + `internal/plugins/drive_broker.go`)

`examples/plugins/storage-gdrive/` runs as an isolated stdio JSON-RPC 2.0 subprocess with **`permissions.network.allowed: false`**. All Google Drive HTTPS communication and Keychain OAuth token handling occur strictly inside the trusted Go host via reverse-RPC `host/storageDriveRequest`.

```mermaid
sequenceDiagram
  autonumber
  participant UI as Web UI (Settings / Plugins)
  participant Host as Go Host (plugins + backup/drive_broker)
  participant Gate as Egress Gate (Row 16 + D-10b)
  participant KC as OS Keychain (internal/secrets)
  participant Plug as storage-gdrive Plugin (network: false)
  participant Drive as Google Drive v3 (TLS >= 1.2)

  UI->>Host: Trigger Encrypted Drive Push / List / Pull
  Host->>Host: Create tar.zst + filippo.io/age encrypt (for push)
  Host->>Gate: Verify AgeHeaderPrefix + Row 16 + D-10b Consent
  Gate-->>Host: Prepared & Audited
  Host->>Plug: JSON-RPC storage/push {archivePath, sha256, metadata}
  Note over Host,Plug: Active storage/* RPC context opened on session
  Plug->>Host: Reverse-RPC host/storageDriveRequest {action: "upload", fileName, archivePath, sha256}
  Host->>Host: Verify active storage/* context (else -32006) & canonical archivePath
  Host->>Host: Re-verify "age-encryption.org/v1\n" header on archivePath
  Host->>KC: Load GoogleDriveToken (client_id, refresh_token)
  KC-->>Host: Credentials in Go memory only
  Host->>Drive: HTTPS upload to googleapis.com/upload/drive/v3/files (Bearer injected outbound, Redirects Refused)
  Drive-->>Host: 200 OK {id, name, size, md5Checksum}
  Host-->>Plug: Sanitized DriveBrokerResult {fileId, name, size, createdTime} (0 token/header bytes)
  Note over Host,Plug: Active storage/* RPC context closed
  Plug-->>Host: storage/push result {remoteId: "gdrive://[fileId]", bytesWritten}
  Host->>Host: Append machine-local audit row
```

#### B. Hard Security Enforcement Rules

1. **Active `storage/*` Context Gate (`-32006`)**: `internal/plugins/drive_broker.go` tracks an atomic per-invocation capability token valid **only** while the host is actively awaiting `storage/push`, `storage/pull`, `storage/list`, or `storage/delete` on an approved `ExtStorage` plugin. Calling `host/storageDriveRequest` outside an active `storage/*` call—or from any non-`storage` plugin—returns JSON-RPC error `-32006` (`ErrPermissionDenied`) and appends a `security.alert` audit entry.
2. **Closed Action Enum (No Arbitrary URL Passthrough)**: The plugin NEVER passes arbitrary URLs or HTTP headers. `host/storageDriveRequest` accepts only structured operations:
   - `"list"`: lists zoorompt encrypted snapshots (`appProperties has { key='zooromptEncrypted' and value='age-v1' }`, `spaces=drive`).
   - `"upload"`: streams the host-staged `archivePath` after verifying `archivePath` equals the exact host-authorized path for the active `storage/push` call and starts with `AgeHeaderPrefix` (`"age-encryption.org/v1\n"`, else `ErrNotEncryptedArchive`).
   - `"download"`: downloads ciphertext for `fileId` (`^[A-Za-z0-9_-]{10,128}$`) into a host-managed quarantine temp file, verifies `AgeHeaderPrefix` and expected SHA-256 before returning local ciphertext metadata.
   - `"delete"`: deletes a zoorompt-created `fileId` (`drive.file` scope).
3. **Outbound Transport Hardening (`internal/backup/drive_broker.go`)**:
   - Allow-listed hosts strictly pinned to `https://www.googleapis.com/drive/v3/` and `https://www.googleapis.com/upload/drive/v3/` (and `https://oauth2.googleapis.com/token` for refresh; overridable in tests only via unexported loopback TLS test hook requiring `https://`).
   - `tls.Config{MinVersion: tls.VersionTLS12}`; `http.Client.CheckRedirect` unconditionally returns `ErrDriveRedirectRefused`.
   - `Authorization: Bearer <access_token>` injected on the outbound `*http.Request` only; response headers are stripped before returning sanitized JSON metadata to the plugin.
4. **Restore Quarantine & Tar-Slip Defense (`N-07`, `N-12`)**: Restoring a pulled archive verifies destination is outside any Git repository (`N-07`), decrypts with the local `age` identity, and rejects `..` traversal, absolute paths, and symlinks/hardlinks before writing any byte.

#### C. Reference Catalog Plugin (`examples/plugins/storage-gdrive/`)

- Added as the **13th built-in catalog plugin** (`internal/plugins/catalog.go` / `examples/plugins/storage-gdrive/`):
  - `zoorompt-plugin.json`: `id: "com.zoorompt.storage.gdrive"`, `extensionPoints: ["storage"]`, `permissions.network.allowed: false`, `permissions.llmCalls.allowed: false`, optional `funding` metadata (`F-54`).
  - Pure Python 3 stdlib entrypoint (`main.py`, zero third-party pip deps, no shell wrapper) implementing `plugin/handshake`, `storage/push`, `storage/pull`, `storage/list`, and `storage/delete` via `host/storageDriveRequest`.

---

### 4.3 `F-53` & `F-54`: Opt-In Feedback/Contribution Gate & CoffeeWithMe Sponsorship

#### A. Atomic Local Privacy Config (`<DataDir>/privacy_config.json`, mode `0600`)

Persisted via `osx.WriteFileAtomic0600` (zero SQLite `UPDATE`s, `N-04`):

```json
{
  "optInContributionEnabled": false,
  "communityFeedEnabled": false,
  "hideSponsorshipLinks": false,
  "updatedAt": "2026-12-29T00:00:00Z"
}
```

When `<DataDir>/privacy_config.json` does not exist on a fresh installation, all three booleans deterministically default to **`false`**.

#### B. Anonymization, Preview & Consent Pipeline (`internal/api/handlers_contribution.go`)

1. **Supported `contributionKind`s**:
   - `"feedback"`: `{ category: "bug"|"ux"|"feature"|"academy", message: string, includeEnvSummary: bool }` (available regardless of active project, scrubbed of OS usernames/home paths and scanned by `INF-15`).
   - `"experiment"` | `"placement_sweep"` | `"rule_evidence"`: references `sourceId`; resolves effective `data_class` via `D-10f` across the project and every cited version/case/run:
     - If effective `data_class == "local-only"` → immediately returns **`403 EGRESS_DENIED`** (`0` bytes previewed or transmitted).
     - If effective `data_class == "redacted"` → invokes `HostRedactorAdapter` (`D-12`); if no healthy `redactor` plugin is active or redaction fails → returns **`403 REDACTION_FAILED`** (`-32007`).
     - Strips raw filesystem paths, usernames, and raw ULIDs (salted one-way SHA-256 pseudonyms), then runs `egress.ScanSecrets` (`INF-15`) across the serialized canonical JSON bytes → any match returns **`403 SECRET_DETECTED`** without echoing secret material.
2. **Byte-Exact Preview & SHA-256 Binding**:
   - `POST /api/contributions/preview` returns `{ canonicalJson: string, payloadSha256: string, byteLength: number, effectiveDataClass: "shareable"|"redacted", redactorApplied: boolean }`.
   - `POST /api/contributions/submit` requires `optInContributionEnabled == true`, `authorConfirmedConsent == true`, and `consentPayloadSha256` matching the exact SHA-256 of the re-constructed canonical JSON (`403 CONSENT_REQUIRED` / `CodeConsentPayloadHashMismatch` on any 1-byte discrepancy), passes `egress.Gate.Prepare` (Row 25), records an append-only row in `contribution_receipts` (`submission_status = "queued_local"` when no cloud endpoint is configured, or `"submitted"` when an HTTPS ingestion endpoint responds `2xx`), and appends a machine-local `audit` entry.

#### C. `F-54` CoffeeWithMe Sponsorship Sanitizer & Enterprise Hide Config

- **URL Validator (`ValidateFundingSpec`)**:
  - Allowed `provider`: `"coffeewithme"` | `"github_sponsors"`.
  - Allowed `url`: parsed via `net/url`; scheme MUST be `"https"`; host MUST match `coffeewithme.io` (or `www.coffeewithme.io`) for `"coffeewithme"` or `github.com` with path `^/sponsors/[A-Za-z0-9-]+$` for `"github_sponsors"`; `RawQuery == ""` (rejects `?utm_*`, `?ref=`, tracking params), `Fragment == ""`, `User == nil`.
- **Enterprise & CSP Guarantees**:
  - When `hideSponsorshipLinks == true` in `privacy_config.json`, all sponsorship cards/links across Settings, Plugin Inspector, and Academy/Tutorials are completely suppressed in the UI.
  - Links render strictly as static `<a href={validatedUrl} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">` with **zero** remote `<img>`, `<script>`, `<iframe>`, or background `fetch`.

#### D. REST Endpoints (`internal/api/handlers_contribution.go`)

| Method & Path | Purpose | Key Contract & Failure Codes |
|---|---|---|
| `GET /api/privacy/config` | Read `<DataDir>/privacy_config.json` | Returns `PrivacyConfigDTO` (all `false` by default) |
| `PUT /api/privacy/config` | Atomically write `<DataDir>/privacy_config.json` (`0600`) | Validates booleans, enforces `Sec-Fetch-Site: same-origin`, logs `audit` (`privacy.config_updated`) |
| `POST /api/contributions/preview` | Build sanitized/redacted envelope & compute SHA-256 | `403 EGRESS_DENIED` (`local-only`), `403 REDACTION_FAILED`, `403 SECRET_DETECTED` |
| `POST /api/contributions/submit` | Verify opt-in + SHA-256 consent + Row 25 gate + append receipt | `403 CONTRIBUTION_DISABLED` (default OFF), `403 CONSENT_REQUIRED` (hash mismatch), returns `ContributionReceiptDTO` |
| `GET /api/contributions/receipts` | List append-only local `contribution_receipts` | Ordered `created_at DESC, id DESC` |

---

### 4.4 `F-57`: AI Client Academy Hub (Anthropic · OpenAI · Google Core Tracks)

#### A. Multi-Vendor Curated Curriculum (`internal/tutorial/academy.go`)

Ships **3 official vendor-aligned tracks** (`anthropic`, `openai`, `google`) with **3 modules per provider** (9 built-in modules total), available 100% offline from first boot (`INF-14`):

| Track (`providerTrack`) | Module 1 | Module 2 | Module 3 | Official `F-16` Citation Domain |
|---|---|---|---|---|
| **`anthropic`** | `anth-m1-role-clarity`: Direct System Framing & Role Precision | `anth-m2-xml-multishot`: XML Structuring (`<context>`, `<instructions>`, `<examples>`) | `anth-m3-tool-skill-hygiene`: Effort Calibration & `SKILL.md` Progressive Disclosure | `https://docs.anthropic.com/...` |
| **`openai`** | `oai-m1-instruction-hierarchy`: `developer` vs `user` vs Untrusted Tool Outputs | `oai-m2-reasoning-goal-specs`: Concise Reasoning Goal Specs vs Step-by-Step Prompts | `oai-m3-strict-structured-outputs`: Strict JSON Schema & Refusal Contracts | `https://platform.openai.com/docs/...` |
| **`google`** | `goog-m1-system-formatting`: Gemini System Instructions & Output Constraints | `goog-m2-long-context-placement`: Long-Context Grounding & Query-at-End Placement (`F-51` bridge) | `goog-m3-grounded-agent-skills`: Few-Shot Calibration & Multi-Step Verification Skills | `https://ai.google.dev/gemini-api/docs/...` |

Every module carries verified `F-16` citation provenance (`sourceUrl`, `title`, `fetchedAt`, short fair-use `quote`, and 64-hex `citationSha256`) plus one or more interactive verification steps (`starterPrompt`, `instructionsMarkdown`, deterministic structural assertions, and optional live runner test case + `maxCostUsd` cap).

#### B. Dual-Mode Verification & Append-Only Progress

- **`evalMode = "deterministic"` (`$0.00` Keyless Default, `INF-14`)**: Grades candidate prompt text in pure Go against the step's deterministic structural & safety rules (required sections/tags, token ceiling, absence of hedging/injection vulnerabilities, schema contract completeness) in `< 10 ms` with zero API keys configured.
- **`evalMode = "live_runner"` (Optional Live Execution)**: Executes the candidate prompt inside an isolated `slot-k` workspace (`run_kind = "tutorial"`, excluded from A/B verdicts per `D-15`) using the specified `environmentId` after verifying `N-05` `maxCostUsd`, grading the resulting output & trace, and linking `run_id`.
- Every check appends an immutable event (`started`, `checked_pass`, `checked_fail`, `completed`) to `academy_progress` with `evidence_hash = sha256(moduleId || stepId || candidatePrompt || score)` (`0` SQL `UPDATE`s).

#### C. REST Endpoints & UI (`AcademyHubPanel.tsx`)

| Method & Path | Purpose | Key Contract |
|---|---|---|
| `GET /api/academy/tracks` | Return all 3 vendor tracks, modules, `F-16` citations, and materialized completion state from `academy_progress` | Res: `{ "tracks": AcademyTrackDTO[] }` |
| `POST /api/academy/modules/{moduleId}/steps/{stepId}/check` | Run `$0` deterministic check or live isolated tutorial run and append `academy_progress` event(s) | Req: `{ "candidatePrompt": string, "evalMode": "deterministic"\|"live_runner", "environmentId"?: string, "maxCostUsd"?: number }` → Res: `AcademyStepCheckResultDTO` |

- **UI Surface**: `web/src/components/AcademyHubPanel.tsx` integrated into **Tutorials (`⌘6`)**, providing a 3-provider track switcher (`Anthropic` · `OpenAI` · `Google`), sanitized Markdown lesson reader, clickable `F-16` citation badges (`rel="noopener noreferrer"`), interactive prompt editor with `$0 Keyless Check` and `Live Runner Check`, and progress badges backed by `academy_progress`.

---

## 5. Parallel Multi-Agent File-Ownership & Conflict-Free Execution Map

To guarantee **zero merge conflicts** and acyclic compilation across parallel sibling subagents, Phase 2B implementation is partitioned into **5 strictly disjoint waves**:

```mermaid
flowchart LR
  W1["Wave 1 (Foundation)\nAgent-DB: 004_phase2b_extensions.sql + store + sync\nAgent-Egress: internal/egress Rows 25-27"] --> W2A["Wave 2A (F-51 Backend)\ninternal/diff/placement.go\n+ testdata/fixtures/placement/*"]
  W1 --> W2B["Wave 2B (F-52 Backend)\ndrive_broker.go (backup + plugins)\n+ examples/plugins/storage-gdrive/*"]
  W1 --> W2C["Wave 2C (F-57 Backend)\ninternal/tutorial/academy.go"]
  W2A --> W3["Wave 3 (API & Wire Contract)\nAgent-API: internal/api/handlers_*\n+ api/schema/contract.json + web/src/api/schemas.ts"]
  W2B --> W3
  W2C --> W3
  W3 --> W4A["Wave 4A (Frontend F-51 & F-57)\nPlacementDebuggerPanel.tsx\n+ AcademyHubPanel.tsx"]
  W3 --> W4B["Wave 4B (Frontend F-53 & F-54)\nSettings Tab 4 Preview Modal\n+ Sponsorship Hide Chrome"]
  W4A --> W5["Wave 5 (Integration, Embed Sync & Live Chrome E2E)\nweb/dist -> internal/webui/dist + CI-01..CI-08"]
  W4B --> W5
```

| Wave | Agent Slot | Strictly Owned Files (Exclusive Write Lock) | Exported Contract Consumed Downstream |
|---|---|---|---|
| **Wave 1A** | `agent-schema-store` | `migrations/sqlite/004_phase2b_extensions.sql`, `migrations/postgres/004_phase2b_extensions.sql`, `internal/store/phase2b.go`, `internal/store/migrations_parity_test.go`, `internal/sync/rls.go`, `internal/sync/schema.go`, `.github/workflows/ci.yml` | 43-table store methods (`InsertPlacementSweep`, `ListPlacementSweeps`, `InsertAcademyProgress`, `ListAcademyProgress`, `InsertContributionReceipt`, `ListContributionReceipts`) |
| **Wave 1B** | `agent-egress-policy` | `internal/egress/policy.go`, `internal/egress/policy_test.go` | `DestContribution` (Row 25), `DestCommunityFeed` (Row 26), `DestAttestation` (Row 27), `CodeContributionDisabled`, `CodeConsentPayloadHashMismatch` |
| **Wave 2A** | `agent-f51-placement` | `internal/diff/placement.go`, `internal/diff/placement_test.go`, `testdata/fixtures/placement/en_multi_section_prompt.md`, `testdata/fixtures/placement/ko_en_bilingual_skill.md` | `PromptBlock`, `PromptAST`, `AnalyzePromptBlocks`, `GeneratePlacementVariants`, `ComputePlacementImpactReport` |
| **Wave 2B** | `agent-f52-gdrive` | `internal/backup/drive_broker.go`, `internal/backup/drive_broker_test.go`, `internal/plugins/drive_broker.go`, `internal/plugins/drive_broker_test.go`, `internal/plugins/catalog.go`, `internal/plugins/host.go`, `examples/plugins/storage-gdrive/zoorompt-plugin.json`, `examples/plugins/storage-gdrive/main.py` | `host/storageDriveRequest` reverse-RPC handler, `DriveBroker`, 13th catalog entry `com.zoorompt.storage.gdrive` |
| **Wave 2C** | `agent-f57-academy` | `internal/tutorial/academy.go`, `internal/tutorial/academy_test.go` | `ListAcademyTracks`, `EvaluateAcademyStep`, `ValidateFundingSpec` |
| **Wave 3** | `agent-api-contracts` | `internal/api/handlers_placement.go`, `internal/api/handlers_placement_test.go`, `internal/api/handlers_contribution.go`, `internal/api/handlers_contribution_test.go`, `internal/api/handlers_academy.go`, `internal/api/handlers_academy_test.go`, `internal/api/server.go`, `internal/api/dto_phase2b.go`, `internal/api/contract_test.go`, `api/schema/contract.json`, `api/schema/fixtures/phase2b_*.json`, `web/src/api/schemas.ts`, `web/src/api/client.ts` | All Phase 2B REST endpoints + Go↔JSON Schema↔Zod `.strict()` validated DTOs |
| **Wave 4A** | `agent-ui-science-academy` | `web/src/components/PlacementDebuggerPanel.tsx`, `web/src/components/AcademyHubPanel.tsx`, `web/src/views/TimelineView.tsx`, `web/src/views/TutorialsView.tsx` | Interactive Placement Debugger in Timeline (`⌘3`) & 3-Vendor Academy Hub in Tutorials (`⌘6`) |
| **Wave 4B** | `agent-ui-privacy-sponsor` | `web/src/views/SettingsView.tsx`, `web/src/components/ContributionPreviewModal.tsx`, `web/src/views/PluginsView.tsx` | Settings Tab 4 byte-exact preview modal, receipt ledger, CoffeeWithMe links & `hideSponsorshipLinks` reactive hide |
| **Wave 5** | `agent-verify-e2e` | `internal/webui/dist/*` (synced from `web/dist`), `docs/history/*` | Full `CI-01`–`CI-08` verification sign-off + Headless Chrome E2E (`1440x900`) |

*(File intersection across parallel agents within every wave = `∅`.)*

---

## 6. Phase 2B Verification & Security Red-Team Matrix

All tests MUST use `t.TempDir()` (`N-07`) and synthetic test tokens clearly marked non-secret (`N-08`). Phase 2B cannot close until all six verification suites below pass 100%.

### 6.1 Migration Parity & Immutability Suite (`004_phase2b_extensions.sql`)

| Test ID | Target | Assertion |
|---|---|---|
| **P2B-DB-01** | `TestSQLiteAndPostgresMigrationParity` | Exact **43 SQLite tables** == **43 Postgres tables**; 1:1 column names, types, and `NOT NULL` parity across `placement_sweeps`, `academy_progress`, and `contribution_receipts` |
| **P2B-DB-02** | `BEFORE UPDATE` Trigger Count & Runtime Abort | Exact **43 `trg_no_update_*` triggers**; executing `UPDATE placement_sweeps ...`, `UPDATE academy_progress ...`, and `UPDATE contribution_receipts ...` each fails with `append-only table: UPDATE forbidden (N-04, D-18)` |
| **P2B-DB-03** | Postgres RLS Synced Table Parity | Exact **42 RLS-enabled tables** (`43 - audit`) in `migrations/postgres/` == `internal/sync/rls.go` == `internal/sync/schema.go`; strictly `FOR SELECT` + `FOR INSERT` policies (`0` `FOR UPDATE`/`DELETE`/`ALL`) |
| **P2B-DB-04** | `local-only` Receipt Schema Guard | Attempting `INSERT INTO contribution_receipts (..., data_class) VALUES (..., 'local-only')` fails SQLite/Postgres `CHECK` constraint |

### 6.2 `F-51` Placement AST, Zero-Lexical-Drift & Sensitivity Suite

| Test ID | Target | Assertion |
|---|---|---|
| **P2B-F51-01** | Golden EN & KO/EN Fixtures | `AnalyzePromptBlocks` on `en_multi_section_prompt.md` and `ko_en_bilingual_skill.md` deterministically produces expected `blockId`s, `BlockRole`s, `StartOffsetRatio`/`EndOffsetRatio`, and `Zone`s (`primacy`, `middle`, `recency`) |
| **P2B-F51-02** | Zero-Lexical-Drift Invariant | `GeneratePlacementVariants` produces `top`, `middle`, `bottom`, and `inline` manifests where `ComputeChangeUnits(base, variant)` reports `add == 0`, `remove == 0`, `modify == 0` |
| **P2B-F51-03** | Synthetic Lost-in-the-Middle Sweep | Mock position-aware runner (`top = 0.95`, `middle = 0.40`, `bottom = 0.90`, `inline = 0.85`) yields `positionSensitivityScore == 0.55` (±0.001), `lostInTheMiddleDelta == 0.525` (±0.001), `recommendedPosition == "top"`, populated `heatmapCells`, and append-only `placement_sweeps` rows (`0` SQL `UPDATE`s) |
| **P2B-F51-04** | `N-05` Sweep Cost Cap Gate | `POST /api/projects/{id}/placement/sweeps` rejects requests exceeding `maxCostUsd` prior to spawning any arm |

### 6.3 `F-52` Google Drive Host-Broker Red-Team Suite (`D-23`, `N-08`)

| Test ID | Adversarial Vector / Scenario | Expected Fail-Closed Outcome |
|---|---|---|
| **P2B-F52-01** | End-to-End Encrypted Push, List, Pull & Dry-Run Restore via `httptest.NewTLSServer` | `examples/plugins/storage-gdrive` completes full round-trip; `0` bytes of synthetic Keychain `refresh_token` / `access_token` appear in plugin `env`, `argv`, `stdin`/`stdout` JSON-RPC frames, `stderr`, temp files, or `audit` rows |
| **P2B-F52-02** | Unencrypted Archive Upload Attempt | Calling `host/storageDriveRequest` (`action: "upload"`) on a file lacking `"age-encryption.org/v1\n"` fails closed (`ErrNotEncryptedArchive`), transmits `0` bytes to mock Drive, and logs `audit` |
| **P2B-F52-03** | Out-of-Band Reverse-RPC (`-32006`) | Plugin invoking `host/storageDriveRequest` during `plugin/handshake` or outside an active `storage/*` request (or from a non-`storage` plugin) is rejected with JSON-RPC `-32006` and `security.alert` |
| **P2B-F52-04** | Plaintext HTTP & `302` Redirect Injection | `http://` broker target fails with `ErrDriveInsecureEndpoint`; mock TLS server returning `302 Location: https://evil.example/steal` fails with `ErrDriveRedirectRefused` (Authorization header never forwarded) |
| **P2B-F52-05** | Missing `D-10b` Consent / Tar-Slip Restore | Backup containing `local-only` data without `AuthorConfirmedConsent` returns `403 CONSENT_REQUIRED`; crafted encrypted archive with `../../escape` or symlink aborts restore cleanly (`N-12`) |

### 6.4 `F-53` & `F-54` `RT-11` Privacy, Egress & Sponsorship Red-Team Suite (`D-24`)

| Test ID | Adversarial Vector / Scenario | Expected Fail-Closed Outcome |
|---|---|---|
| **RT11-01** | Fresh Boot Default OFF | Missing `<DataDir>/privacy_config.json` resolves `optInContributionEnabled = false`; `POST /api/contributions/submit` and Row 25 return `403 CONTRIBUTION_DISABLED`; `0` background telemetry sockets opened |
| **RT11-02** | `local-only` & `D-10f` Elevated Block | Even with `optInContributionEnabled = true`, previewing or submitting a `local-only` project—or a `shareable` experiment referencing 1 `local-only` case—returns `403 EGRESS_DENIED` (`0` bytes sent) |
| **RT11-03** | `redacted` Fail-Closed Redactor (`D-12`) | Submitting a `redacted` item with no active redactor plugin (or crashing redactor) returns `403 REDACTION_FAILED` (`-32007`); raw text never previewed or sent |
| **RT11-04** | Bait-and-Switch SHA-256 Consent Mismatch | Previewing payload $P_1$ (`sha256_1`) then submitting modified payload $P_2$ with `consentPayloadSha256 = sha256_1` returns `403 CONSENT_REQUIRED` (`CodeConsentPayloadHashMismatch`) |
| **RT11-05** | `INF-15` Live Secret Injection | Feedback note or `shareable` artifact containing synthetic `sk-ant-api03-...` or `ghp_...` returns `403 SECRET_DETECTED`; response & `audit` row contain `0` secret characters |
| **RT11-06** | Append-Only Receipt Ledger | Valid opt-in submission appends 1 immutable row to `contribution_receipts` (`data_class IN ('shareable','redacted')`) + 1 `audit` row, retrievable via `GET /api/contributions/receipts` |
| **P2B-F54-01** | Sponsorship URL Sanitizer & Enterprise Hide | `ValidateFundingSpec` rejects `http://`, `javascript:`, `https://evil.example`, and `https://coffeewithme.io/user?utm_source=x`; `hideSponsorshipLinks = true` suppresses all sponsorship UI nodes |

### 6.5 `F-57` AI Client Academy Hub Suite

| Test ID | Target | Assertion |
|---|---|---|
| **P2B-F57-01** | Offline 3-Vendor Track & `F-16` Citation Integrity | `GET /api/academy/tracks` loads `anthropic` (3 modules), `openai` (3 modules), and `google` (3 modules) with `0` network access; every module has valid `https://` official `sourceUrl` and non-empty 64-hex `citationSha256` |
| **P2B-F57-02** | `$0` Keyless Deterministic Lab Grading (`INF-14`) | Submitting a flawed prompt returns `checked_fail` with actionable diagnostics; submitting a compliant structured prompt returns `checked_pass` / `completed` at `$0.00` cost with zero API keys configured |
| **P2B-F57-03** | Live Runner Isolation & Verdict Exclusion (`D-15`) | Running `evalMode = "live_runner"` against deterministic fake/mock runner executes with `run_kind = "tutorial"`, enforces `maxCostUsd`, links `run_id` in `academy_progress`, and never pollutes formal A/B experiment verdicts |

### 6.6 Live Headless Chrome E2E Matrix (`1440x900`, `CI-08`)

Executed against a real compiled `zoorompt serve` binary (`CGO_ENABLED=0`) using an isolated temporary `<DataDir>` outside the Git repository, authenticated via `#code`:

| E2E Audit ID | Interactive Browser Flow (`1440x900`) | Mandatory Pass Criteria |
|---|---|---|
| **E2E-2B-01** | **Timeline Placement Debugger (`F-51`)** | Open Timeline (`⌘3`) → `PlacementDebuggerPanel` → analyze prompt blocks → preview 4 zero-drift variants (`top`, `middle`, `bottom`, `inline`) → render sensitivity report & decile heatmap |
| **E2E-2B-02** | **13th Catalog Plugin `storage-gdrive` (`F-52`)** | Open Plugins (`⌘4`) → verify 13 catalog plugins including `storage-gdrive` (`network: false`) → run Layer-1 Install Guard scan (`Verdict: pass/warn`, `0` block findings) → approve & install |
| **E2E-2B-03** | **Settings Tab 4 Opt-In Preview & Enterprise Sponsorship Toggle (`F-53`, `F-54`)** | Open Settings (`⌘,`) → Tab 4 (`Privacy, Contribution & Audit`) → verify `optInContributionEnabled` is **OFF** by default → enable, open byte-exact JSON contribution preview modal, verify SHA-256 & consent checkbox → toggle `hideSponsorshipLinks` ON and verify CoffeeWithMe elements disappear immediately across Settings & Plugins |
| **E2E-2B-04** | **3-Vendor Academy Hub Keyless Lab (`F-57`)** | Open Tutorials (`⌘6`) → `AcademyHubPanel` → switch across **Anthropic**, **OpenAI**, and **Google** tracks → verify rendered Markdown & external `F-16` citation links (`rel="noopener noreferrer"`) → complete a `$0` keyless verification step and confirm persisted completion badge after page reload |
| **E2E-2B-05** | **Global Runtime, CSP, Layout & Hygiene Gate** | Across all flows above: `0` console errors, `0` uncaught `pageerror`s, `0` CSP `securitypolicyviolation` events, `0` HTTP `5xx` responses, `0 px` horizontal overflow (`scrollWidth <= innerWidth`), and `git status` clean of any `*.db`, `blobs/`, `runs/`, or `*_config.json` (`N-07`) |

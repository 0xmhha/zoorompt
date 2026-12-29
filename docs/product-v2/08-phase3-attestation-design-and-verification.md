# zoorompt Phase 3 — Cryptographic Proof-of-Execution Attestation Design & Verification Specification

> **Status**: Frozen Engineering Baseline (`Phase 3` · `F-56` · `D-26`)  
> **Governing Decisions**: `D-01`–`D-26` (`docs/specs/00-decisions.md`, specifically `D-24`, `D-25`, `D-26`)  
> **Companion Specs**: [`03-usecases-and-feature-spec.md`](03-usecases-and-feature-spec.md) · [`04-technical-design.md`](04-technical-design.md) · [`05-verification-plan.md`](05-verification-plan.md) · [`06-phase2b-design-and-verification.md`](06-phase2b-design-and-verification.md) · [`07-phase2c-design-and-verification.md`](07-phase2c-design-and-verification.md)  
> **Feature Covered**: **`F-56`** (Cryptographic Proof-of-Execution Attestation — Pure-Go `ExecutionReceiptV1` Commitments, Keychain-Backed Ed25519 Signing, RFC 6962 Domain-Separated Binary Merkle Proofs, Offline Transparency-Log / L2 Anchor Verification & Egress Row 27 Hash-Only Gate)

---

## 1. Phase 3 Scope, `D-26` Trust Principles & Architecture Overview

Phase 3 builds directly atop the Phase 2A (`F-50`), Phase 2B (`F-51`–`F-54`, `F-57`, `004_phase2b_extensions.sql`), and Phase 2C (`F-55`, `F-58`, `005_phase2c_arena_and_recs.sql`) 44-table baseline. It delivers **`F-56` Cryptographic Proof-of-Execution Attestation** per **`D-26`**, turning local experiments, placement sweeps, and Arena Level-Test runs into tamper-evident, offline-verifiable cryptographic commitments without compromising `zoorompt`'s local-first privacy moat (`N-01`, `N-02`), pure-Go binary purity (`N-06`), or strict CSP (`N-10`).

| `D-26` Stage | Capability | Architectural Realization in Phase 3 | Privacy & UX Boundary |
|---|---|---|---|
| **Stage 1 (`Phase 3 Core`)** | **Canonical `ExecutionReceiptV1` & Ed25519 Commitments** | Pure-Go `internal/attest` computes salted SHA-256 commitments (`saltedPromptCommitment` with a discarded 32-byte CSPRNG salt, `environmentHash`, `contextMerkleRoot`, `verdictHash`, `metricCommitment`), truncates timestamps to 15-minute UTC buckets, binds a single-use 32-hex `receiptNonce`, computes an RFC 6962 `leafHash` (`0x00` prefix), and signs with a non-synced OS Keychain Ed25519 key (`secrets.AttestationSigningKey`). | **Zero** raw prompts, replies, traces, file paths, or API keys in any receipt field. Works 100% offline (`INF-14`, `$0.00`). |
| **Stage 2 (`Phase 3A`)** | **Origin-Proof & Provenance Policy (`zkTLS` / Runner Isolation)** | Enforces strict host-derived `runnerKind` provenance (`deterministic_local`, `real_provider`, `loopback` allowed; `fake_runner` permanently barred from attestation per `RT-12`) and deterministic `environmentHash` + `contextMerkleRoot` commitments ready for provider/zkTLS transcript commitments without revealing API keys or prompt text. | **Zero** API-key exposure (`N-08`, `D-18`); `fake_runner` unconditionally rejected (`ErrFakeRunnerForbidden`). |
| **Stage 3 (`Phase 3B`)** | **RFC 6962 Merkle Batching & Server-Batched L2 / Transparency Anchoring** | Pure-Go RFC 6962 binary Merkle tree (`0x00` leaf prefix, `0x01` internal node prefix, odd-node promotion immune to CVE-2012-2459), compact `MerkleInclusionProof`, Row 27 hash-only submission to `zoorompt-cloud-private`, and offline verification (`VerifyAnchoredReceipt` / `VerifyFullAttestation`) against server-batched 32-byte Merkle roots (`AnchorCommitment`). | **Zero** browser wallets, **zero** gas/tokens, **zero** smart-contract SDKs, **zero** PII or prompt plaintext on-chain or off-device. |

### 1.1 Non-Negotiable `D-26` Security & Architectural Invariants

1. **Pure-Go Stdlib Cryptography (`N-06`, `D-03`, `D-26`)**: `CGO_ENABLED=0` across all platforms. `internal/attest` uses ONLY the Go standard library (`crypto/ed25519`, `crypto/sha256`, `crypto/rand`, `crypto/subtle`, `encoding/hex`, `encoding/json`) — zero CGo libraries, zero Web3/wallet JS dependencies, zero browser wallet extensions (`window.ethereum` never referenced), and zero gas or token mechanics.
2. **Zero Plaintext & Zero PII Off-Device (`N-01`, `N-02`, `D-10c`, `D-24`, `D-26`)**: Neither `ExecutionReceiptV1`, `MerkleInclusionProof`, nor `AnchorCommitment` ever carries prompt text, model completions, case inputs, user emails, or machine paths. Every digest field is a fixed-width lowercase hex SHA-256 commitment (`64` hex chars), and `saltedPromptCommitment` hashes `SHA256(random32ByteSalt || promptBytes)` where the 32-byte CSPRNG salt is immediately zeroed (`clear(salt)`) and discarded so dictionary/rainbow-table attacks against short prompts are mathematically infeasible.
3. **Non-Synced OS Keychain Signing Key Isolation (`N-08`, `D-08`)**: The Ed25519 32-byte private signing seed lives exclusively in the non-synced local OS login keychain under `secrets.AttestationSigningKey` (`"attestation_signing_key"`). Transient seed and `ed25519.PrivateKey` slices are explicitly cleared (`defer clear(...)`) after use and never touch SQLite, Postgres, `<DataDir>/*.json`, logs, audit rows, error strings, or HTTP responses.
4. **Strictly Append-Only Persistence (`N-04`, `D-18`)**: Zero SQL `UPDATE` or `DELETE` statements anywhere in `internal/` or `migrations/`. Receipt issuance, Merkle batch snapshots, and submission receipts record immutable rows in `attestation_receipts` (45th table) and `contribution_receipts`.
5. **Fail-Closed Row 27 Egress Gate (`internal/egress`, `D-24`, `RT-12`)**: Outbound attestation submission (`POST /api/attestation/submit` via `PrepareAttestationEgress`) routes exclusively through `egress.Gate.Prepare` on **Row 27 (`DestAttestation`, `PurposeAttest`)**, which defaults strictly to **`OFF`** (`ContributionOptInEnabled == false`), blocks `local-only` unconditionally, blocks `fake_runner` unconditionally, requires `VerifyHashOnlyAttestationPayload` (`AttestationHashOnlyVerified == true`), binds `ConsentPayloadSHA256`, runs `INF-15` secret scanning, and appends a machine-local `audit` entry.
6. **Strict Nonce CSP & Repository Hygiene (`N-03`, `N-07`, `N-10`)**: `AttestationPanel.tsx` and the 1-click Arena issuance control in `ArenaHubPanel.tsx` introduce **zero** inline `style=` attributes, **zero** external scripts/frames/connections, and **zero** test artifacts outside `t.TempDir()`.

### 1.2 Phase 3 End-to-End System Architecture

```mermaid
flowchart LR
  subgraph SPA["Embedded React 19 SPA (Strict Nonce CSP N-10, Zero Wallets, Zero style=)"]
    ARENA_BTN["ArenaHubPanel.tsx (⌘6 Tab 3)\n1-Click Ed25519 실행 영수증 발급"]
    SET_TAB4["SettingsSecurityView (⌘,) Tab 4\nAttestationPanel.tsx (Key, Merkle Proof & Verify)"]
  end

  subgraph HOST["Trusted Pure-Go Core (127.0.0.1:0, CGO_ENABLED=0, Go stdlib crypto only)"]
    API["Attestation REST Handlers\n(internal/api/handlers_attestation.go)"]
    ATTEST["Pure-Go Attestation Engine (internal/attest)\nExecutionReceiptV1 + RFC 6962 Merkle Tree + Offline Anchor Verifier"]
    KC["OS Login Keychain (internal/secrets)\nAttestationSigningKey = attestation_signing_key (N-08)"]
    GATE["27-Row Egress Gate (internal/egress)\nRow 27 DestAttestation + VerifyHashOnlyAttestationPayload"]
    STORE["Append-Only SQLite (45 Tables, 45 BEFORE UPDATE Triggers)\nattestation_receipts (receipt_nonce UNIQUE)"]
  end

  subgraph CLOUD["zoorompt-cloud-private (Optional Opt-In Control Plane, D-25)"]
    VERIFIER["Hash-Only Receipt Verifier & Anti-Replay Ledger\n(Ed25519 Verify + Nonce Dedup + Runner Policy)"]
    BATCHER["Server-Side RFC 6962 Batch Aggregator\n(Zero Client Wallets, Zero Gas/Tokens)"]
  end

  subgraph LOG["Public Transparency Log / L2 Anchor (Phase 3B)"]
    ROOT["32-Byte Batched Merkle Root Only\n(Zero Prompts, Zero Replies, Zero PII On-Chain)"]
  end

  ARENA_BTN <--> API
  SET_TAB4 <--> API

  API --> ATTEST
  API --> STORE
  ATTEST -->|"Sign in Host Memory & clear(priv)"| KC
  ATTEST --> GATE
  GATE -->|"Row 27: Default OFF + Hash-Only + Consent SHA-256"| VERIFIER
  VERIFIER --> BATCHER
  BATCHER -->|"32-Byte Root Anchor"| ROOT
  BATCHER -.->|"AnchorCommitment + MerkleInclusionProof"| ATTEST
```

---

## 2. Append-Only Schema Migration (`006_phase3_attestation.sql`)

### 2.1 Lockstep Schema Parity Totals (`44 -> 45` Tables)

Phase 2C (`005_phase2c_arena_and_recs.sql`) froze the database schema at **44 total tables** (43 cloud-synced Postgres RLS tables + 1 machine-local `audit` table). Phase 3 adds a 1:1 mirrored migration pair without modifying `001`–`005`:

- `migrations/sqlite/006_phase3_attestation.sql`
- `migrations/postgres/006_phase3_attestation.sql`

| Schema Metric | Phase 2C Baseline (`001`–`005`) | Added in `006_phase3_attestation.sql` | Phase 3 Total | Enforced By (Lockstep Update Required) |
|---|---:|---:|---:|---|
| **Total Tables** (SQLite == Postgres) | 44 | +1 (`attestation_receipts`) | **45** | `internal/store/migrations_parity_test.go`, `internal/backup/backup_test.go`, `.github/workflows/ci.yml` |
| **Synced Cloud Tables** (excl. `audit`) | 43 | +1 (`attestation_receipts`) | **44** | `internal/sync/rls.go` (`SyncedTables`), `internal/sync/schema.go` (`tableSchemas`) |
| **`BEFORE UPDATE` Abort Triggers** | 44 | +1 (`trg_no_update_attestation_receipts`) | **45** | `internal/store/migrations_parity_test.go`, `.github/workflows/ci.yml` |
| **Postgres RLS-Enabled Tables** | 43 | +1 (`ALTER TABLE attestation_receipts ENABLE ROW LEVEL SECURITY`) | **44** | `internal/sync/rls.go`, `internal/store/migrations_parity_test.go`, `.github/workflows/ci.yml` |
| **Postgres Append-Only RLS Policies** | 43 pairs (`SELECT` + `INSERT`) | +1 pair (`zoorompt_owner_select` + `zoorompt_owner_insert`; zero `UPDATE`/`DELETE`/`ALL`) | **44** | `internal/store/migrations_parity_test.go`, `migrations/postgres/006_phase3_attestation.sql` |

#### Mandatory Lockstep Parity Touchpoints
1. **`internal/sync/rls.go`**: Append `"attestation_receipts"` to `SyncedTables` in FK topological order (bringing `len(SyncedTables)` from `43` to **`44`**).
2. **`internal/sync/schema.go`**: Register `&tableSpec{Name: "attestation_receipts", ...}` with exact 23-column parity (bringing `len(tableSchemas)` from `43` to **`44`**).
3. **`internal/store/migrations_parity_test.go`**: Update `const wantTables = 45` and `const wantRLSTables = 44`, plus runtime `UPDATE attestation_receipts` abort assertion (`SQLITE_ABORT`).
4. **`internal/backup/backup_test.go`**: Update `len(summary1.Manifest.TableCounts)` assertion from `44` to **`45`**.
5. **`.github/workflows/ci.yml`**: Update `postgres-rls-parity` job assertions (`table_count -eq 45`, `rls_count -eq 44`, `trigger_count -eq 45`).

### 2.2 SQLite DDL (`migrations/sqlite/006_phase3_attestation.sql`)

`attestation_receipts` enforces four hard security invariants directly in SQL DDL:
1. `CHECK (data_class IN ('shareable', 'redacted'))`: `local-only` workloads can never be written into the synced attestation ledger (`D-10c`).
2. `CHECK (runner_kind IN ('deterministic_local', 'real_provider', 'loopback'))`: `fake_runner` is rejected at the schema boundary (`RT-12`).
3. `receipt_nonce TEXT NOT NULL UNIQUE`: 32-hex (128-bit) single-use cryptographic anti-replay lock preventing duplicate or replayed receipt insertion (`store.ErrDuplicateAttestationNonce`).
4. `trg_no_update_attestation_receipts`: aborts any SQL `UPDATE` attempt unconditionally (`N-04`, `D-18`).

```sql
-- zoorompt SQLite migration 006: Phase 3 append-only cryptographic execution attestation receipts (attestation_receipts).
-- Brings schema totals to 45 strictly append-only tables (44 cloud-synced + 1 machine-local audit).

CREATE TABLE IF NOT EXISTS attestation_receipts (
    id                         TEXT PRIMARY KEY,
    schema_version             TEXT NOT NULL DEFAULT 'execution_receipt_v1',
    source_kind                TEXT NOT NULL CHECK (source_kind IN ('experiment', 'challenge_attempt', 'placement_sweep')),
    source_id                  TEXT NOT NULL,
    data_class                 TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted')),
    runner_kind                TEXT NOT NULL CHECK (runner_kind IN ('deterministic_local', 'real_provider', 'loopback')),
    environment_hash           TEXT NOT NULL,
    salted_prompt_commitment   TEXT NOT NULL,
    context_merkle_root        TEXT NOT NULL,
    verdict_hash               TEXT NOT NULL,
    metric_commitment          TEXT NOT NULL,
    receipt_nonce              TEXT NOT NULL UNIQUE,
    timestamp_bucket           TEXT NOT NULL,
    leaf_hash                  TEXT NOT NULL,
    public_key_hex             TEXT NOT NULL,
    public_key_fingerprint     TEXT NOT NULL,
    signature_hex              TEXT NOT NULL,
    anchor_status              TEXT NOT NULL CHECK (anchor_status IN ('local_signed', 'merkle_batched', 'l2_anchored')),
    merkle_root                TEXT NOT NULL DEFAULT '',
    anchor_tx_hash             TEXT NOT NULL DEFAULT '',
    anchor_chain               TEXT NOT NULL DEFAULT '',
    receipt_json               TEXT NOT NULL,
    created_at                 TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_attestation_receipts_source ON attestation_receipts(source_kind, source_id, created_at);
CREATE INDEX IF NOT EXISTS idx_attestation_receipts_leaf   ON attestation_receipts(leaf_hash);

CREATE TRIGGER IF NOT EXISTS trg_no_update_attestation_receipts
BEFORE UPDATE ON attestation_receipts
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;
```

### 2.3 Postgres Mirrored DDL & RLS (`migrations/postgres/006_phase3_attestation.sql`)

Mirrors every column name, default value, `UNIQUE` anti-replay constraint, `CHECK` constraint, and index 1:1 with SQLite, attaching `zoorompt_forbid_update()` and strictly append-only RLS policies (`FOR SELECT` + `FOR INSERT` only):

```sql
-- zoorompt Postgres migration 006: Phase 3 append-only cryptographic execution attestation receipts (attestation_receipts).
-- Parity twin of migrations/sqlite/006_phase3_attestation.sql with RLS enabled and append-only owner policies
-- (45 total tables, 44 synced RLS tables excluding machine-local audit, 45 BEFORE UPDATE triggers).

CREATE TABLE IF NOT EXISTS attestation_receipts (
    id                         TEXT PRIMARY KEY,
    schema_version             TEXT NOT NULL DEFAULT 'execution_receipt_v1',
    source_kind                TEXT NOT NULL CHECK (source_kind IN ('experiment', 'challenge_attempt', 'placement_sweep')),
    source_id                  TEXT NOT NULL,
    data_class                 TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted')),
    runner_kind                TEXT NOT NULL CHECK (runner_kind IN ('deterministic_local', 'real_provider', 'loopback')),
    environment_hash           TEXT NOT NULL,
    salted_prompt_commitment   TEXT NOT NULL,
    context_merkle_root        TEXT NOT NULL,
    verdict_hash               TEXT NOT NULL,
    metric_commitment          TEXT NOT NULL,
    receipt_nonce              TEXT NOT NULL UNIQUE,
    timestamp_bucket           TEXT NOT NULL,
    leaf_hash                  TEXT NOT NULL,
    public_key_hex             TEXT NOT NULL,
    public_key_fingerprint     TEXT NOT NULL,
    signature_hex              TEXT NOT NULL,
    anchor_status              TEXT NOT NULL CHECK (anchor_status IN ('local_signed', 'merkle_batched', 'l2_anchored')),
    merkle_root                TEXT NOT NULL DEFAULT '',
    anchor_tx_hash             TEXT NOT NULL DEFAULT '',
    anchor_chain               TEXT NOT NULL DEFAULT '',
    receipt_json               TEXT NOT NULL,
    created_at                 TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_attestation_receipts_source ON attestation_receipts(source_kind, source_id, created_at);
CREATE INDEX IF NOT EXISTS idx_attestation_receipts_leaf   ON attestation_receipts(leaf_hash);

ALTER TABLE attestation_receipts ENABLE ROW LEVEL SECURITY;

-- Append-only BEFORE UPDATE trigger and explicit owner SELECT/INSERT RLS policies (N-04, D-18, F-27).
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['attestation_receipts']
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_select ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_select ON %I FOR SELECT TO CURRENT_USER USING (true)', tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_insert ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_insert ON %I FOR INSERT TO CURRENT_USER WITH CHECK (true)', tbl);
    END LOOP;
END $$;
```

---

## 3. Module-Level Low-Level Design (LLD)

### 3.1 Non-Synced OS Keychain Signing Slot (`internal/secrets` + `internal/attest`)

1. **Keychain Slot Constant (`internal/secrets/secrets.go`)**:
   ```go
   const (
       // ... existing 8 slots ...
       AttestationSigningKey Key = "attestation_signing_key"
   )
   ```
   `AttestationSigningKey` joins `secrets.AllKeys` (9 total allow-listed slots). `secrets.Store.Status` returns `map[Key]bool` only, so `GET /api/secrets/status` exposes only boolean presence (`"attestation_signing_key": true|false`) — never raw key material (`N-08`).
2. **Zero-Leak Key Provisioning & Signing (`LoadSigningIdentity` & `LoadOrCreateSigningKey`)**:
   - Stored format inside OS Keychain slot `"attestation_signing_key"`: 64-character lowercase hex encoding of the 32-byte Ed25519 private seed (`ed25519.SeedSize == 32`), generated via `crypto/rand.Read`.
   - `LoadSigningIdentity(ctx, sec)` checks `sec.Get(ctx, secrets.AttestationSigningKey)`. If `osx.ErrSecretNotFound`, it returns `SigningIdentity{Configured: false, Algorithm: "ed25519", KeychainSlot: "attestation_signing_key"}` without mutating state. If present, it derives the public key, zeroes `raw`, `seed`, and `priv` (`defer clear(...)`), and returns `SigningIdentity`:
     ```go
     type SigningIdentity struct {
         Configured           bool   `json:"configured"`
         Algorithm            string `json:"algorithm"`            // "ed25519"
         KeychainSlot         string `json:"keychainSlot"`         // "attestation_signing_key"
         PublicKeyHex         string `json:"publicKeyHex"`         // 64 lowercase hex chars (32 bytes)
         PublicKeyFingerprint string `json:"publicKeyFingerprint"` // 16 lowercase hex prefix of SHA256(pubKeyBytes)
     }
     ```
   - `LoadOrCreateSigningKey(ctx, sec)` serializes concurrent callers via `signingKeyMu`, auto-provisions and persists a fresh 32-byte seed on first receipt issuance, zeroes transient seed buffers, and signs strictly in-process inside `SignExecutionReceipt` (`defer clear(priv)`).

### 3.2 `ExecutionReceiptV1` Canonical Hash-Only Schema (`internal/attest`)

```go
const (
	SchemaVersionV1  = "execution_receipt_v1"
	AlgorithmEd25519 = "ed25519"
)

// ExecutionMetrics captures bounded, hash-committed numeric evaluation statistics (zero free-text strings).
type ExecutionMetrics struct {
	Score         float64 `json:"score"`         // [0, 100] normalized percentage / Arena scaled score
	PassRate      float64 `json:"passRate"`      // [0, 1]
	TokenCount    int     `json:"tokenCount"`    // >= 0
	RunsCompleted int     `json:"runsCompleted"` // >= 0
	CILow         float64 `json:"ciLow"`         // [0, 1], ciLow <= ciHigh
	CIHigh        float64 `json:"ciHigh"`        // [0, 1]
}

// ExecutionReceiptV1 is a self-contained, hash-only, Ed25519-signed proof-of-execution commitment.
type ExecutionReceiptV1 struct {
	SchemaVersion          string           `json:"schemaVersion"`          // "execution_receipt_v1"
	ReceiptID              string           `json:"receiptId"`              // "att_<32-hex>"
	SourceKind             string           `json:"sourceKind"`             // "experiment" | "challenge_attempt" | "placement_sweep"
	SourceID               string           `json:"sourceId"`               // bounded safe ASCII slug (<= 80 chars)
	DataClass              string           `json:"dataClass"`              // "shareable" | "redacted" (NEVER "local-only")
	RunnerKind             string           `json:"runnerKind"`             // "deterministic_local" | "real_provider" | "loopback" (NEVER "fake_runner")
	ModelFamily            string           `json:"modelFamily"`            // bounded safe ASCII slug (e.g. "claude-sonnet-4", "deterministic-local")
	SaltedPromptCommitment string           `json:"saltedPromptCommitment"` // 64-hex SHA256(discardedRandom32ByteSalt || promptBytes)
	EnvironmentHash        string           `json:"environmentHash"`        // 64-hex SHA256(environmentCanonical)
	ContextMerkleRoot      string           `json:"contextMerkleRoot"`      // 64-hex RFC 6962 Merkle root over context turn hashes
	VerdictHash            string           `json:"verdictHash"`            // 64-hex SHA256(verdictCanonical)
	MetricCommitment       string           `json:"metricCommitment"`       // 64-hex SHA256(canonical normalized ExecutionMetrics JSON)
	Metrics                ExecutionMetrics `json:"metrics"`                // bounded numeric aggregates
	ReceiptNonce           string           `json:"receiptNonce"`           // 32-hex (128-bit CSPRNG) single-use anti-replay nonce
	TimestampBucket        string           `json:"timestampBucket"`        // RFC3339 UTC truncated to 15-minute boundary
	LeafHash               string           `json:"leafHash"`               // 64-hex RFC 6962 leaf digest: SHA256(0x00 || canonicalReceiptBodyJSON)
	PublicKeyHex           string           `json:"publicKeyHex"`           // 64-hex Ed25519 public key (32 bytes)
	PublicKeyFingerprint   string           `json:"publicKeyFingerprint"`   // 16-hex SHA256(pubKey)[:8]
	SignatureHex           string           `json:"signatureHex"`           // 128-hex Ed25519 signature (64 bytes) over canonicalReceiptBodyJSON
}
```

#### Deterministic Commitment & Signature Construction Rules
1. **Irreversible `saltedPromptCommitment`**:
   Generates a single-use 32-byte CSPRNG `salt`, computes `SHA256(salt || PromptBytes)`, immediately wipes `clear(salt)` and discards it (never stored in the receipt or DB). Even a 3-word prompt cannot be brute-forced from an attested receipt.
2. **15-Minute `timestampBucket` Truncation**:
   `now.UTC().Truncate(15 * time.Minute).Format(time.RFC3339)` coarsens execution timestamps to canonical 15-minute UTC boundaries (e.g., `"2026-12-29T12:45:00Z"`), preventing microsecond timing correlation while bounding temporal freshness.
3. **Single-Use 32-Hex `receiptNonce`**:
   16 random bytes from `crypto/rand.Read` encoded as `32` lowercase hex characters (`^[0-9a-f]{32}$`), enforced as `UNIQUE` in `attestation_receipts` and checked against replay ledgers.
4. **Canonical Fixed-Order Struct Serialization (`canonicalReceiptBody`)**:
   Marshals a map-free, fixed-field Go struct (`canonicalReceiptBody`, normalizing `-0.0` floats and disallowing `NaN`/`Inf`) into deterministic UTF-8 JSON bytes `canonicalBodyBytes`, computes `LeafHash = HashMerkleLeaf(canonicalBodyBytes)` (`SHA256(0x00 || canonicalBodyBytes)`), and signs `ed25519.Sign(priv, canonicalBodyBytes)`.

### 3.3 RFC 6962 Domain-Separated Binary Merkle Tree & Offline Anchor Verification (`internal/attest`)

To prevent **Merkle second-preimage attacks** (where a 64-byte internal node preimage `left32 || right32` is presented as a leaf) and **duplicate-tail forgery (CVE-2012-2459)** on odd leaf counts, `internal/attest` implements **RFC 6962 domain separation with odd-node promotion**:

- **Leaf Hash (`0x00` prefix)**:
  `HashMerkleLeaf(data) = hex(SHA256(0x00 || data))`
- **Internal Node Hash (`0x01` prefix)**:
  `HashMerkleNode(left, right) = SHA256(0x01 || left || right)`
- **Odd-Node Promotion**:
  At any tree level with an odd node count, the trailing unpaired node is promoted directly to the next level (never duplicated and hashed with itself), and `VerifyMerkleInclusionProof` verifies the exact expected sibling direction vector `expectedSiblingDirections(leafIndex, treeSize)` so proof depth and left/right topology cannot be malleated.

```go
type MerkleInclusionProof struct {
	LeafHash      string   `json:"leafHash"`      // 64-hex leaf digest
	LeafIndex     int      `json:"leafIndex"`     // 0-based index [0, treeSize)
	TreeSize      int      `json:"treeSize"`      // N >= 1
	AuditPath     []string `json:"auditPath"`     // 64-hex sibling digests from leaf to root
	SiblingsRight []bool   `json:"siblingsRight"` // true when auditPath[i] is the right sibling
	MerkleRoot    string   `json:"merkleRoot"`    // 64-hex batch root
}

// AnchorCommitment records a server-batched 32-byte Merkle root anchored on a transparency log / L2 chain.
type AnchorCommitment struct {
	AnchorID    string `json:"anchorId"`
	ChainName   string `json:"chainName"`   // e.g. "transparency-log-v1" | "base-l2" | "local-merkle-batch"
	Network     string `json:"network"`
	MerkleRoot  string `json:"merkleRoot"`  // 64-hex 32-byte anchored root
	LeafCount   int    `json:"leafCount"`
	BlockNumber int64  `json:"blockNumber"`
	TxHash      string `json:"txHash"`
	AnchoredAt  string `json:"anchoredAt"`  // RFC3339 UTC
}
```

#### Pure-Go Offline Verification (`VerifyAnchoredReceipt` / `VerifyFullAttestation`)

`VerifyAnchoredReceipt` (and full diagnostic report generator `VerifyFullAttestation(receipt, proof, anchor, isNonceReplayed)`) executes **100% offline in pure Go** (`0` network or RPC calls):

1. **Hash-Only, Provenance & Secret-Free Check (`VerifyHashOnlyAttestationPayload`)**: Enforces `SchemaVersion == "execution_receipt_v1"`, `DataClass` $\in$ `{"shareable", "redacted"}` (`ErrLocalOnlyForbidden` on `"local-only"`), `RunnerKind` $\in$ `{"deterministic_local", "real_provider", "loopback"}` (`ErrFakeRunnerForbidden` on `"fake_runner"`), bounded ASCII slugs without HTML/script metacharacters, exact lowercase hex lengths (`64`/`32`/`16`/`128`), 15-minute UTC `TimestampBucket`, constant-time `MetricCommitment` match, and `egress.ScanSecrets` (`INF-15`).
2. **Canonical `LeafHash` & Ed25519 Signature (`VerifyExecutionReceipt`)**: Re-marshals `canonicalReceiptBody`, verifies `HashMerkleLeaf(canonicalBodyBytes) == receipt.LeafHash` in constant time, verifies `PublicKeyFingerprint` == `SHA256(pubKey)[:8]`, and checks `ed25519.Verify(pubKey, canonicalBodyBytes, sigBytes)`.
3. **Anti-Replay Nonce Check**: Invokes `isNonceReplayed(receipt.ReceiptNonce)` (backed by `(*store.Store).HasAttestationNonce`), failing with `ErrAttestationReplayDetected` (`ReplaySafe = false`) on replay.
4. **RFC 6962 Inclusion Proof (`VerifyMerkleInclusionProof`)**: Verifies `proof.LeafHash == receipt.LeafHash`, validates exact `expectedSiblingDirections(proof.LeafIndex, proof.TreeSize)`, walks `HashMerkleNode` (`0x01` prefix), and checks `subtle.ConstantTimeCompare(computedRoot, expectedRoot) == 1`.
5. **Anchored Root Binding**: Verifies `anchor.MerkleRoot == proof.MerkleRoot` in constant time and `anchor.LeafCount == proof.TreeSize` (`AnchorMatched = true`, else `ErrAnchorRootMismatch`).

```mermaid
sequenceDiagram
  autonumber
  participant Author as Author (Arena / Settings Tab 4)
  participant Host as Pure-Go Host (internal/attest)
  participant KC as OS Keychain (attestation_signing_key)
  participant Gate as Egress Gate Row 27 (internal/egress)
  participant Cloud as zoorompt-cloud-private Batcher (Phase 3B)

  Author->>Host: POST /api/attestation/receipts {sourceKind, sourceId}
  Host->>Host: Enforce dataClass in {shareable, redacted} & runnerKind != fake_runner
  Host->>Host: Generate discarded 32B prompt salt, 32-hex receiptNonce & 15m UTC timestampBucket
  Host->>Host: Compute saltedPromptCommitment, metricCommitment & RFC 6962 leafHash (0x00 prefix)
  Host->>KC: LoadOrCreateSigningKey(attestation_signing_key)
  Host->>Host: Ed25519 Sign canonicalBodyBytes & clear(priv)
  Host->>Host: AppendAttestationReceipt (receipt_nonce UNIQUE, 0 SQL UPDATEs)
  Host-->>Author: ExecutionReceiptV1 (64-hex commitments + Ed25519 signature)

  opt Explicit Author Opt-In Attestation Submission (Row 27 Default: OFF)
    Author->>Host: Inspect byte-exact hash-only JSON preview & confirm consent
    Author->>Host: POST /api/attestation/submit {receiptId, authorConfirmed: true}
    Host->>Host: PrepareAttestationEgress -> VerifyExecutionReceipt + VerifyHashOnlyAttestationPayload
    Host->>Gate: Gate.Prepare(DestAttestation, PurposeAttest, Row 27)
    Gate->>Gate: Enforce ContributionOptInEnabled, DataClass != local-only, ConsentPayloadSHA256 & INF-15
    Gate->>Cloud: HTTPS POST hash-only ExecutionReceiptV1 (TLS >= 1.2, no redirects)
    Cloud-->>Host: MerkleInclusionProof (0x01 internal nodes) + AnchorCommitment
    Host-->>Author: Offline-verified VerificationReport & immutable receipt audit
  end
```

### 3.4 Egress Gate Row 27 (`DestAttestation`, `PurposeAttest`) Enforcement Matrix

`PrepareAttestationEgress(ctx, gate, receipt, optInEnabled, authorConfirmed)` enforces complete defense-in-depth before any byte can pass `internal/egress.Gate.Prepare`:

| Row | Destination | Purpose | Default | `shareable` | `redacted` | `local-only` | Required Preconditions Enforced by `PrepareAttestationEgress` + `Gate.Prepare` |
|---:|---|---|---|---|---|---|---|
| **27** | `DestAttestation` (`attestation`) | `PurposeAttest` (`attest`) | **`OFF`** (`CodeContributionDisabled`) | `ALLOW_CONSENT` | `ALLOW_CONSENT` *(hash-only commitment contains 0 PII/prompt bytes)* | **`DENY`** (`CodeEgressDenied`) | `ContributionOptInEnabled == true` $\land$ `RunnerKind != "fake_runner"` $\land$ `VerifyHashOnlyAttestationPayload == nil` (`AttestationHashOnlyVerified == true`, else `CodePlaintextForbiddenInAttestation`) $\land$ `AuthorConfirmedConsent == true` (`CodeConsentRequired` if false) $\land$ `ConsentPayloadSHA256 == SHA256(payload)` $\land$ `INF-15 ScanSecrets == clean` $\land$ machine-local `audit` row appended |

---

## 4. REST API & Strict Wire Contracts (`D-20`)

All 6 Phase 3 endpoints enforce loopback session / bearer auth, `Sec-Fetch-Site: same-origin` on `POST` requests, Go `DisallowUnknownFields()`, JSON Schema 2020-12 (`api/schema/contract.json`), and TypeScript Zod `.strict()` (`web/src/api/schemas.ts`).

### 4.1 Phase 3 Attestation Endpoints (`internal/api/handlers_attestation.go`)

| Method & Path | Auth & CSRF | Request Body (`DisallowUnknownFields`) | Response DTO (`200 OK` / Error Codes) |
|---|---|---|---|
| `GET /api/attestation/key` | Session / Bearer | *(none; optional `?create=true` to provision Keychain slot on demand)* | `AttestationKeyStatusDTO`: `{ "configured": boolean, "algorithm": "ed25519", "keychainSlot": "attestation_signing_key", "publicKeyHex": string, "publicKeyFingerprint": string, "optInEnabled": boolean }` *(0 private key bytes ever returned, `N-08`)* |
| `POST /api/attestation/receipts` | Session + `Sec-Fetch-Site: same-origin` / Bearer | `IssueAttestationReceiptRequest`: `{ "sourceKind": "experiment"\|"challenge_attempt"\|"placement_sweep", "sourceId": string }` | `AttestationReceiptRecordDTO` (persisted via `AppendAttestationReceipt`): signed `ExecutionReceiptV1` + `id`, `anchorStatus` (`"local_signed"`), `createdAt` (`403 EGRESS_DENIED` on `local-only` or `D-10f` `local-only` lineage; `422 FAKE_RUNNER_DISQUALIFIED` on `fake_runner`; `404` if source missing) |
| `GET /api/attestation/receipts` | Session / Bearer | *(none; optional `?sourceKind=...&sourceId=...&limit=100`)* | `AttestationReceiptListDTO`: `{ "receipts": AttestationReceiptRecordDTO[] }` ordered `created_at DESC, id DESC` |
| `POST /api/attestation/merkle-batch` | Session + `Sec-Fetch-Site: same-origin` / Bearer | `BuildMerkleBatchRequest`: `{ "receiptIds"?: string[], "leafHashes"?: string[] }` (`1..1024` leaves) | `MerkleBatchResponseDTO`: `{ "merkleRoot": string, "leafCount": number, "computedAt": string, "proofs": MerkleInclusionProofDTO[], "anchor": AnchorCommitmentDTO }` *(computes RFC 6962 `0x00`/`0x01` Merkle tree & inclusion proofs `$0` offline)* |
| `POST /api/attestation/verify` | Session + `Sec-Fetch-Site: same-origin` / Bearer | `VerifyAttestationRequest`: `{ "receipt": ExecutionReceiptV1DTO, "proof"?: MerkleInclusionProofDTO, "anchor"?: AnchorCommitmentDTO, "checkReplay"?: boolean }` | `VerificationReportDTO`: `{ "valid": boolean, "signatureValid": boolean, "hashOnlyValid": boolean, "metricCommitmentValid": boolean, "leafHashValid": boolean, "merkleProofChecked": boolean, "merkleProofValid": boolean, "anchorMatched": boolean, "replaySafe": boolean, "publicKeyFingerprint": string, "leafHash": string, "error"?: string }` |
| `POST /api/attestation/submit` | Session + `Sec-Fetch-Site: same-origin` / Bearer | `SubmitAttestationRequest`: `{ "receiptId": string, "authorConfirmed": boolean, "consentPayloadSha256"?: string }` | `AttestationSubmitResponseDTO`: `{ "submitted": boolean, "receiptId": string, "leafHash": string, "payloadSha256": string, "merkleRoot": string, "proof": MerkleInclusionProofDTO, "anchor": AnchorCommitmentDTO, "contributionReceiptId": string, "auditSeq": number }` (`403 CONTRIBUTION_DISABLED` when Row 27 OFF; `403 CONSENT_REQUIRED` without explicit consent or mismatched SHA-256; `403 PLAINTEXT_FORBIDDEN_IN_ATTESTATION` on non-hash-only payload; `422 FAKE_RUNNER_DISQUALIFIED`) |

---

## 5. Frontend UX Integration (Strict Nonce CSP `N-10`, Zero Inline `style=`)

Every Phase 3 UI surface strictly adheres to `style-src 'self' 'nonce-...'` (`N-10`), semantic CSS classes in `web/src/styles/components.css`, pure SVG geometry attributes, **zero** inline `style={...}` attributes, and **zero** Web3 wallet / third-party scripts.

### 5.1 `AttestationPanel.tsx` in Settings (`⌘,`) Tab 4 (`Privacy, Contribution & Audit`)

Mounted inside **`web/src/views/SettingsSecurityView.tsx` (Tab 4)** alongside Row 25 & Row 26 privacy controls:

1. **Keychain Ed25519 Identity Card (`data-testid="attestation-key-card"`)**:
   - Displays `Ed25519 · OS Keychain (attestation_signing_key)` status badge, 16-hex `publicKeyFingerprint`, full 64-hex public key copy action, and explicit trust notice: **`Zero Wallets · Zero Gas · Zero Plaintext Off-Device (D-26)`**.
   - Provides a 1-click **Initialize / Inspect Public Key** button (`GET /api/attestation/key?create=true`).
2. **Signed Receipt Ledger & Local RFC 6962 Merkle Batch Builder**:
   - Lists issued `attestation_receipts` (`sourceKind`, `runnerKind`, `dataClass`, `timestampBucket`, `leafHash`, `publicKeyFingerprint`, `anchorStatus`).
   - Allows selecting `1..N` receipts and clicking **Build RFC 6962 Merkle Batch** (`POST /api/attestation/merkle-batch`), displaying the 32-byte `merkleRoot`, `leafCount`, and per-leaf `auditPath` steps (`0x00` leaf → `0x01` internal nodes).
3. **Offline Cryptographic Verifier (`data-testid="attestation-verify-panel"`)**:
   - Verifies any `ExecutionReceiptV1` + optional `MerkleInclusionProof` + `AnchorCommitment` offline via `POST /api/attestation/verify`, rendering individual green/red verification pills for `Hash-Only Schema`, `Ed25519 Signature`, `Metric Commitment`, `Leaf Hash`, `RFC 6962 Merkle Proof`, `Anchor Match`, and `Replay Safe`.
4. **Row 27 Opt-In Submission & Byte-Exact Hash-Only Preview Modal**:
   - Reflects Row 27 default `OFF` state when `optInContributionEnabled == false`.
   - Before submission, displays the exact JSON bytes of `ExecutionReceiptV1` and its SHA-256 digest (`consentPayloadSha256`) so the author can visually verify that **zero prompt text or model outputs** exist anywhere in the payload prior to clicking confirm (`POST /api/attestation/submit`).

### 5.2 1-Click `"Ed25519 실행 영수증 발급"` in `ArenaHubPanel.tsx` (`⌘6` Tab 3)

Extends `web/src/components/ArenaHubPanel.tsx` on official `challenge_attempts` rows and the submission verdict card:

1. **Eligibility & `fake_runner` Guard**:
   - On official Arena attempts where `runnerKind !== "fake_runner"` (`verifiedEligible === true`), renders a 1-click action button (`data-testid="arena-issue-attestation-btn"`): **`Ed25519 실행 영수증 발급`**.
   - On `fake_runner` practice attempts, disables receipt issuance with a clear `Practice Only (fake_runner disqualified · RT-12)` indicator.
2. **Instant Offline Issuance & Proof Badge**:
   - Clicking **`Ed25519 실행 영수증 발급`** calls `POST /api/attestation/receipts` with `{ sourceKind: "challenge_attempt", sourceId: attempt.id }`.
   - Renders an inline **`Ed25519 Verified Receipt`** badge (`data-testid="arena-attestation-verified-badge"`) showing `publicKeyFingerprint`, RFC 6962 `leafHash`, 15-minute `timestampBucket`, and a 1-click **Offline Verify / Copy Receipt JSON** button — executing in `< 50 ms` locally with zero network egress and zero browser wallet prompts.

---

## 6. Parallel Multi-Agent Zero-Conflict File-Ownership Matrix (Waves 1–5)

To guarantee **zero Git/file merge conflicts** across concurrent sibling agents, Phase 3 execution is partitioned into **5 strictly disjoint waves** (file intersection across parallel agents in every wave = `∅`):

```mermaid
flowchart LR
  W1["Wave 1 (Schema, Keychain Slot & 45-Table Parity)\nagent-p3-schema:\n006_phase3_attestation.sql + secrets.go\n+ dao_phase3 + rls/schema/backup/ci (45/44)"] --> W2["Wave 2 (Pure-Go Crypto & RFC 6962 Merkle Engine)\nagent-p3-crypto:\ninternal/attest/*.go\n+ internal/egress/policy_test.go"]
  W2 --> W3["Wave 3 (6 REST Endpoints & Go-Zod Wire Parity)\nagent-p3-api:\nhandlers_attestation.go + server.go\n+ contract.json + schemas.ts + client.ts"]
  W3 --> W4A["Wave 4A (Settings Tab 4 AttestationPanel)\nagent-p3-ui-settings:\nAttestationPanel.tsx + SettingsSecurityView.tsx\n+ styles/components.css"]
  W3 --> W4B["Wave 4B (Arena 1-Click Ed25519 Receipt Action)\nagent-p3-ui-arena:\nArenaHubPanel.tsx"]
  W4A --> W5["Wave 5 (Embed Sync, CI-01..08 & Chrome E2E)\nagent-p3-verify:\nweb/dist -> internal/webui/dist + E2E-P3-01..05"]
  W4B --> W5
```

| Wave | Agent Slot | Strictly Owned Files (Exclusive Write Lock) | Exported Symbols & Contracts Consumed Downstream |
|---|---|---|---|
| **Wave 1** | `agent-p3-schema` | `migrations/sqlite/006_phase3_attestation.sql`, `migrations/postgres/006_phase3_attestation.sql`, `internal/secrets/secrets.go`, `internal/secrets/secrets_test.go`, `internal/store/dao_phase3.go`, `internal/store/dao_phase3_test.go`, `internal/store/migrations_parity_test.go`, `internal/sync/rls.go`, `internal/sync/schema.go`, `internal/backup/backup_test.go`, `.github/workflows/ci.yml` | `secrets.AttestationSigningKey` (`"attestation_signing_key"`), `store.AttestationReceiptRecord`, `store.ErrDuplicateAttestationNonce`, `(*Store).AppendAttestationReceipt`, `(*Store).GetAttestationReceipt`, `(*Store).HasAttestationNonce`, `(*Store).ListAttestationReceipts`; **45-table / 44-RLS / 45-trigger** lockstep parity green |
| **Wave 2** | `agent-p3-crypto` | `internal/attest/attest.go`, `internal/attest/attest_test.go`, `internal/egress/policy_test.go` | `SchemaVersionV1`, `SigningIdentity`, `ExecutionMetrics`, `ReceiptInput`, `ExecutionReceiptV1`, `MerkleInclusionProof`, `MerkleBatch`, `AnchorCommitment`, `VerificationReport`, `LoadSigningIdentity`, `LoadOrCreateSigningKey`, `SignExecutionReceipt`, `SignExecutionReceiptWithKey`, `VerifyHashOnlyAttestationPayload`, `VerifyExecutionReceipt`, `BuildMerkleBatch`, `VerifyMerkleInclusionProof`, `VerifyFullAttestation`, `PrepareAttestationEgress` |
| **Wave 3** | `agent-p3-api` | `internal/api/handlers_attestation.go`, `internal/api/handlers_attestation_test.go`, `internal/api/server.go`, `internal/api/contract_test.go`, `api/schema/contract.json`, `api/schema/fixtures/phase3_attestation.json`, `web/src/api/schemas.ts`, `web/src/api/schemas.test.ts`, `web/src/api/client.ts` | All 6 `/api/attestation/*` endpoints (`key`, `receipts` GET/POST, `merkle-batch`, `verify`, `submit`), Row 27 Egress integration, Go `DisallowUnknownFields()` ↔ `contract.json` ↔ Zod `.strict()` golden parity |
| **Wave 4A** | `agent-p3-ui-settings` | `web/src/components/AttestationPanel.tsx`, `web/src/views/SettingsSecurityView.tsx`, `web/src/styles/components.css` | `AttestationPanel` mounted in Settings Tab 4 (Keychain Ed25519 identity card, RFC 6962 Merkle batch builder, offline proof verifier, Row 27 hash-only preview & consent submit modal) |
| **Wave 4B** | `agent-p3-ui-arena` | `web/src/components/ArenaHubPanel.tsx` | 1-click **`Ed25519 실행 영수증 발급`** action (`data-testid="arena-issue-attestation-btn"`), inline verified Ed25519 badge, `fake_runner` disabled guard, zero inline `style=` |
| **Wave 5** | `agent-p3-verify` | `internal/webui/dist/*` (synced from `web/dist`), `docs/history/*` | `CI-01`–`CI-08` 100% green + Live Headless Chrome `1440×900` E2E sign-off (`E2E-P3-01`–`E2E-P3-05`) |

---

## 7. Exhaustive Phase 3 Verification & `F-56` / `RT-12` Red-Team Matrix

Every Go test MUST isolate all SQLite databases, CAS blobs, `secrets.MemoryKeychain` instances, and `*_config.json` files inside `t.TempDir()` (`N-07`) and use ephemeral test-only Ed25519 seeds (`N-08`). Phase 3 cannot close until all three verification suites below pass 100%.

### 7.1 Append-Only Schema & 45-Table Lockstep Parity Matrix (`P3-DB-01`–`03`)

| Test ID | Target Suite | Exact Assertion |
|---|---|---|
| **P3-DB-01** | `TestSQLiteAndPostgresMigrationParity` (`internal/store/migrations_parity_test.go`) | Exact **45 SQLite tables** == **45 Postgres tables**; 1:1 23-column parity on `attestation_receipts`, `CHECK (data_class IN ('shareable','redacted'))`, `CHECK (runner_kind IN ('deterministic_local','real_provider','loopback'))`, `CHECK (anchor_status IN ('local_signed','merkle_batched','l2_anchored'))`, and `receipt_nonce TEXT NOT NULL UNIQUE` |
| **P3-DB-02** | Immutability Triggers & Anti-Replay Constraints (`N-04`, `D-18`) | Exact **45 `trg_no_update_*` triggers** in SQLite and Postgres; executing `UPDATE attestation_receipts SET signature_hex = '00' WHERE id = ...` aborts with `append-only table: UPDATE forbidden (N-04, D-18)`; duplicate `receipt_nonce` returns `store.ErrDuplicateAttestationNonce`; `data_class = 'local-only'` or `runner_kind = 'fake_runner'` fails SQLite `CHECK` constraints |
| **P3-DB-03** | Cloud RLS, Backup & CI Lockstep Parity | `len(sync.SyncedTables) == 44` == `len(sync.tableSchemas) == 44` == Postgres `ENABLE ROW LEVEL SECURITY` count (`45 - audit`); strictly **44 `FOR SELECT` + `FOR INSERT` RLS policy pairs** (`0` `UPDATE`/`DELETE`/`ALL`); `backup_test.go` verifies `len(Manifest.TableCounts) == 45`; `.github/workflows/ci.yml` verifies `45` / `44` / `45` on live Postgres 16 |

### 7.2 Pure-Go Cryptography, Merkle & Row 27 Egress Red-Team Matrix (`P3-CR-01`–`07`)

| Test ID | Adversarial Vector / Cryptographic Verification Scenario | Mandatory Fail-Closed / Deterministic Outcome |
|---|---|---|
| **P3-CR-01** | **Ed25519 Signature Verification & 1-Bit Flip Rejection** | Valid Keychain-signed `ExecutionReceiptV1` verifies cleanly offline; flipping **any single bit** in `saltedPromptCommitment`, `environmentHash`, `contextMerkleRoot`, `verdictHash`, `metrics.Score`, `metrics.PassRate`, `receiptNonce`, `timestampBucket`, `leafHash`, `signatureHex`, or substituting another Ed25519 `publicKeyHex` fails `VerifyExecutionReceipt` / `VerifyFullAttestation` deterministically (`ErrInvalidAttestationSignature` or `ErrInvalidAttestationPayload`) |
| **P3-CR-02** | **RFC 6962 Merkle Second-Preimage Defense & Offline Anchor Verification** | Verify `0x00` leaf prefix vs. `0x01` internal node prefix and odd-node promotion across `N = 1, 2, 3, 5, 7, 8, 31` leaves: attempting a second-preimage attack by submitting `left32 || right32` (64 bytes) as a fake leaf fails because `SHA256(0x00 || left || right) != SHA256(0x01 || left || right)`; duplicating an odd tail leaf (CVE-2012-2459) or tampering with `leafIndex`, `treeSize`, `siblingsRight`, `auditPath`, or `AnchorCommitment.MerkleRoot` fails `VerifyFullAttestation` offline |
| **P3-CR-03** | **Anti-Replay `receiptNonce` Rejection (`RT-12`)** | Replaying an observed 32-hex `receiptNonce` fails both `(*Store).AppendAttestationReceipt` (`ErrDuplicateAttestationNonce`) and `VerifyFullAttestation` with `isNonceReplayed` (`ErrAttestationReplayDetected`, `ReplaySafe == false`) |
| **P3-CR-04** | **`fake_runner` Disqualification (`RT-12`)** | Calling `SignExecutionReceipt` or `POST /api/attestation/receipts` on any experiment, placement sweep, or `challenge_attempt` with `runner_kind == "fake_runner"` fails closed with `ErrFakeRunnerForbidden` (**`422 FAKE_RUNNER_DISQUALIFIED`**) and writes `0` rows to `attestation_receipts` |
| **P3-CR-05** | **`local-only` Hard Block & `D-10f` Lineage Elevation (`N-01`, `D-10c`)** | Attempting receipt issuance or Row 27 egress for a `local-only` project—or a `shareable` experiment citing even 1 `local-only` case (`D-10f` `max(...) == local-only`)—fails closed with `ErrLocalOnlyForbidden` / **`403 EGRESS_DENIED`** (`CodeEgressDenied`), appends an `audit` denial, and emits `0` outbound bytes |
| **P3-CR-06** | **Row 27 Default `OFF` & `VerifyHashOnlyAttestationPayload` Plaintext Rejection** | (a) Fresh `<DataDir>` (`ContributionOptInEnabled == false`) denies `PrepareAttestationEgress` / `POST /api/attestation/submit` with **`403 CONTRIBUTION_DISABLED`** (`CodeContributionDisabled`); (b) non-hash-only payloads (`AttestationHashOnlyVerified == false`, free-text fields, non-64-hex digests, unaligned `timestampBucket`, or `INF-15` live secret patterns) fail closed with **`403 PLAINTEXT_FORBIDDEN_IN_ATTESTATION`** / `ErrPlaintextSecretDetected`; (c) missing consent or mismatched `ConsentPayloadSHA256` fails with **`403 CONSENT_REQUIRED`** |
| **P3-CR-07** | **Zero Private-Key Leakage (`N-08`)** | Store a known 32-byte test seed in `secrets.AttestationSigningKey`; exercise `LoadSigningIdentity`, `SignExecutionReceipt`, `GET /api/attestation/key`, `GET /api/secrets/status`, `POST /api/attestation/receipts`, `POST /api/attestation/merkle-batch`, `POST /api/attestation/submit`, `fmt.Sprintf("%#v", secretVal)`, SQLite dumps, and `audit` rows; assert the private seed and 64-byte Ed25519 private key hex appear **nowhere** (`0` matches across all responses, logs, and tables) |

### 7.3 Live Headless Chrome E2E & Visual Accessibility Matrix (`1440×900`, `CI-08`)

Executed against a real compiled `CGO_ENABLED=0` `zoorompt serve` binary with an isolated temporary `<DataDir>` outside the Git repository, authenticated via single-use `#code`, with live `console`, `pageerror`, and `securitypolicyviolation` listeners attached from initial page load:

| E2E Audit ID | Interactive Browser Flow (`1440×900`) | Mandatory Pass Criteria |
|---|---|---|
| **E2E-P3-01** | **Settings Tab 4 `AttestationPanel.tsx` & Keychain Ed25519 Identity** | Open Settings (`⌘,`) → Tab 4 (`Privacy, Contribution & Audit`) → inspect `AttestationPanel` → click `Initialize / Inspect Public Key` → verify `Ed25519 · attestation_signing_key` badge, 16-hex `publicKeyFingerprint`, 64-hex public key (zero private key bytes), and `Row 27 Default: OFF` indicator |
| **E2E-P3-02** | **Arena 1-Click `"Ed25519 실행 영수증 발급"` Flow (`ArenaHubPanel.tsx`)** | Open Tutorials (`⌘6`) → Tab 3 (`Prompt Arena · 레벨 테스트`) → submit passing `$0` deterministic attempt on `bronze-01-json-extract` → click **`Ed25519 실행 영수증 발급`** (`data-testid="arena-issue-attestation-btn"`) → verify **`Ed25519 Verified Receipt`** badge, `leafHash`, 15-min `timestampBucket`, and receipt row visible in Settings Tab 4 ledger |
| **E2E-P3-03** | **RFC 6962 Merkle Batch & Offline Proof Verification UI** | In Settings Tab 4 `AttestationPanel`, select issued receipt(s) → click `Build RFC 6962 Merkle Batch` → verify 32-byte `merkleRoot` & `auditPath` render → run `Offline Verify` (`POST /api/attestation/verify`) → confirm all cryptographic checks (`Hash-Only`, `Ed25519 Sig`, `Metric Commitment`, `Leaf Hash`, `RFC 6962 Merkle Proof`, `Anchor Match`, `Replay Safe`) report green |
| **E2E-P3-04** | **Row 27 Default-OFF Gate & Byte-Exact Hash-Only Consent Preview** | Trigger attestation submission while Row 27 opt-in is `OFF` → verify clean `CONTRIBUTION_DISABLED` notice with `0` uncaught errors; open byte-exact preview modal and assert preview JSON contains only 64-hex commitments & numeric metrics (`0` prompt words from the Arena solution) |
| **E2E-P3-05** | **Strict CSP (`N-10`), Zero Inline `style=`, WCAG AA & Repo Hygiene** | Query `document.querySelectorAll('[style]')` across `AttestationPanel` and `ArenaHubPanel` → assert **`0` inline `style=` attributes**; assert **`0` `securitypolicyviolation` events**, **`0` console/page errors**, **`0 px` horizontal overflow** at `1440×900`, WCAG AA contrast `>= 4.5:1`, and `git status` clean of any `*.db`, `blobs/`, `runs/`, or `*_config.json` (`N-07`) |

---

## 8. Phase 3 Release Sign-Off Checklist

- [ ] **CI Gates (`CI-01`–`CI-07`)**: `go test -race ./...`, `go vet ./...`, `CGO_ENABLED=0` linkage check (`N-06`), `npm --prefix web run typecheck`, `npm --prefix web test`, and `diff -rq web/dist internal/webui/dist` all exit `0`.
- [ ] **45-Table Lockstep Parity (`P3-DB-01`–`03`)**: `006_phase3_attestation.sql` passes 1:1 SQLite/Postgres parity (**45 tables**, **44 synced RLS tables**, **45 `BEFORE UPDATE` triggers**, **44 `SELECT`/`INSERT` RLS policy pairs**, `receipt_nonce UNIQUE`) across `migrations_parity_test.go`, `rls.go`, `schema.go`, `backup_test.go`, and `.github/workflows/ci.yml`.
- [ ] **Pure-Go Crypto, RFC 6962 Merkle & Row 27 Red-Team (`P3-CR-01`–`07`)**: Ed25519 1-bit flip rejection, RFC 6962 `0x00`/`0x01` second-preimage defense & offline anchor verification, replay-nonce rejection, `fake_runner` rejection, `local-only` hard block, Row 27 default-OFF + `CodePlaintextForbiddenInAttestation`, and zero `secrets.AttestationSigningKey` leakage all pass 100%.
- [ ] **Go ↔ JSON Schema ↔ Zod Wire Parity (`D-20`)**: `api/schema/contract.json`, `api/schema/fixtures/phase3_attestation.json`, Go `DisallowUnknownFields()`, and `web/src/api/schemas.ts` Zod `.strict()` validate all 6 `/api/attestation/*` contracts identically.
- [ ] **Live Headless Chrome E2E (`E2E-P3-01`–`05`)**: `AttestationPanel.tsx` and `ArenaHubPanel.tsx` (`"Ed25519 실행 영수증 발급"`) pass `1440×900` functional, WCAG AA contrast (`>= 4.5:1`), zero-overflow, zero-inline-`style=`, zero-wallet, and zero-CSP-violation audits.

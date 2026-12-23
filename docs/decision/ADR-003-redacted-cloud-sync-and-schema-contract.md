# ADR-003: `redacted` Cloud Sync Mapping (`D-12`) & Single Wire Schema Contract (`D-11`)

- **Date**: 2026-12-22
- **Status**: Promoted to `D-20` in [`docs/specs/00-decisions.md`](../specs/00-decisions.md) (approved by author 2026-12-23)
- **Context**:
  1. `D-12` noted that redacting a `redacted`-class blob produces new bytes and therefore a new SHA-256 content hash, so cloud sync (`F-27`) needs a deterministic strategy that never corrupts local unredacted content hashes.
  2. `D-11` mandated a single OpenAPI/JSON-Schema source + shared golden fixtures validated by both Go (`internal/api`) and TypeScript Zod (`web/src/api/schemas.ts`) in CI.
- **Decision**:
  1. **`redacted` Cloud Sync (Publish-Only Redacted Snapshots)**:
     - `shareable` rows and blobs sync bi-directionally (push + pull) by exact ID/SHA-256 (`ON CONFLICT DO NOTHING`).
     - `local-only` rows and blobs NEVER leave the machine (`0` rows, `0` blobs).
     - `redacted` rows and blobs use **publish-only outbound redacted copies**: before uploading, `internal/sync` runs every `redacted` blob and text field through `egress.Gate.Prepare` (invoking local `Redactor` fail-closed per `D-12`). Redacted blobs upload to S3 under `redacted/<redacted-sha256>` and carry deterministic remapped hash pointers in the cloud snapshot, while the local SQLite database and `blobs/` store NEVER mutate or overwrite original unredacted hashes (`N-04`). Cloud pull skips `redacted/*` overwrite into local unredacted tables unless explicitly imported as a new `shareable` snapshot.
  2. **Single Schema Contract (`api/schema/`)**:
     - Store canonical JSON Schema 2020-12 definitions in `api/schema/contract.json` alongside canonical golden payload fixtures in `api/schema/fixtures/*.json`.
     - Both `internal/api/contract_test.go` (Go strict `DisallowUnknownFields()` round-trip) and `web/src/api/schemas.test.ts` (Zod `.strict()` parse) validate against `api/schema/fixtures/*.json` in CI so any Go↔TS wire mismatch fails immediately without introducing fragile third-party Go-to-Zod codegen.
- **Consequences**: Zero hash collisions between local unredacted data and cloud redacted copies, zero mutable SQL `UPDATE`s, and compile-time/CI-enforced Go↔TS API parity.

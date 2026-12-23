# 000. Master Engineering State & Subagent Handoff Board

> **READ FIRST**: Every subagent MUST read this file and its assigned section of `docs/architecture/` before starting work, and write a structured history entry in `docs/history/` upon completion.

## Current Phase
- **Active Branch**: `feat/phase1-foundation`
- **Current Stage**: **ALL WAVES 0–5 COMPLETE · UNANIMOUS `GO` FROM QA-1, QA-2, AND QA-3 (21/21 Checks `V-01`–`V-21` PASS · 0 Open Blockers/Majors)**
- **Pre-Pinned `go.mod` Pure-Go Dependencies (DO NOT EDIT `go.mod`/`go.sum` inside parallel subagents)**:
  - `modernc.org/sqlite`, `github.com/oklog/ulid/v2`, `gopkg.in/yaml.v3`, `filippo.io/age`, `github.com/klauspost/compress` (`zstd`), `github.com/coder/websocket`, `github.com/jackc/pgx/v5`
- **Hard Invariants (`AGENTS.md`)**:
  - NEVER commit `prompt.md`, `*.db`, `blobs/`, `runs/`, `backups/`, or secrets (`N-07`, `N-08`).
  - NEVER mutate `docs/specs/00-decisions.md` (record autonomous decisions in `docs/decision/`).
  - ZERO SQL `UPDATE` statements on core tables (`N-04`, `D-18`; 40 append-only tables, 39 Postgres RLS tables).
  - ALL outbound network calls route through `internal/egress` (`N-01`).

## Topological Parallel Wave Status

| Sub-Wave | Track | Owned Paths (Strict Disjoint Ownership) | Status | History Record |
|---|---|---|---|---|
| **W0 / W0.5** | Foundation + Audit Patch | `go.mod`, `migrations/*{001,002}*`, `internal/{osx,secrets,egress}`, `.githooks/pre-commit`, `Makefile`, `.github/workflows/ci.yml` | **DONE & VERIFIED** | `001`, `002`, `003`, `004` |
| **W1.1** | 1A | `internal/store` (complete append-only DAO, `NormalizeBlobHash`, full `D-10f` derivations, `F-24` search) | **DONE & VERIFIED** | `010-wave1a-store.md` |
| **W1.1** | 1E | `api/schema/` (`contract.json` + golden fixtures for Go & Zod) | **DONE & VERIFIED** | `014-wave1e-schema.md` |
| **W1.2** | 1B | `internal/diff` | **DONE & VERIFIED** | `011-wave1b-diff.md` |
| **W1.2** | 1C | `internal/trace` | **DONE & VERIFIED** | `012-wave1c-trace.md` |
| **W1.2** | 1D | `internal/capture` | **DONE & VERIFIED** | `013-wave1d-capture.md` |
| **W1.2** | 3D | `web/` (outputs to `web/dist` only) | **DONE & VERIFIED** | `033-wave3d-web.md` |
| **W2.1** | 2A | `internal/runners` | **DONE & VERIFIED** | `020-wave2a-runners.md` |
| **W2.1** | 2C | `internal/plugins`, `examples/plugins/` | **DONE & VERIFIED** | `022-wave2c-plugins.md` |
| **W2.1** | 2E-sync | `internal/sync` | **DONE & VERIFIED** | `024-wave2e-sync.md` |
| **W2.2** | 2B | `internal/grade` | **DONE & VERIFIED** | `021-wave2b-grade.md` |
| **W2.2** | 2D-rev | `internal/review` | **DONE & VERIFIED** | `023-wave2d-review.md` |
| **W2.2** | 2E-bak | `internal/backup` | **DONE & VERIFIED** | `025-wave2e-backup.md` |
| **W2.3** | 2D-ana | `internal/analyse` | **DONE & VERIFIED** | `026-wave2d-analyse.md` |
| **W2.3** | 3A | `internal/engine` | **DONE & VERIFIED** | `030-wave3a-engine.md` |
| **W3.1** | 3B-pub | `internal/publish` | **DONE & VERIFIED** | `031-wave3b-publish.md` |
| **W3.1** | 3B-tut | `internal/tutorial` | **DONE & VERIFIED** | `032-wave3b-tutorial.md` |
| **W3.2** | 3C | `internal/api`, `internal/webui` | **DONE & VERIFIED** | `034-wave3c-api-webui.md` |
| **W4** | 4A | `cmd/zoorompt` + embed `web/dist` → `internal/webui/dist` | **DONE & VERIFIED** | `040-wave4-cli-integration.md` |
| **W5** | QA-1/2/3 | Independent Backend, CISO Red-Team (`RT-01`–`RT-12`), & Web/E2E QA | **DONE — UNANIMOUS GO** | `090`, `091`, `092`, `099` |

# ADR-001: Layered Design Docs (`docs/architecture/`) & Subagent History Ledger (`docs/history/`)

- **Date**: 2026-12-22
- **Status**: Active (Autonomous Engineering Decision)
- **Context**: Sequential long-context coding degrades architectural coherence. `docs/specs/` is the author-approved product SSOT (`D-01`–`D-18`), and `AGENTS.md` forbids mutating `docs/specs/00-decisions.md` without author approval.
- **Decision**:
  1. Place the complete HLD, schema-first DB design, protocol contracts, per-module LLD, and verification matrix in separate cross-referenced documents under `docs/architecture/00`–`06`.
  2. Place autonomous technical ADRs under `docs/decision/ADR-NNN-*.md`.
  3. Require the coordinator and EVERY subagent (design auditor, implementation worker, QA verifier) to read `docs/history/000-master-state.md` plus their referenced HLD/LLD sections, and write a concise structured log under `docs/history/` documenting:
     - Assigned task & inputs
     - Concrete files created/modified & design decisions applied
     - Verification commands & results
     - Interface/handoff notes for downstream agents.
- **Consequences**: Every parallel subagent operates in a fresh, unpolluted context window with exact ground truth and zero drift from the schema or sibling packages.

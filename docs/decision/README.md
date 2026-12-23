# Autonomous Engineering Decisions (`docs/decision/`)

This directory records autonomous architecture and engineering decisions made during High-Level Design, Low-Level Design, and implementation so every subagent operates against one unambiguous set of choices.

> **Governance Note ([`AGENTS.md`](../../AGENTS.md))**: Author-approved product-level decisions live in [`docs/specs/00-decisions.md`](../specs/00-decisions.md) (`D-01`–`D-21`) and are NEVER mutated without explicit author approval. Autonomous implementation ADRs live here (`ADR-001`+) and are marked `Promoted (D-XX)` once reviewed and approved by the author.

| ADR | Title | Status | Relates To |
|---|---|---|---|
| [ADR-001](ADR-001-design-docs-and-history-governance.md) | Layered Design Docs (`docs/architecture/`) & Subagent History Ledger (`docs/history/`) | Active | `AGENTS.md`, Context Quality |
| [ADR-002](ADR-002-inf-primitives-and-q04-rule-evidence.md) | Additive Operational Primitives (`INF-04/05/10/12/13/14/15/16`) & `002_rule_evidence.sql` (`Q-04`) | Promoted (`D-19`) | `D-19`, `F-34`, `02-design.md` §17 `Q-04` |
| [ADR-003](ADR-003-redacted-cloud-sync-and-schema-contract.md) | `redacted` Cloud Sync Publish-Only Hash Mapping (`D-12`) & Single JSON Schema Contract (`D-11`) | Promoted (`D-20`) | `D-20`, `D-11`, `D-12`, `F-27` |
| [ADR-004](ADR-004-web-toolchain-and-embed-strategy.md) | Web UI Package Manager, CSP Self-Hosted Bundle & `go:embed` Strategy | Promoted (`D-21`) | `D-21`, `D-03`, `D-11`, `N-06`, `N-10` |
| [ADR-005](ADR-005-pure-go-dependencies.md) | Pure-Go (`CGO_ENABLED=0`) Dependency Selection for Crypto, Compression, WS, Postgres & YAML | Active | `N-06`, `D-07`, `F-26`, `F-27` |

# specs

Spec-driven development documents for zoorompt. Implementation starts only after
the documents are agreed.

| File | Purpose |
|---|---|
| `00-decisions.md` | Decision log: approved decisions (`D-01`–`D-15`) and open questions (`D-16`–`D-18`) |
| `01-requirements.md` | Problem, users, terms, use cases (`UC-01`–`UC-09`), features (`F-01`–`F-49`), non-functional/security requirements (`N-01`–`N-12`), traceability |
| `02-design.md` | 18 Go components, local/UI security, run isolation, session context ledger, visual decision timeline, 35-table data model, plugins, egress, threat model, publish, tutorials |
| `03-plan.md` | Implementation roadmap (Phase 0–7, Spikes A–F) and verification traceability matrix |
| `04-plugin-api.md` | Plugin manifest, Security Guard & trust tiers, permissions, JSON-RPC 2.0 methods, diagnostic/fix & declarative `uiCards[]` formats |
| `inputs/` | The user's requirements as given, kept verbatim |

Synchronized architecture, module, ERD, state, use-case, and sequence diagrams live in [`../diagrams/`](../diagrams/zoorompt-diagrams.md).

Decisions are made one at a time in conversation and recorded in `00-decisions.md`
as they are made. Later documents cite decision IDs (`D-01`, `D-02`, ...) instead
of restating them.

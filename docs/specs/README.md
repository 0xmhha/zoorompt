# specs

Spec-driven development documents for zoorompt. Implementation starts only after
the documents are agreed.

| File | Purpose |
|---|---|
| `00-decisions.md` | Decision log: approved decisions (`D-01`–`D-18`) |
| `01-requirements.md` | Problem, users, terms, use cases (`UC-01`–`UC-09`), features (`F-01`–`F-49`), non-functional/security requirements (`N-01`–`N-12`), traceability |
| `02-design.md` | 18 Go components, local/UI security, run isolation, session context ledger, visual decision timeline, 39-table append-only data model, plugins, egress, threat model, UI/UX architecture (§18) |
| `03-plan.md` | Implementation roadmap (Phase 0–7, Spikes A–E empirically verified, Spike F pre-Phase 5) and verification traceability matrix |
| `04-plugin-api.md` | Plugin manifest, 3-layer Security Guard & trust tiers, permissions, JSON-RPC 2.0 methods, diagnostic/fix & declarative `uiCards[]` formats |
| `05-api-contract.md` | Local HTTP REST (71 operations) + WebSocket API contract, single-use `#code` auth exchange, streaming frames, blind-vote masking, and Go↔TS Zod single-schema workflow (`D-03`, `D-11`, `D-18`) |
| `06-security-matrix-and-redteam.md` | Complete 24-row `internal/egress` truth table (`data_class × destination × purpose`) and 12 CISO red-team security verification scenarios (`RT-01`–`RT-12`, `N-01`–`N-12`) |
| `07-ast-xbar-and-logic-audit.md` | Formal AST + X-bar Theory specification projection (`CP` → `TP` → 8 domain `XP`s) and logical consistency audit (`LE-01`–`LE-10`) |
| `08-features-and-ux-spec.md` | Product vision, purpose, zero-omission feature (`F-01`–`F-49`, `N-01`–`N-12`) & UX catalog, plus inferred unmentioned features table (`INF-01`–`INF-16`) for author review |
| `09-ui-ux-design-and-benchmarks.md` | Remix IDE & debugging-tool UI/UX benchmarks, final 6-screen workbench spec & previews ([`PRODUCT.md`](../../PRODUCT.md), [`DESIGN.md`](../../DESIGN.md), [`docs/design/prototype/index.html`](../design/prototype/index.html)) |
| `10-senior-design-craft-review.md` | Senior Product Designer 10-category (42-item) craft checklist (OKLCH, APCA, monochrome CTAs, concentric radii, Korean-Latin optical alignment) and locked `C-2` brand & 6+1 shell standard |
| `inputs/` | The user's requirements as given, kept verbatim |

Synchronized architecture walkthrough ([`zoorompt-architecture.md`](../diagrams/zoorompt-architecture.md)) and visual diagrams ([`zoorompt-diagrams.md`](../diagrams/zoorompt-diagrams.md)) live under `docs/diagrams/`. Synthetic, anonymized golden test fixtures (`N-07`) live under [`../../testdata/fixtures/`](../../testdata/fixtures/README.md).

Decisions are made one at a time in conversation and recorded in `00-decisions.md`
as they are made. Later documents cite decision IDs (`D-01`, `D-02`, ...) instead
of restating them.

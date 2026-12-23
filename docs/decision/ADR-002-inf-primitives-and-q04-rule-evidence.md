# ADR-002: Additive Operational Primitives & `002_rule_evidence.sql` (`F-34` / `Q-04`)

- **Date**: 2026-12-22
- **Status**: Promoted to `D-19` in [`docs/specs/00-decisions.md`](../specs/00-decisions.md) (approved by author 2026-12-23)
- **Context**:
  1. `docs/specs/08-features-and-ux-spec.md` identified high-value operational primitives (`INF-04`, `INF-05`, `INF-10`, `INF-12`, `INF-13`, `INF-14`, `INF-15`, `INF-16`) that require zero core schema changes and strengthen safety/UX.
  2. `docs/specs/02-design.md` §17 `Q-04` left an agreed candidate design for `F-34` (`rule_evidence` append-only table) so lint rules can earn host-computed `"one-experiment"` and `"reproduced"` evidence levels.
- **Decision**:
  1. Keep `migrations/{sqlite,postgres}/001_initial.sql` frozen at the exact **39-table `D-18` baseline** (38 RLS tables + `audit`).
  2. Add `migrations/{sqlite,postgres}/002_rule_evidence.sql` defining the strictly append-only `rule_evidence` table (`id`, `plugin_id`, `plugin_version_ref`, `rule_id`, `experiment_id`, `claim_id`, `supported_arm`, `direction`, `created_at`) with its `BEFORE UPDATE` abort trigger (`N-04`) and Postgres `ENABLE ROW LEVEL SECURITY` (`02-design.md` §15), bringing total tables to **40** and synced RLS tables to **39**.
  3. Ship additive non-schema primitives (`INF-04` orphan slot cleanup + global emergency stop, `INF-05` Fisher power calculator, `INF-10` diff noise filter, `INF-12` `zoorompt doctor`, `INF-13` `⌘K` palette, `INF-14` keyless offline degradation, `INF-15` pre-flight secret scanner, `INF-16` static script-free `shareable` HTML report export).
  4. Defer `INF-11` (`step_annotation` table) until author explicitly approves adding a failure-taxonomy table.
- **Consequences**: `F-34` becomes fully implementable and testable with zero breaking changes to `001_initial.sql`, and all safety/UX guardrails are active from Day 1.

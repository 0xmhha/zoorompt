# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

delegated & spec-locked (`D-03`, `D-11`): Single CGO-free Go binary (`cmd/zoorompt`, `127.0.0.1` HTTP REST + WebSocket API, embedded static bundle) + Vite + React + CodeMirror 6 (`@codemirror/merge`) + discriminated-union typed reducers + Zod (backed by single OpenAPI/JSON Schema source) + pnpm. Thin Electron desktop wrapper arrives in Phase 7 (`desktop/`), loading the identical web UI over `127.0.0.1` with zero shell bindings.

## Users

- **Primary user — Prompt & Skill Author (Developer / Prompt Engineer)**: Writes, versions, and tests LLM prompts and agent skills (`SKILL.md`, system prompts, plugin folders) across Claude Code, Claude API, local Loopback Ollama, OpenAI/ChatGPT, Codex, and Antigravity. Needs scientific proof of how a single sentence edit alters LLM behavior, exact visibility into what entered the LLM context per turn, beginner-friendly visual debugging of LLM decision steps, and zero-leak local security.
- **Plugin Author**: Builds out-of-process stdio JSON-RPC plugins (linters, formatters, reviewers, lenses, graders, redactors, storage) that pass static security scanning and trust-tier review without touching the Go core.
- **Learner / Team Member**: Studies model-specific prompt engineering differences (`common` / `vendor` / `model`) through isolated, automatically graded Git workshops and verified A/B case studies.
- **Reader (Phase 6 Cloud)**: Inspects shared `shareable` experiments, diffs, decision timelines, and analyses read-only.

## Product Purpose

LLM outputs shift with wording, sentence order, formatting, hidden harness system prompts, bundled skills, working paths (`cwd`), and accumulated session context. `zoorompt` exists to replace intuition-based prompt tweaking with a **Remix-grade, local-first prompt & skill engineering IDE**:

1. **Author & Validate (`a`)**: Edit prompts/skills with zero-cost structural checks, layered model guides, and immutable content-addressed versioning.
2. **Execute & Capture Context (`b`)**: Run fast isolated Playground trials and statistically controlled interleaved A/B experiments while recording the exact per-turn outbound context ledger (`run_context_turn`) with credentials stripped.
3. **Debug Visually & Compare Synchronously (`c`)**: Turn raw JSON traces into a plain-language ("5-year-old-friendly") visual time-series decision diagram with Arm A vs Arm B first-divergence highlighting, synchronized `v1↔v2` prompt/result/context diffing, server-masked blind pairwise voting, and multi-lens causal claim analysis.
4. **Extend Safely (`d`)**: Support standardized external plugins guarded by a 3-layer Plugin Security Guard (static Install Guard scan, Trust Tiers & security review checklist, pre-spawn `tree_sha256` integrity lock) and CSP-enforced declarative `uiCards[]`.
5. **Package, Publish & Verify (`e`)**: Package verified `shareable` prompts/skills across vendors, publish GitHub PR/Tag/Releases with `shareable`-only provenance, and verify live agent clients without contaminating isolated experiment slots.
6. **Learn & Teach (`f`)**: Run isolated model-specific interactive tutorials and export verified `shareable` A/B experiments into reusable learning playbooks.

Success means an author can point to any sentence in a prompt or skill, see the exact context the LLM received, trace where v1 and v2 diverged step by step, prove the causal effect with clean statistical evidence, and ship safely without leaking local secrets or raw data.

## Positioning

Unlike cloud-first observability dashboards (LangSmith/Langfuse) or CLI-only eval matrices (Promptfoo), `zoorompt` is a **local-first, zero-secret, single-binary scientific IDE** that combines:

- **Physical slot isolation (`slot-k`) + hardened Capture Proxy** (measuring real agent harnesses *and* controlled `--bare` modes with outbound Keychain key injection so child CLIs never see real API keys),
- **Strictly append-only 39-table lineage & event storage** with a unidirectional data-class lattice (`shareable < redacted < local-only`) governed by a single `internal/egress` gate,
- **Beginner-friendly visual decision timelines linked directly to `v1↔v2` prompt Change Units and per-turn context ledgers**, and
- **Candidate-only workflows + 3-layer plugin security** where no AI suggestion, formatter, or plugin can silently overwrite a prompt or exfiltrate local data.

## Operating Context

- **Environment & Theme (user-confirmed 2026-12-22)**: Local desktop developer workbench on macOS (first platform, `D-08`) accessed via browser at `http://127.0.0.1:<random>` (later Electron shell). **Follows OS system theme automatically (`prefers-color-scheme`) with full first-class Light and Dark semantic token parity** plus manual toggle.
- **State-Aware Entry & Dual-Mode Rhythm (user-confirmed 2026-12-22)**:
  - *New / single-version projects* open into **Author & Playground Workbench** (Prompt/Skill Editor + Immediate Isolated Run + Live Context Ledger) so authoring starts with zero friction.
  - *Active projects with ≥2 versions or experiments* open directly into **Synchronized `v1↔v2` Diff Studio & Visual Decision Timeline Debugger** (or restore last active workspace tab) so debugging divergence and inspecting context requires zero clicks.
- **Reference Tools in Audience's Daily Scene**: Remix IDE (modular workbench lifecycle), VS Code Diff Viewer (synchronized split diff & hunk clarity), LangSmith/Langfuse (trace trees & token/latency footprints), Chrome DevTools Performance/Network (timeline scrubbing & payload inspection), and Promptfoo/Braintrust (evaluation matrices & human review).

## Capabilities and Constraints

- **Confirmed Brand Identity (`C-2` Prompt Footprint, author-approved 2026-12-22)**: `zoorompt` (`zoo + prompt`) expresses how one prompt can become a human or any diverse creature depending on how it is written, leaving permanent append-only footsteps (`v1 → v2 → v3`) and a verified stamp of proof. Canonical monochrome mark: 4-Toe Architectural Pawprint with carved `>` prompt chevron (`docs/design/brand/zoorompt-mark-{light,dark}.svg`) + circular Verified Release Stamp (`docs/design/brand/zoorompt-stamp-verified.svg`).
- **Confirmed Core Scope**: `D-01`–`D-18` (all approved), `UC-01`–`UC-09`, `F-01`–`F-49`, `N-01`–`N-12`, 39 strictly append-only tables (`zero UPDATEs`), 18 Go `internal/*` packages, 24-row `internal/egress` policy matrix, `RT-01`–`RT-12` red-team test suite.
- **Hard Security & UI Constraints**:
  - Local server binds strictly to `127.0.0.1:<random>`, single-use `#code` auth exchange (`HttpOnly; SameSite=Strict`), `Host`/`Origin`/`Sec-Fetch-Site` enforcement, zero CORS.
  - Strict CSP `default-src 'self'` — **no external fonts/CDNs, no remote images, no inline untrusted scripts**. All fonts and icon assets MUST be self-hosted inside the embedded Vite/Go bundle (`N-01`, `N-06`).
  - Untrusted HTML/SVG run artifacts render exclusively inside opaque `<iframe sandbox>` (no `allow-same-origin`, no `allow-scripts`, `N-10`).
  - Blind pairwise voting payloads are server-masked so DOM and network traffic contain zero arm (`A`/`B`) or version identifiers (`F-13`).
  - Every cost is estimated and capped before execution (`N-05`); every data-class badge (`local-only`, `redacted`, `shareable`) is host-derived and unmistakable.
- **Explicitly Undecided / Deferred Items**:
  - `Q-04`: `rule_evidence` schema for `F-34` lint-rule evidence links (re-checked after Phase 1 real traces, decided before Phase 4).
  - Pre-Phase-6 `redacted` cloud sync hash-remapping strategy (`D-12`).
  - `INF-01`–`INF-16` inferred features (documented for author review; not yet approved into `00-decisions.md`).

## Evidence on Hand

- Authoritative specifications under `docs/specs/00-decisions.md` through `07-ast-xbar-and-logic-audit.md` and architecture diagrams under `docs/diagrams/`.
- Empirical Phase 0 spike measurements (2026-12-22, `Claude Code 2.1.354`, macOS `login.keychain-db`) recorded in `docs/specs/02-design.md`.
- 14 hand-made, anonymized synthetic golden fixtures under `testdata/fixtures/` (`hr-skill-lite`-inspired `sample-chart-skill` v1 vs v2, Arm A/B stream traces, `env_failed` trace, 3-block `/v1/messages` context request, and security red-team fixtures).
- **Absences not to fabricate**: No live production metrics, customer counts, pricing tiers, or real private experiment data (`N-07` forbids any raw data in git). All UI previews must use explicitly synthetic fixture data (`sample-chart-skill` / `hr-skill-lite` anonymized fixture).

## Product Principles

1. **Evidence Over Intuition**: Every prompt change, candidate fix, and claim is tested in a clean, reproducible environment; nothing is ever auto-adopted.
2. **Clarity at Two Depths**: Every complex trace, diff, and context payload opens with a plain-language visual story a beginner can understand in 5 seconds, with 1-click drilldown to exact tokens, hashes, and JSON for senior engineers.
3. **Security Visible, Never Intrusive**: Data class (`local-only` / `redacted` / `shareable`), egress status, cost caps, and plugin trust tiers stay constantly legible in chrome without obstructing flow—turning loud only when a real boundary is crossed.
4. **Candidate-Only Safety**: Linters, reviewers, formatters, and AI analyses propose immutable candidate versions; the author stays the sole decision-maker.
5. **Operate-Grade Discipline**: Precision, scanability, keyboard speed, and familiar workbench patterns outrank decorative flair; color and motion exist strictly to encode state, divergence, and causality.

## Accessibility & Inclusion

- WCAG 2.1 AA minimum contrast (`>= 4.5:1` body/UI text, `>= 3:1` large text and non-text UI boundaries) enforced across **both Light and Dark themes**.
- Colorblind-safe redundant encoding: diffs, pass/fail verdicts, divergence badges, and data-class pills always combine color with distinct shapes, icons, and text labels (never color alone).
- Full bilingual Korean + English typographic support (`SKILL.md` prompts, Change Units, and plain-language timeline descriptions mix Hangul and Latin/code cleanly with tabular numerals for tokens, latency, p-values, and costs).
- Full keyboard navigation across workbench panes, timeline step scrubbing, diff hunks, and blind voting (`1`/`2`/`T` shortcuts), with `aria-live` regions for streaming run updates.

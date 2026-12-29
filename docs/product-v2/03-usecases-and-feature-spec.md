# zoorompt Product v2 — Use Cases, Feature Specifications (`F-50`–`F-58`), Growth Flywheel & Proposed Decisions (`D-22`–`D-26`)

- **Document Status**: Draft Specification for Product v2 Evolution (`Phase 2A`–`Phase 3`)
- **Baseline Grounding**:
  - Approved Decisions: [`docs/specs/00-decisions.md`](../specs/00-decisions.md) (`D-01`–`D-21`)
  - Implemented Core Baseline: [`docs/specs/01-requirements.md`](../specs/01-requirements.md) (`UC-01`–`UC-09`, `F-01`–`F-49`, `N-01`–`N-12`, approved `INF-*` per `D-19`) & [`docs/PROGRESS_CHECKLIST.md`](../PROGRESS_CHECKLIST.md)
  - Security & Design Contracts: [`docs/specs/04-plugin-api.md`](../specs/04-plugin-api.md), [`docs/specs/06-security-matrix-and-redteam.md`](../specs/06-security-matrix-and-redteam.md), [`DESIGN.md`](../../DESIGN.md), [`PRODUCT.md`](../../PRODUCT.md)
- **Numbering Continuity**:
  - Use Cases continue cleanly at **`UC-10`–`UC-20`** (following `UC-01`–`UC-09`).
  - Features continue cleanly at **`F-50`–`F-58`** (following `F-01`–`F-49`).
  - Proposed Decisions continue cleanly at **`D-22`–`D-26`** (following `D-01`–`D-21`; **strictly `PROPOSED` and NOT recorded in `00-decisions.md` until author approval**).

---

## Executive Vision: From Scientific Local IDE to the Global Standard for Prompt Engineering Mastery

`zoorompt` v1 established a local-first, single-binary (`CGO_ENABLED=0`), strictly append-only (`N-04`) scientific workbench inspired by **Remix IDE**: authors edit prompts and `SKILL.md` bundles, execute isolated `slot-k` trials and interleaved A/B experiments across real agent harnesses and direct APIs, inspect per-turn outbound 9-segment context ledgers (`F-47`), debug causal divergence on a beginner-friendly visual decision timeline (`F-40`), and extend the workbench safely under a 3-layer Plugin Security Guard (`F-49`).

**`zoorompt` v2** elevates this foundation across four strategic dimensions without compromising a single CISO invariant (`N-01`–`N-12`):

1. **Deeper Causal Science (Word, Sentence, AND Structural Placement)**: Beyond detecting *that* a block moved (`ChangeReorder` in `F-02`), v2 actively measures **positional sensitivity** (`F-51`)—quantifying how placing the exact same instruction at the top (primacy), middle ("lost in the middle"), or bottom (recency) of a prompt or `SKILL.md` alters compliance, tool invocation, latency, and token cache efficiency.
2. **Customizable Remix-Grade Workbench & Plugin Storage**: v2 opens visual customization through a **CSP-safe Pluggable Theme System (`F-50`)** starting in **Phase 2A (this sprint)**, and cleanly decouples cloud backup providers via a **Host-Brokered Google Drive Storage Plugin (`F-52`)** where `age` encryption and OAuth secrets remain locked in the trusted Go host.
3. **Ethical, Strict Opt-In Collective Intelligence & Creator Sustainability**: Local-first remains sacred (`default: OFF`). Authors who explicitly opt in (`F-53`) can contribute anonymized, secret-scanned, redactor-verified benchmark evidence that powers an **Economical & Effective Prompt Recommendation Engine (`F-55`)**, backed by a **Phased Cryptographic Proof-of-Execution Roadmap (`F-56`)** to prevent fabricated or sybil results, alongside zero-tracker **CoffeeWithMe Sponsorship (`F-54`)**.
4. **AI Client Academies & The Prompt Level Test Arena ("LeetCode / BOJ for the AI Era")**: v2 turns `zoorompt` into the definitive learning and skill-verification hub—combining curated tracks aligned with **Anthropic, OpenAI, and Google Academies (`F-57`)** with a tiered **Prompt Level Test & Challenge Arena (`F-58`)** (`Bronze` → `Master`) graded by deterministic + rubric checks and Pareto token-efficiency scoring.

---

## 1. 10-Pillar Gap Analysis Matrix (v1 Baseline vs. v2 Target Vision)

The table below maps all 10 product `<context>` pillars against the verified v1 codebase reality (`cmd/`, `internal/*`, `web/src/`, `examples/plugins/`), identifies the exact product and architectural gaps, and assigns canonical v2 Feature IDs (`F-50`–`F-58`) and rollout phases.

| # | Product `<context>` Pillar | Current v1 Status (`F-01`–`F-49` Codebase Truth) | Target v2 Vision | Architectural & UX Gap | Assigned Feature & Phase |
|---:|---|---|---|---|---|
| **1** | **Authoring, Isolated Execution, Debugging, Optimization: Word/Sentence Diff AND Structural Placement Impact** | **Strong foundation, partial positional gap**: `internal/diff` (`F-02`) decomposes 3-pass EN/KR `word`, `sentence`, `structure`, `format`, and `ChangeReorder` (via tie-broken LIS). `F-05`–`F-14`, `F-40`, `F-47` isolate `slot-k` runs, capture 9-segment context, and show 2-arm `v1↔v2` divergence. **However**, experiments only compare 2 static versions (`Arm A` vs `Arm B`) and lack automated N-slot structural permutation sweeps. | Quantify **both** lexical edits (word/sentence) **and** structural placement impact (Primacy vs. Middle vs. Recency / section hierarchy / XML vs. Markdown framing) while holding wording 100% constant. Render an interactive **Positional Sensitivity Matrix & Paragraph Heatmap**. | Need a **Positional Sweep Generator & N-Slot Matrix Runner** (`Arm A/B/C/...` or baseline-anchored multi-slot sweep) plus a Paragraph/Section Sensitivity Heatmap linking slot index & token depth to pass rate, divergence rate, and cache-hit delta. | **`F-51`** (`Phase 2B`) |
| **2** | **Remix IDE Motif (`Editor → Test/Run → Debug → Plugin Extension`)** | **Implemented in core**: 4-Zone Workbench (`web/src/App.tsx`), Unified Left Rail (`⌘1`–`⌘6` + dynamic activated plugin icons), `EditorPlaygroundView`, `SyncedDiffTimelineView`, `PluginsGuardView`, `PluginWorkbenchPanel`, stdio JSON-RPC 2.0 host (`internal/plugins`), 10 extension points (`F-30`), 3-layer security guard (`F-49`). | Complete the Remix IDE experience by making **visual themes** first-class installable plugins (`ExtTheme`), unifying plugin discovery/activation UX, and supporting challenge/academy packs cleanly within the same rail-and-panel lifecycle. | `internal/plugins` currently supports 10 extension points (`linter`, `formatter`, `reviewer`, `snippet`, `guidePack`, `grader`, `lens`, `redactor`, `storage`, reserved `tutorialPack`)—**no `theme` extension point exists yet**, and monolithic UI views need clean token-driven theme hooks. | **`F-50`** (`Phase 2A Now`) |
| **3** | **Local-First Storage Default + Google Drive Integration via Plugin** | **Local-first complete; Drive is hardcoded in core**: SQLite 40-table append-only store + CAS `blobs/` (`F-25`). `internal/backup/drive.go` implements `age`-encrypted (`D-10b`) Drive v3 upload + Keychain OAuth refresh (`drive.file` scope), and `examples/plugins/storage-python` demonstrates local `storage/push\|pull\|list`. **Tension**: `D-10e` / `N-08` forbid plugins from holding raw OAuth tokens, while Drive currently sits inside core `internal/backup` rather than as an extensible plugin. | Keep 100% local-first SQLite + CAS default (`<DataDir>`), while delivering **Google Drive Backup & Sync as an official, modular `storage` plugin (`plugins/storage-gdrive`)** using host-side `age` encryption and host-brokered zero-secret transport. | Need a **Host-Brokered Storage Transport / OAuth Capability** (`D-23`) so `plugins/storage-gdrive` manages folder metadata, snapshot indexing, retention, and Drive sync workflow via `ExtStorage` RPCs **without** ever exposing raw Keychain `refresh_token`/`access_token` or plaintext `local-only` data to the plugin subprocess. | **`F-52`** (`Phase 2B`) |
| **4** | **Strict Opt-In User Feedback & Result Contribution (`default: OFF`)** | **Not implemented (0 telemetry by design)**: v1 has zero feedback submission or benchmark telemetry endpoints (`internal/egress` only permits user-initiated model runs, Loopback Ollama, user-configured Postgres/S3 sync, Drive backup, and `shareable` GitHub publish). | Provide an in-app **Product Feedback & Benchmark Result Contribution drawer** that is **strictly `default: OFF`** (never pre-checked, never dark-pattern opt-out), with full byte-for-byte JSON payload inspection, mandatory `INF-15` secret scanning, and `D-12` redaction preview before every send. | Need a dedicated `egress` destination (`community_contribution` / `user_feedback`), explicit per-submission and project-scoped opt-in gates (`local-only` permanently blocked), an append-only local contribution receipt log, and a transparent Payload Inspector UI. | **`F-53`** (`Phase 2B`) |
| **5** | **CoffeeWithMe Creator Sponsorship** | **Not implemented**: Zero sponsorship UI, creator links, or funding metadata in workbench or plugin/workshop manifests. | Offer an ethical, quiet, developer-respecting **CoffeeWithMe** sponsorship surface for `zoorompt` core sustainability and verified community plugin/academy/challenge authors—100% static/outbound link opening in OS browser, zero third-party JS widgets, zero cookies, zero tracking pixels. | Need a CSP-compliant (`default-src 'self'; form-action 'none'`) CoffeeWithMe UI surface in Settings/About and optional `fundingUrl` allow-listed metadata (`https://` allow-list) on verified plugins/workshops, with zero background network calls. | **`F-54`** (`Phase 2B`) |
| **6** | **Community Result Accumulation & Data-Driven Prompt Recommendation Engine** | **Local-only precursor exists**: `F-24` searches local sentence/Change Unit history, `F-34` (`002_rule_evidence.sql`, `D-19`) tracks local `rule_evidence` (`guide-only`, `one-experiment`, `reproduced`), and `F-23` proposes candidate versions. No cross-user aggregation or cost-effectiveness recommendation feed exists. | Accumulate opt-in anonymized experiment outcomes in a separate private control plane (`zoorompt-cloud-private`) and deliver **signed, offline-cacheable Prompt Pattern & Economical Model/Structure Recommendations** (Pareto frontier of pass-rate vs. token cost & latency per task archetype and target model). | Need a 3-repo boundary (`D-25`), privacy-preserving aggregation schema (structural/pattern signatures + cost/pass deltas without raw private prompts), signed feed ingestion into local read-only recommendation cards, and 1-click "Test This Pattern in Isolated A/B" Candidate-Only verification. | **`F-55`** (`Phase 2C`) |
| **7** | **Future Blockchain / Cryptographic Proof-of-Execution Verification** | **Cryptographic hash primitives exist locally; no remote proof**: Manifests, CAS blobs, `environment` fingerprints (`F-08`), and outbound `run_context_turn` (`F-47`) are SHA-256 hashed locally, and `D-06` reserves `signature`. However, an untrusted submitter could fabricate JSON experiment metrics when contributing to community rankings. | **Phase 3 Future Roadmap**: Prove that contributed benchmark results or Master-tier Arena scores came from genuine, untampered AI model executions without revealing private prompt IP—progressing from local Ed25519 Signed Execution Receipts to zkTLS / provider-signed attestation / optional L2 Merkle anchoring. | Need a phased cryptographic verification architecture (`D-26`): standardize canonical **Execution Receipt Merkle Trees** first, evaluate zkTLS / TEE / provider TLS notary overhead, and anchor periodic batch roots on a low-cost chain in Phase 3 without bloating the pure-Go local binary (`N-06`). | **`F-56`** (`Phase 3 Future`) |
| **8** | **Education Hub: Anthropic, OpenAI & Google AI Client Academies** | **Generic workshop engine complete**: `internal/tutorial` (`F-45`, `F-46`, `D-15`) runs isolated `run_kind = tutorial` steps from 40-hex commit-pinned Git workshops and seeds 3 starter workshops (`zoorompt-quickstart`, `claude-opus-sonnet-skills`, `antigravity-neon-hydrogen-prompts`). `F-16` stores 3-layer guides with `sourceUrl` & `quote`. **Missing**: Dedicated Academy Hub organized around official **Anthropic, OpenAI, and Google** curricula with structured learning paths and live local hands-on labs. | Build a unified **AI Client Academy Hub** mapping official **Anthropic Academy** (Claude prompt engineering, tool use, Claude Code `SKILL.md`), **OpenAI Academy** (reasoning vs. GPT instruction hierarchy, structured outputs, Codex agents), and **Google AI / Gemini Academy** (long-context grounding, multimodal/system framing, Antigravity workflows) directly to live, runnable local verification labs. | Need vendor-curated Academy Tracks, citation-verified official guide links (respecting vendor copyright by linking canonical docs + quoting permitted spans per `F-16` while hosting original hands-on lab cases locally), track progress persistence (append-only), and offline/mock-capable starter exercises (`INF-14`). | **`F-57`** (`Phase 2B`–`2C`) |
| **9** | **Prompt Level Test & Challenge Arena (AI-Era Coding Test)** | **Grading & isolation primitives exist; Arena UX & scoring absent**: `internal/grade` supports 5 grader types (`file`, `regex`, `behaviour`, nonce-isolated `llm`, `plugin`) and 9-4/Fisher stats (`F-11`), and `internal/tutorial` grades single workshop steps. **Missing**: Tiered challenge progression, hidden holdout test cases, multi-dimensional efficiency scoring (pass rate + token budget + latency + stability across N runs), and verifiable skill tiers. | Create the **"LeetCode / BOJ of Prompt Engineering"**: tiered challenges (`Bronze` → `Silver` → `Gold` → `Platinum` → `Master`) where users craft prompts/skills under hard constraints (token budget, forbidden phrases, zero-injection resilience, N-run consistency), earn reproducible local Skill Ratings, and optionally submit attested scores. | Need a dedicated `Arena` domain (`run_kind = challenge` or append-only challenge attempt events), visible sample cases + sealed holdout evaluation suites, composite **Quality × Consistency × Token-Economy** scoring formulas, anti-hardcoding checks, and shareable Verified Skill Badges. | **`F-58`** (`Phase 2C` + `Phase 3` leaderboard) |
| **10** | **Pluggable Theme System & Cognitive UX** | **Static 2-mode tokens only**: `web/src/styles/tokens.css` defines OKLCH Light ("Warm Archival Paper-Stone") and Dark (" Carbon Slate") tokens with manual/OS toggle (`data-theme="light\|dark\|auto"`). Users and plugin authors cannot install custom themes, high-contrast accessibility palettes, or domain-tuned cognitive themes. | Deliver a **Plugin-Based Theme System (`ExtTheme`)** allowing zero-code, CSP-safe (`N-03`, `N-10`) declarative theme plugins (e.g., High-Contrast AAA, Solarized Lab, Monokai Research, Deuteranopia/Protanopia Safe) with automatic WCAG/APCA contrast validation and instant live switching. | Need `ExtTheme` in `internal/plugins` (`types.go`, `guard.go`, `host.go`, `ui_meta.go`), strict CSS variable allow-listing & primitive color value validation (`D-22`—zero raw CSS / `url()`), API/DTO exposure, and frontend runtime token application preserving semantic diff/verdict/data-class legibility. | **`F-50`** (`Phase 2A Now`) |

---

## 2. Target Personas & End-to-End User Journeys

### 2.1 Target Personas

| Persona ID & Archetype | Role & Context | Core Pain Points Today | Primary Jobs-to-be-Done (JTBD) in `zoorompt` v2 | Key Features Used |
|---|---|---|---|---|
| **P-1: Minjun — Solo Prompt Craftsman & Indie Agent Builder** | Senior full-stack / AI engineer shipping production `SKILL.md` skills and multi-tool system prompts across Claude Code, OpenAI, and Antigravity. | Tweaks sentences blindly; moving a safety rule from paragraph 1 to paragraph 5 silently breaks tool calls; cloud eval SaaS requires uploading proprietary client code; long sessions cause eye fatigue without custom editor/workbench themes. | Isolate exact causal impact of **wording AND paragraph placement**; apply low-strain or colorblind-safe theme plugins; back up encrypted history to personal Google Drive; adopt proven token-saving prompt patterns. | `F-50`, `F-51`, `F-52`, `F-55`, plus `F-14`, `F-40`, `F-47` |
| **P-2: Soyeon — AI/ML Team Lead & Security-Conscious Architect** | Leads an enterprise AI platform team (8–25 engineers) governing internal agent skills under strict CISO data-egress rules. | Cannot prove whether prompt v2 is statistically safer/cheaper than v1; juniors cargo-cult bloated 4,000-token prompts; zero standardized onboarding or objective prompt skill assessment for hiring and upskilling. | Enforce `local-only` zero-leak verification; train engineers through official **Anthropic/OpenAI/Google Academy** hands-on tracks; benchmark team skill levels via reproducible local **Prompt Level Tests**; export internal playbooks. | `F-51`, `F-52`, `F-57`, `F-58`, plus `F-11`, `F-46`, `F-49` |
| **P-3: Jihoon — Prompt Learner, Student & AI-Era Job Seeker** | CS student, PM, or transitioning developer preparing for AI-native engineering roles where "prompt & agent harness mastery" is tested alongside algorithms. | Vendor docs (Anthropic, OpenAI, Google) are scattered static articles without runnable grading; there is no objective, respected equivalent of **LeetCode / Baekjoon (BOJ)** to practice and prove prompt engineering competence on a resume/GitHub. | Follow structured **Academy tracks** with live local hands-on verification; solve tiered **Bronze → Master Prompt Challenges** optimizing accuracy *and* token cost; export verified portfolios. | `F-57`, `F-58`, `F-50`, `F-53` |
| **P-4: Hana — Ecosystem Plugin, Theme & Challenge Author** | Open-source creator building high-craft developer themes, domain linters, redactors, and prompt challenge packs. | Arbitrary CSS/JS plugins in other IDEs trigger supply-chain nightmares; OSS prompt creators have no ethical, tracker-free way to receive community appreciation or see verified adoption impact. | Publish CSP-safe declarative **Theme Plugins** (`zoorompt-plugin.json`), **Google Drive / Storage extensions**, and **Arena Challenge Packs** pinned to 40-hex Git SHAs; attach a quiet **CoffeeWithMe** link. | `F-50`, `F-52`, `F-54`, `F-58`, plus `F-28`, `F-41`, `F-49` |

### 2.2 Cross-Persona End-to-End Lifecycle Journey

```mermaid
flowchart LR
    subgraph Discover["1. Learn & Calibrate"]
        A1["Academy Hub (F-57)\nAnthropic / OpenAI / Google Labs"] --> A2["Prompt Level Test Arena (F-58)\nBronze -> Master Skill Rating"]
    end

    subgraph Craft["2. Customize & Author"]
        B1["Pluggable Theme (F-50)\nCSP-Safe Cognitive Workbench"] --> B2["Editor + Recommendations (F-55)\nEconomical Pattern Candidates"]
    end

    subgraph Verify["3. Isolate & Debug Causality"]
        C1["Word/Sentence A/B (F-02..F-14)\n+ Context Ledger (F-47)"] --> C2["Positional Impact Sweep (F-51)\nTop / Middle / Bottom Heatmap"]
    end

    subgraph Sustain["4. Protect, Contribute & Sustain"]
        D1["Encrypted GDrive Plugin (F-52)\nage + Host-Brokered OAuth"] --> D2["Strict Opt-In Contribution (F-53)\n+ Proof Receipts (F-56 Future)"]
        D2 --> D3["CoffeeWithMe Support (F-54)\nZero-Tracker Creator Loop"]
    end

    Discover --> Craft --> Verify --> Sustain
    D2 -. "Anonymized Pareto Insights" .-> B2
```

---

## 3. Detailed User Use Cases (`UC-10`–`UC-20`)

The following 11 use cases extend `UC-01`–`UC-09` ([`docs/specs/01-requirements.md` §4](../specs/01-requirements.md)) to cover every v2 user flow across `F-50`–`F-58`.

---

### `UC-10`: Install, Preview, and Switch Pluggable Workbench Themes Safely
- **Linked Features**: `F-50` (extends `F-28`, `F-41`, `F-49`)
- **Primary Actor**: Prompt Author (`P-1`), Learner (`P-3`)
- **Preconditions**: `zoorompt` local server is running on `127.0.0.1`; user opens **Plugins (`⌘4`)** or **Settings → Appearance** or **`⌘K` Command Palette**.
- **Main Flow**:
  1. User browses built-in themes (`System Auto`, `Archival Light`, `Carbon Dark`) and installable **Theme Plugins** from the commit-pinned catalog or a local/40-hex Git path.
  2. User selects a theme plugin (e.g., `theme-high-contrast-lab` or `theme-deuteranopia-safe`) and clicks **Scan & Install**.
  3. Install Guard (`F-49`) verifies the plugin declares `"extensions": ["theme"]`, requests **zero dangerous permissions** (`network: false`, `llmCalls: false`, zero file writes), and contains only allow-listed CSS semantic tokens with valid color literals and passing foreground/background contrast ratios.
  4. User clicks **Preview / Activate Theme**.
  5. Workbench immediately applies the validated token map to `:root` / `html[data-theme-plugin="<id>"]` (and syncs CodeMirror 6 editor syntax/gutter tokens) without page reload or CSP violation, persisting the user's choice locally.
- **Alternative / Error Flows**:
  - *A1 — Contrast Warning*: If a custom theme's `--text-primary` against `--bg-surface` falls below WCAG AA (`4.5:1`), Install Guard surfaces a `contrast_warning` diagnostic in the Risk Report and offers an automatic high-legibility fallback for semantic badges (`local-only`, `pass`/`fail`).
  - *E1 — Malicious CSS Payload Rejected*: If a theme payload contains `url(...)`, `@import`, `expression(...)`, HTML tags, or unknown CSS properties, the host validator rejects the theme fail-closed (`CodeInvalidParams` / Install Guard block) and keeps the active theme intact.
  - *E2 — Plugin Disabled/Revoked*: Disabling or revoking the active theme plugin cleanly reverts the UI to the user's base `light`/`dark`/`auto` theme within `<50ms`.
- **Privacy & Security Guardrails**: Strict CSP `default-src 'self'; style-src 'self' 'nonce-...'` (`N-03`, `N-10`, `RT-10`); zero raw CSS text injection; zero network or `local-only` data access required by theme plugins (`D-10e`, `D-22`).
- **Success Criteria**: Theme switches instantaneously with zero console CSP errors, zero network requests, and preserved semantic readability across Editor, MergeView Diff, Timeline, and Context Ledger.

---

### `UC-11`: Author and Validate a Custom CSP-Safe Theme Plugin
- **Linked Features**: `F-50`, `F-49`
- **Primary Actor**: Plugin / Theme Author (`P-4`)
- **Preconditions**: Author has a local directory containing `zoorompt-plugin.json` and declarative theme token definitions (or a minimal stdio JSON-RPC `theme/describe` handler).
- **Main Flow**:
  1. Author defines light and/or dark token overrides mapped strictly to `zoorompt`'s documented `--*` semantic token contract (surfaces, borders, text hierarchy, diff tracks, 9-segment context ledger palette).
  2. Author runs `zoorompt plugin scan <path>` (or uses the UI Install Guard scanner).
  3. Scanner validates schema conformance, zero-capability isolation, colorblind-safe diff distinction, and WCAG AA contrast ratios across key surface/text pairs, outputting a structured pass/fail report.
  4. Author installs locally (`TrustReviewedLocal`), verifies live appearance across all 6 workbench zones, commits to Git, and pins the 40-hex commit SHA for catalog sharing.
- **Alternative / Error Flows**:
  - *E1 — Missing Required Base Mode*: If a theme declares `baseMode: "dark"` without specifying a high-contrast text token override while darkening `--bg-surface`, the scanner flags exact token pair contrast ratios so the author can fix them immediately.
- **Privacy & Security Guardrails**: `F-28` 40-hex commit pinning, `F-49` `tree_sha256` integrity lock, no executable scripts required for declarative JSON theme packs (`D-22`).
- **Success Criteria**: Theme author validates and previews a new theme locally in under 2 minutes with deterministic contrast & security diagnostics.

---

### `UC-12`: Measure Structural Placement & Positional Sensitivity Across Paragraph Slots
- **Linked Features**: `F-51` (extends `F-02`, `F-09`, `F-11`, `F-14`, `F-40`, `F-47`)
- **Primary Actor**: Solo Prompt Craftsman (`P-1`), AI/ML Team Lead (`P-2`)
- **Preconditions**: Project has an active prompt or `SKILL.md` version with ≥3 structural sections/paragraphs, at least 1 test case with graders (`F-04`), and a configured runner (`Claude`, `OpenAI`, `Ollama`, etc.).
- **Main Flow**:
  1. In **Editor** or **Playground / Diff Studio**, the author highlights a target rule, sentence, or Markdown/XML section (e.g., `"CRITICAL: Never call bash rm; always write output to report.json"`) and clicks **Analyze Positional Impact (위치 민감도 실험)**.
  2. `zoorompt` parses the document's structural anchor slots (e.g., `Slot 0: Top / System Primacy`, `Slot 2: Mid-Context Body`, `Slot 4: Pre-Examples`, `Slot 6: Bottom / Recency Tail`) and previews auto-generated immutable candidate variants (`v_pos_top`, `v_pos_mid`, `v_pos_bottom`) where **wording is byte-for-byte identical** and **only structural placement** varies.
  3. System displays the pre-flight **Cost & Power Estimate** (`N-05`, `INF-05`) across `K` slots × `C` cases × `R` repeats, including predicted prompt-cache prefix impact (`F-47`).
  4. Author confirms cost cap and starts the **Positional Sweep Experiment**.
  5. Engine executes interleaved runs (`slot-k` isolated) across all positional arms, recording per-turn 9-segment context token offsets (`byte/token depth %`), behavioural events (`F-12`), and grader outcomes (`F-11`).
  6. Workbench renders the **Positional Sensitivity Matrix & Document Heatmap**:
     - Visual U-curve / bar chart of Pass Rate, First-Divergence Step (`F-40`), Latency, and Cached-Token Ratio by relative depth (`0%` → `50%` → `100%`).
     - Paragraph gutter heatmap highlighting "Dead Zones" (lost-in-the-middle drop-off) vs. "High-Compliance Anchors" + pairwise Fisher `p`-values against the original slot.
  7. Author clicks **Promote Optimal Placement as Candidate Version** (or records a verified `Claim` in `F-22` citing the positional sweep runs).
- **Alternative / Error Flows**:
  - *A1 — Framing Permutation Toggle*: Author optionally tests structural wrapper variants alongside position (plain paragraph vs. Markdown `##` heading vs. `<critical_rule>` XML tag) as a controlled 2×3 factorial sweep.
  - *E1 — Cost Cap Reached Mid-Sweep*: Sweep pauses cleanly (`paused_cost_cap`), preserving completed interleaved rounds; author can inspect partial trends or raise the cap to resume (`F-09`).
  - *E2 — Non-Clean Reorder Detected*: Verify guard ensures every generated positional variant differs from baseline *exclusively* by `ChangeReorder` / structural relocation (`0` lexical word mutations), aborting generation if syntax boundaries (e.g., inside fenced code blocks) would corrupt Markdown/YAML structure.
- **Privacy & Security Guardrails**: All generated variants are content-addressed append-only `prompt_version` rows (`N-04`) inheriting project `data_class` (`D-10f`); `local-only` sweeps obey single `egress` rules (`D-10a`) and never auto-overwrite the author's active version (Candidate-Only).
- **Success Criteria**: Author proves quantitatively whether a failure was caused by *wording* vs. *where the sentence sat in the paragraph hierarchy*, and identifies the most reliable + cache-economical slot.

---

### `UC-13`: Configure Encrypted Google Drive Backup & Sync via Storage Plugin
- **Linked Features**: `F-52` (extends `F-26`, `F-28`, `F-30`, `D-10b`)
- **Primary Actor**: Solo Prompt Craftsman (`P-1`), Team Lead (`P-2`)
- **Preconditions**: `plugins/storage-gdrive` is installed/enabled under `F-49` security guard; macOS `login.keychain-db` is accessible.
- **Main Flow**:
  1. User opens **Plugins → Google Drive Encrypted Storage** (or **Settings → Backup & Storage**).
  2. User clicks **Connect Google Drive (`drive.file` Narrow Scope)**.
  3. **Trusted Go Host** initiates the OAuth 2.0 PKCE loopback/code flow via `internal/egress` & `internal/secrets`, storing `refresh_token` and `access_token` exclusively inside the non-synced OS Keychain (`N-08`) and displaying the connected Drive account metadata—**never passing raw OAuth tokens to the plugin subprocess**.
  4. If the user has not yet initialized `age` backup encryption, the host generates the local Keychain `age` keypair, displays the one-time `recoveryCodeOnce` (`D-10b`, `N-08`), and requires confirmation. If `local-only` projects exist, the host prompts explicit `D-10b` encrypted-remote-target consent.
  5. User triggers **Backup Now** (or enables scheduled backup via `event/backup.scheduled`).
  6. Host executes `VACUUM INTO` → `zstd` → `filippo.io/age` encryption locally, verifies the `age-encryption.org/v1\n` header, and invokes `storage/push` on `plugins/storage-gdrive` passing an opaque `archiveHandle` (or encrypted file descriptor within a scoped staging path).
  7. Plugin coordinates Drive folder layout, snapshot manifest metadata, deduplication/retention policy, and calls the host-brokered Drive transport capability (`host/storageHttp` scoped strictly to `googleapis.com` `drive.file` endpoints) to upload the encrypted `.age` snapshot and verify remote SHA-256 checksum parity.
  8. User can list remote snapshots (`storage/list`) and run a non-destructive Tar-Slip-guarded **Verify Restore** (`storage/pull` → `RestoreToDir`) at any time.
- **Alternative / Error Flows**:
  - *E1 — Unencrypted Payload Attempt*: If any code path passes a file lacking a valid `age` header + verified local manifest, the host broker aborts immediately with `ErrNotEncryptedArchive` (`D-10b`) and emits WS `security.alert`.
  - *E2 — Expired/Revoked OAuth Token*: Host refreshes the token transparently in memory (`DefaultTokenRefreshSkew`); if refresh fails (`ErrDriveOAuthRefreshFailed`), UI prompts re-authentication without corrupting local snapshots.
  - *E3 — Restore Inside Git Repo*: `RestoreToDir` refuses any destination inside a Git working tree (`git rev-parse`, `N-07`).
- **Privacy & Security Guardrails**: `D-10b` (`local-only` reaches remote targets *only* as full `age`-encrypted archives), `N-08` (OAuth & `age` keys in Keychain only, `[REDACTED]` stringers), `D-10e` / `D-23` (plugin never sees plaintext `local-only` rows or raw bearer tokens), `N-12` (Tar-Slip/symlink containment on restore).
- **Success Criteria**: Full append-only workspace is backed up to and verified-restorable from Google Drive via the modular `storage` plugin architecture with zero plaintext or credential exposure.

---

### `UC-14`: Submit Opt-In User Feedback or Anonymized Experiment Evidence (`default: OFF`)
- **Linked Features**: `F-53` (feeds `F-55`)
- **Primary Actor**: Any `zoorompt` User (`P-1`, `P-2`, `P-3`, `P-4`)
- **Preconditions**: By default on fresh install and every upgrade, **Feedback & Result Contribution is strictly `OFF`** (`contributionEnabled = false`).
- **Main Flow**:
  1. User clicks **Feedback / Contribute Evidence** in the status bar or experiment verdict header (or opens **Settings → Privacy & Opt-In Contribution**).
  2. For **Product Feedback** (bug report / feature request / UX rating):
     - Form starts with diagnostic attachment toggle **`OFF`**.
     - If user toggles diagnostic context `ON`, the UI renders the **exact raw JSON payload** (app version, OS/arch, runner capability flags—zero prompt text, zero file paths, zero env vars).
  3. For **Experiment Evidence Contribution** (available *only* on `shareable` or redactor-verified `redacted` projects; permanently disabled with lock explanation on `local-only` projects):
     - User explicitly toggles opt-in for the selected completed experiment.
     - Host runs `INF-15` secret scanner (`egress.ScanSecrets`) and `D-12` `HostRedactorAdapter` (if `redacted`), extracting anonymized structural features (Change Unit kinds/scopes, positional slot delta, target model/runner fingerprint, pass-rate delta, Fisher `p`-value, token/cache/cost delta, and optional `shareable` prompt pattern snippet only if user checks "Include Shareable Pattern Snippet").
     - UI displays a **Side-by-Side Redaction & Payload Diff Preview** showing every single byte that will be transmitted.
  4. User clicks **Confirm & Send Once** (never silent background auto-upload unless user explicitly enables "Prompt me after `shareable` experiments", which still requires 1-click preview confirmation).
  5. `internal/egress` validates policy compliance, transmits over TLS `>= 1.2` (redirects refused) to the contribution endpoint, and appends an immutable `contribution_receipt` record locally so the user has a permanent audit log of everything ever sent (plus a deletion-request token).
- **Alternative / Error Flows**:
  - *E1 — Secret Detected in Feedback Text or Snippet*: `INF-15` blocks submission fail-closed, highlights the suspected secret span locally, and transmits 0 bytes.
  - *E2 — `local-only` Project Attempt*: UI and `internal/egress` hard-block contribution (`403 EGRESS_BLOCKED_LOCAL_ONLY`) with zero override flag (`D-10c`, `N-01`).
  - *E3 — Offline / Network Failure*: Submission fails gracefully with option to save as a local `.json` file for manual inspection; zero background retry daemon when opt-in is toggled off.
- **Privacy & Security Guardrails**: Strict `default: OFF` (`D-24`), `N-01` single `egress` gate, `N-02` `local-only` absolute block & `redacted` fail-closed redactor requirement, `N-08` secret scan before egress, local `audit` trail.
- **Success Criteria**: Zero bytes ever leave the machine without explicit user opt-in and payload preview; users can verify exact transmitted JSON in their local audit log.

---

### `UC-15`: Support `zoorompt` or Ecosystem Creators via CSP-Safe CoffeeWithMe Sponsorship
- **Linked Features**: `F-54`
- **Primary Actor**: Appreciative User (`P-1`, `P-2`, `P-3`) supporting `zoorompt` core or Ecosystem Author (`P-4`)
- **Preconditions**: Workbench running locally (online or offline).
- **Main Flow**:
  1. User notices a subtle, non-intrusive **CoffeeWithMe (`☕ Support`)** link in the **About / Settings** footer or on a **Verified Plugin / Workshop / Challenge Pack** detail card (never a popup, modal nag, banner ad, or feature paywall).
  2. Hovering or clicking opens a local **Transparency Popover** displaying the exact destination URL (e.g., `https://coffeewithme.io/<handle>` or allow-listed creator sponsorship URL) and stating: *"Opens in your default system browser. Zero tracking parameters, cookies, or telemetry are attached."*
  3. User confirms **Open in Browser** (`rel="noopener noreferrer"` external link; zero `Referer` leakage via `Referrer-Policy: no-referrer`).
- **Alternative / Error Flows**:
  - *A1 — Hide Sponsorship UI*: User toggles **"Hide CoffeeWithMe links in workbench"** in Settings (e.g., in corporate/enterprise deployments); all sponsorship badges disappear immediately across chrome and catalog cards.
  - *E1 — Unapproved / Non-HTTPS Plugin Funding URL*: Install Guard strips or rejects any `fundingUrl` in a plugin/workshop manifest that is not `https://` on an approved sponsorship domain allow-list or contains query-string tracking tokens (`utm_*`, user IDs).
- **Privacy & Security Guardrails**: Strict CSP `default-src 'self'` (`N-03`, `N-10`)—**zero** embedded `<iframe>`, `<script>`, remote badge SVGs, or outbound pings; `Referrer-Policy: no-referrer` prevents leaking `http://127.0.0.1:<port>` metadata.
- **Success Criteria**: Creators have a dignified sustainability path while enterprise CISO audits verify 0 third-party network connections, 0 trackers, and 1-toggle enterprise hiding.

---

### `UC-16`: Discover and Test Economical Data-Driven Prompt Recommendations
- **Linked Features**: `F-55` (integrates with `F-23`, `F-33`, `F-34`, `F-51`, `F-53`)
- **Primary Actor**: Solo Prompt Craftsman (`P-1`), Team Lead (`P-2`)
- **Preconditions**: Author is editing a prompt/`SKILL.md` or inspecting an experiment with high token cost or suboptimal pass rate.
- **Main Flow**:
  1. Author opens the **Recommendations / Economical Patterns** tab in the Right Inspector (works 100% offline using the bundled/cached signed community snapshot; optional 1-click **Refresh Signed Feed** pulls public read-only pattern aggregates without sending any local prompt data!).
  2. Local matcher compares the active prompt's **structural features** *locally in memory* (target model family, tool count, section layout, hedging density, instruction placement depth, cacheable prefix structure) against the signed recommendation index.
  3. Inspector surfaces ranked, evidence-backed cards showing the **Cost-Effectiveness Pareto Impact**:
     - Example: *"For Claude Sonnet 4.x multi-tool skills (`N = 412 verified experiments`), relocating output schema constraints after tool definitions + converting prose prohibitions to XML `<constraints>` reduced input tokens by `-24%`, improved cache hit ratio by `+31%`, and raised pass rate by `+11.4%` (median Fisher `p = 0.008`)."*
     - Each card displays its **Verification Tier Badge** (`Local Reproduced`, `Community Opt-In Aggregated`, or `Cryptographically Attested` in Phase 3) and sample size `N`.
  4. Author clicks **Preview Candidate Adaptation**.
  5. System generates a Candidate-Only diff (`MergeView`, scanned via `N-11` `ScanCandidateFixes`) without auto-applying anything.
  6. Author saves as candidate version `v_cand` and clicks **Run Local A/B Verification** (`F-09`) to prove the recommendation works on their own private test cases.
- **Alternative / Error Flows**:
  - *A1 — Air-Gapped / Pure Offline Mode*: Feed refresh is disabled; matching runs strictly against the embedded baseline pattern catalog + the user's own local `rule_evidence` (`F-34`) and `claim` (`F-22`) history.
  - *E1 — Invalid Feed Signature*: If a downloaded recommendation bundle fails Ed25519 signature verification or schema validation, the host discards it fail-closed and retains the last verified snapshot.
- **Privacy & Security Guardrails**: **Zero prompt text leaves the machine during recommendation lookup** (pull-only static signed bundle matched locally, like local Safe Browsing); `N-11` candidate-fix injection scan mandatory before creating candidate versions.
- **Success Criteria**: Author discovers empirically backed ways to cut token spend and boost accuracy, while local-only confidentiality and Candidate-Only verification remain 100% intact.

---

### `UC-17`: Study Official Anthropic, OpenAI & Google Academy Curricula with Live Local Labs
- **Linked Features**: `F-57` (extends `F-16`, `F-45`, `INF-14`)
- **Primary Actor**: Prompt Learner (`P-3`), Team Member (`P-2`'s engineering org)
- **Preconditions**: User navigates to **Learn / Academy Hub (`⌘6`)**. Works out-of-the-box even without API keys via deterministic structural/mock labs (`INF-14`), and unlocks live model execution when keys or Loopback Ollama are configured.
- **Main Flow**:
  1. User selects one of the three flagship **AI Client Academy Tracks**:
     - **Anthropic Academy Track**: Claude System Prompts, XML Structuring, Extended Thinking / Effort Calibration, Tool Use & Claude Code `SKILL.md` Engineering.
     - **OpenAI Academy Track**: Instruction Hierarchy (`developer` vs. `user`), Reasoning (`reasoning_effort`) vs. Chat Prompting, Structured Outputs, and Codex Agent Workflows.
     - **Google AI / Gemini Academy Track**: Long-Context Grounding & Placement, System Instructions, Multimodal/Tool Framing, and Antigravity (`agy`) Plugin Skills.
  2. Each module presents:
     - **Concept Brief & Official Citation**: Concise synthesis citing the exact official Academy/documentation URL, fetch date, and quoted principle (`F-16` provenance format—opening official docs in OS browser for deep reading).
     - **Interactive Local Lab**: Pre-loaded starter prompt, failure trace visualization ("Why the naive prompt failed"), and clear target acceptance criteria.
  3. User edits the prompt in the embedded CodeMirror 6 lab editor, inspects real-time token/placement hints, and clicks **Run Lab Check** (`run_kind = tutorial`, isolated `slot-k`, explicit cost cap `N-05`).
  4. Graders evaluate output + trace behaviour (`F-04`, `F-12`), display the visual Decision Timeline (`F-40`) and Context Ledger (`F-47`) so the learner *sees* what changed inside the model's context, and unlock the **Verified Reference Diff (`MergeView`)**.
  5. Progress is recorded as append-only `academy_progress` events locally, culminating in a track completion summary and direct bridge to the matching **Prompt Level Test (`UC-18`)**.
- **Alternative / Error Flows**:
  - *A1 — Keyless / Offline Learner (`INF-14`)*: Learner runs deterministic static/structural labs and pre-recorded trace-debugging labs at `$0.00` cost, or connects local Loopback Ollama (`D-16`) for free live inference.
  - *A2 — Cross-Vendor Contrast Lab*: Learner runs the *same* task side-by-side across Anthropic, OpenAI, and Google conventions to observe why vendor-specific framing matters.
- **Privacy & Security Guardrails**: Reuses `D-15` untrusted-workshop sandboxing (`no mcp_servers`, no plugin auto-install, explicit learner approval for any tool use, `N-05` hard per-check cost cap, `run_kind = tutorial` excluded from formal experiment verdicts).
- **Success Criteria**: Learners go from reading passive vendor documentation to hands-on, empirically graded mastery across Anthropic, OpenAI, and Google ecosystems inside one local IDE.

---

### `UC-18`: Take a Tiered Prompt Level Test (`Bronze` → `Master`) in the Challenge Arena
- **Linked Features**: `F-58` (extends `F-04`, `F-05`, `F-08`, `F-11`, `F-45`)
- **Primary Actor**: Prompt Learner / Job Seeker (`P-3`), Prompt Craftsman (`P-1`), Hiring/Team Lead (`P-2`)
- **Preconditions**: User opens **Arena / Level Test** view and selects a target model class and tier (`Bronze`, `Silver`, `Gold`, `Platinum`, `Master`).
- **Main Flow**:
  1. User selects a challenge (e.g., *Gold-04: "Zero-Hallucination Incident Triage Skill under 350 Input Tokens & Indirect Injection Attack"*).
  2. Arena displays the **Problem Specification**:
     - Task objective, target environment fingerprint (pinned model & effort), allowed tools, **Hard Constraints** (e.g., `max_prompt_tokens <= 350`, `pass_rate >= 9/10` across adversarial cases, `0` leaked canary tokens), and **3 Visible Sample Cases**.
  3. User iterates on their prompt / `SKILL.md` in the Arena workbench and runs **Sample Test** against the 3 visible cases to debug via the Visual Timeline (`F-40`) and Context Ledger (`F-47`).
  4. When ready, user reviews the estimated evaluation cost (`N-05`) and clicks **Submit Official Attempt**.
  5. Engine locks the candidate `prompt_version` SHA-256 and executes an isolated `slot-k` multi-case evaluation across **Visible Sample Cases + Sealed Holdout & Adversarial Cases** (repeating `R` times where required to prevent lucky single-shot passes).
  6. Arena computes the deterministic + rubric **Arena Composite Score**:
     - **Correctness & Robustness Gate** (must pass deterministic `file`/`regex`/`behaviour` + adversarial injection checks across visible and holdout cases).
     - **Consistency Score** (pass stability across `R` interleaved runs).
     - **Token & Cost Efficiency Percentile** (fewer prompt + completion tokens and higher cache efficiency earn higher Pareto ranks, just as $O(N \log N)$ beats $O(N^2)$ in coding tests).
  7. Result is appended locally (`challenge_attempt_event`), updating the user's tier badge (`Bronze` → `Master`), unlocking post-solve optimal structural insights, and allowing export of a **Reproducible Verification Bundle** (or opt-in leaderboard submission in `UC-20`).
- **Alternative / Error Flows**:
  - *E1 — Output Hardcoding / Case-Overfitting Detected*: Sealed holdout cases randomize entity names, numbers, andcanary nonces; prompts that hardcode visible sample answers pass 3/3 samples but fail holdout cases with a clear *"Holdout Generalization Failed"* verdict (without leaking raw holdout inputs while retry attempts remain).
  - *E2 — Token Budget or Constraint Violation*: Pre-flight check rejects prompts exceeding `max_prompt_tokens` or containing forbidden cheat directives before spending API credits (`N-05`).
  - *E3 — Environment Drift (`env_failed`)*: Network drop or rate limit marks the attempt `env_failed` without penalizing the user's tier history (`F-12`).
- **Privacy & Security Guardrails**: Full `slot-k` process isolation (`F-05`); nonce-isolated zero-tool LLM rubric graders (`N-11`) immune to prompt injection inside the candidate's output; explicit cost cap (`N-05`); zero automatic cloud upload (`N-01`).
- **Success Criteria**: Provides an objective, cheat-resistant, token-aware benchmark of real prompt engineering skill analogous to LeetCode / BOJ.

---

### `UC-19`: Author, Package, and Share Reproducible Prompt Arena Challenges
- **Linked Features**: `F-58`, `F-46`
- **Primary Actor**: Team Lead (`P-2`), Challenge Author (`P-4`)
- **Preconditions**: Author has a verified `shareable` experiment or creates a declarative challenge specification.
- **Main Flow**:
  1. Author exports a verified `shareable` A/B failure-to-fix case (`F-46`) or authors a `challenge.yml` pack defining problem statement, tier, constraints (`maxPromptTokens`, `minPassRatio`, `allowedTools`), visible cases, holdout cases (hashed/sealed package option for team assessments), and reference baseline/gold solutions.
  2. Author runs `zoorompt arena validate <path>` to verify that the reference solution passes 100% of visible + holdout graders and the naive starter baseline fails as expected.
  3. Challenge pack is shared via a 40-hex commit-pinned Git repository (`D-15`) for team hiring assessments, internal gamedays, or community Arena seasons.
- **Alternative / Error Flows**:
  - *E1 — Non-`shareable` Source Experiment*: Export refuses `local-only` or `redacted` experiments (`D-14`, `D-15`) so private company data is never accidentally bundled into a shared challenge.
- **Privacy & Security Guardrails**: Same declarative data-only guardrails as `D-15` (`no mcp_servers`, no arbitrary code execution in challenge packs, `private/` path exclusion).
- **Success Criteria**: Teams and educators can author and verify custom domain-specific Prompt Level Tests in minutes.

---

### `UC-20`: Generate Signed Execution Receipts & Verify Proof-of-Execution Attestations *(Phase 3 Future)*
- **Linked Features**: `F-56` (secures `F-53`, `F-55`, `F-58`)
- **Primary Actor**: Opt-In Contributor (`P-1`), Master Arena Competitor (`P-3`), Verification Verifier (`zoorompt-cloud-private` / Third-Party Hiring Reviewer)
- **Preconditions**: **Phase 3 Future capability enabled**; user has completed a formal experiment (`F-09`) or official Arena Level Test (`F-58`) through `internal/capture` / core direct runner and explicitly opted in to generate a verifiable proof (`F-53`).
- **Main Flow**:
  1. During execution, the trusted Go host (`internal/capture` + `internal/runners`) builds a **Cryptographic Execution Receipt** containing Merkle commitments over `(prompt_version_sha256_salted, environment_fingerprint_hash, per_turn_request_response_hashes, provider_response_headers_metadata, grader_verdict_hash, timestamp_window)`.
  2. In **Phase 3A**, the host signs the receipt locally or pairs it with a privacy-preserving **zkTLS / TLS Notary proof** proving the HTTPS response stream genuinely originated from `api.anthropic.com` / `api.openai.com` / `generativelanguage.googleapis.com` **without revealing the user's API key (`N-08`) or private prompt plaintext**.
  3. When the user explicitly submits an opt-in community benchmark (`F-55`) or Global Master Arena score (`F-58`), `zoorompt-cloud-private` verifies the cryptographic proof, rejects replayed/forged JSON payloads, and includes the verified receipt hash in a periodic **Merkle Root anchored on an append-only public ledger / L2 blockchain**.
  4. User receives a portable `.zproof.json` receipt verifiable offline by any employer or peer against the anchored Merkle root.
- **Alternative / Error Flows**:
  - *A1 — Unattested Local / Loopback Run*: Runs on self-hosted Ollama or unattested harnesses are still 100% usable locally and label their receipt tier honestly as `self-reported-local` (excluded from attested global leaderboards).
  - *E1 — Tampered Trace / Forged Score*: Any 1-bit modification to token count, latency, or pass verdict invalidates the Merkle / zkTLS proof and fails verification immediately.
- **Privacy & Security Guardrails**: Zero raw prompt disclosure on-chain (salted SHA-256 commitments only; zero PII on immutable ledgers for GDPR safety), zero wallet/crypto token required for core local IDE users, pure-Go verifier compatibility (`N-06`).
- **Success Criteria**: Community prompt recommendations (`F-55`) and Arena Master certifications (`F-58`) achieve mathematical anti-sybil integrity without sacrificing user privacy or local-first simplicity.

---

## 4. Complete Feature Specifications (`F-50`–`F-58`)

Every feature below specifies its **Implementation Phase**, **User Value**, **Functional Requirements**, **Non-Functional & Security Constraints (`N-01`–`N-12`)**, and **Measurable Acceptance Criteria**.

| Feature ID | Title | Implementation Phase | Primary Extension / Domain |
|---|---|---|---|
| **`F-50`** | Pluggable Theme System & Visual Customization | **`Phase 2A Now` (Implemented this sprint)** | `internal/plugins` (`ExtTheme`), `internal/api`, `web/src/styles`, `examples/plugins/` |
| **`F-51`** | Structural Placement & Positional Impact Debugger | **`Phase 2B`** | `internal/diff`, `internal/engine`, `internal/analyse`, `web/src/views` |
| **`F-52`** | Google Drive Backup & Sync Plugin (`plugins/storage-gdrive`) | **`Phase 2B`** | `internal/backup`, `internal/plugins` (`ExtStorage`), `plugins/storage-gdrive` |
| **`F-53`** | Opt-In User Feedback & Anonymized Result Contribution | **`Phase 2B`** | `internal/egress`, `internal/api`, `web/src/views/SettingsSecurityView` |
| **`F-54`** | CoffeeWithMe Creator Sponsorship Support | **`Phase 2B`** | `web/src/views`, `internal/plugins` manifest metadata |
| **`F-55`** | Community Result Accumulation & Data-Driven Prompt Recommendation Engine | **`Phase 2C`** | `zoorompt-cloud-private` + local `internal/analyse` signed feed matcher |
| **`F-56`** | Cryptographic Proof-of-Execution & Future Blockchain Verification | **`Phase 3 Future`** | `internal/capture`, `zoorompt-cloud-private`, optional L2 Merkle anchor |
| **`F-57`** | AI Client Academy Hub (Anthropic, OpenAI, Google) | **`Phase 2B` (Core Tracks) → `Phase 2C` (Dynamic Packs)** | `internal/tutorial`, `internal/review` (`guides`), `web/src/views/TutorialsView` |
| **`F-58`** | Prompt Level Test & Challenge Arena | **`Phase 2C` (Local Arena) → `Phase 3` (Verified Global Leaderboard)** | `internal/tutorial` / `internal/arena`, `internal/grade`, `web/src/views` |

---

### `F-50`: Pluggable Theme System & Visual Customization
- **Implementation Phase**: **`Phase 2A Now` (Implemented in this sprint!)**
- **User Value**:
  Prompt engineering requires intense cognitive focus across dense Markdown diffs, 9-segment token ledgers, and dual-lane decision timelines. Static light/dark modes are not enough for long sessions, high-ambient-light environments, low-vision users, or color-vision deficiency (deuteranopia/protanopia). Making themes first-class **Remix-style plugins** gives users ergonomic visual control and opens an immediate, low-barrier creative ecosystem for community authors—while preserving `zoorompt`'s semantic hierarchy and strict CSP security.
- **Functional Requirements**:
  1. **First-Class `theme` Extension Point (`ExtTheme = "theme"`)**:
     - Register `ExtTheme` across `internal/plugins` (`types.go`, `guard.go`, `host.go`, `ui_meta.go`), `api/schema/contract.json`, and TypeScript Zod schemas (`web/src/api/schemas.ts`).
     - Support declarative theme definitions inside `zoorompt-plugin.json` (and/or `theme/describe` stdio JSON-RPC response) specifying: `id`, `label`, `baseMode` (`"light"` | `"dark"`), `description`, `accessibilityTags` (e.g., `["high-contrast", "colorblind-safe"]`), and a `tokens` map (`Record<AllowListedCSSVar, SafeColorOrShadowValue>`).
  2. **Semantic Token Allow-List & Guarded Customization**:
     - Allow overriding approved workbench semantic tokens from `web/src/styles/tokens.css`:
       - Chrome & Surfaces: `--bg-canvas`, `--bg-rail`, `--bg-surface`, `--bg-elevated`, `--bg-inspector`, `--bg-subtle`, `--bg-hover`, `--bg-active`, `--border-hairline`, `--border-strong`.
       - Typography & Actions: `--text-primary`, `--text-secondary`, `--text-muted`, `--action-primary-bg`, `--action-primary-fg`, `--action-primary-hover`, `--brand-mark-fg`, `--accent-focus`, `--accent-focus-bg`.
       - Semantic States, Diffs & 9-Segment Context Palette: `--state-pass*`, `--state-warn*`, `--state-fail*`, `--state-envfail*`, `--state-privacy-*`, `--diff-add-*`, `--diff-del-*`, `--diff-mod-*`, `--track-shared`, `--seg-*`.
     - Reject any unknown property name or layout-breaking geometry override (chrome heights/widths and structural z-indices remain host-owned so plugins cannot hide security badges or spoof modals).
  3. **Install Guard Contrast & Zero-Capability Enforcement**:
     - Theme-only plugins MUST declare zero network, zero LLM calls, zero write scopes, and `maxDataClass: "none"` (or `"shareable"` metadata-only)—Install Guard blocks privilege escalation disguised as a theme.
     - Built-in contrast checker computes WCAG luminance / contrast ratios on critical pairs (`--text-primary` vs `--bg-surface`, `--text-primary` vs `--bg-canvas`, `--state-privacy-fg` vs `--state-privacy-bg`), flagging warnings (`< 4.5:1`) and hard-blocking invisible/spoofed security badge contrast (`< 3.0:1` on privacy/data-class pills).
  4. **Workbench Theme Switcher & Reference Theme Plugin(s)**:
     - TopBar / Settings / `⌘K` Command Palette + Plugins Workbench Panel let users switch seamlessly between built-in modes (`Auto`, `Archival Light`, `Carbon Dark`) and any enabled `theme` plugin, with instant CodeMirror 6 surface synchronization and clean fallback on plugin disable/uninstall.
     - Ship reference theme plugin(s) under `examples/plugins/` (and `catalog.json`) demonstrating high-craft, accessible palettes.
- **Non-Functional & Security Constraints**:
  - **`N-03` & `N-10` (`RT-10` Anti-CSS-Exfiltration)**: **Zero raw CSS strings**, zero `<link rel="stylesheet" href="...">`, zero `@import`, and zero `url(...)` values permitted. Every token value must match a strict primitive grammar (hex `#RRGGBB[AA]`, `rgb()/rgba()`, `oklch()`, or bounded numeric `inset`/drop-shadow syntax without `url()`). Tokens are applied via DOM `CSSStyleDeclaration.setProperty(varName, validatedValue)` or a single host-generated nonce-stamped `<style nonce="...">` block.
  - **`N-06`**: Zero new third-party runtime dependencies required.
  - **Accessibility (`PRODUCT.md`)**: Redundant icon + shape + text encoding on `pass`/`fail`, diff kinds, and `data_class` badges remains invariant regardless of theme colors.
- **Acceptance Criteria**:
  - [ ] `ExtTheme` passes Go `internal/plugins` conformance & Install Guard tests, Go↔Zod `contract.json` golden schema parity tests (`D-20`), and `web` Vitest suite.
  - [ ] Malicious theme fixtures attempting `url(https://attacker.tld/leak)`, `; } body { display:none`, unknown CSS variables, or `network` permission grants are rejected 100% of the time with unit tests.
  - [ ] Installing, activating, switching, and disabling a reference theme plugin updates the live 4-Zone Workbench + CodeMirror 6 editor with 0 CSP console violations and clean automatic fallback to built-in Light/Dark mode.

---

### `F-51`: Structural Placement & Positional Impact Debugger
- **Implementation Phase**: **`Phase 2B`**
- **User Value**:
  Transformer attention is non-uniform: identical instructions placed in the middle of a long system prompt or `SKILL.md` frequently suffer `"Lost in the Middle"` degradation, whereas moving a dynamic section above a static section silently destroys prompt-cache prefix hits (`+300%` token bill for zero quality gain). Today, no prompt tool isolates **pure positional causality** from wording changes. `F-51` turns structural placement into a repeatable scientific measurement.
- **Functional Requirements**:
  1. **Structural Slot Parser & Pure-Relocation Variant Synthesizer (`internal/diff`)**:
     - Parse Markdown (`#`/`##`/`###` headings, list blocks, fenced code blocks—never splitting inside fences) and XML-tagged prompt blocks (`<instructions>`, `<examples>`, `<constraints>`) into ordered **Structural Slots (`S_0 .. S_M`)**.
     - Given a user-selected target block/sentence `T`, synthesize `K` candidate immutable `prompt_version` snapshots (`K` configurable, default `3`: `Primacy/Top`, `Middle`, `Recency/Tail`, up to `7` fine-grained section boundaries) where `diff(v_base, v_slot_k)` produces **exclusively `ChangeReorder` units** (`0` word/character additions or deletions outside normalized blank-line separators).
     - Optional **Structural Wrapper Axis**: test `Plain Paragraph` vs. `Markdown Heading` vs. `XML Tag (<rule>)` at the winning slot.
  2. **Multi-Arm Positional Sweep Execution (`internal/engine`)**:
     - Extend experiment orchestration to run a **Positional Sweep Group** (either an N-arm interleaved experiment `(i + r) mod K` sharing identical `slot-k` environments and `criteria`, or linked pairwise `Arm A (baseline slot)` vs. `Arm B_k (candidate slot k)` runs under one `positional_sweep_id` in append-only tables).
     - Record exact **Token Offset & Relative Context Depth (`depth_pct = target_span_mid_token / total_input_tokens`)** per turn via `internal/capture` (`F-47`), alongside cached-prefix token counts (`cache_read_input_tokens`).
  3. **Positional Sensitivity Matrix & Gutter Heatmap UI (`web/src/views`)**:
     - **Document Position Heatmap**: Overlay a subtle colorblind-safe gutter bar + percentage badge beside each structural slot showing empirical **Pass Rate (%)**, **Target-Rule Compliance Rate (%)**, **First-Divergence Frequency**, and **Prompt Cache Hit %**.
     - **Positional Curve Chart**: Plot Depth (`0% Top` → `50% Middle` → `100% Bottom`) vs. Grader Pass Rate & Effective Cost per Passing Run, with two-sided Fisher `p`-values (`F-11`) comparing each slot against baseline.
     - **1-Click Candidate Promotion & Claim Link**: Promote the Pareto-optimal slot version or create an append-only `Claim` (`F-22`, e.g., *"Placing JSON schema constraint in Recency Tail `S_5` improves strict schema pass from `5/10` to `10/10` (`p = 0.0325`) while preserving `88%` static prefix cache"*).
- **Non-Functional & Security Constraints**:
  - **`N-04` (Append-Only)**: Any new sweep grouping metadata uses strictly append-only tables (`BEFORE UPDATE` triggers + Postgres `SELECT`/`INSERT` RLS parity).
  - **`N-05` (Cost Transparency)**: Pre-flight estimator calculates exact `K × Cases × Repeats` token cost and warns if moving a block near `S_0` invalidates prompt caching across multi-turn scenarios.
  - **`D-10f` & `N-01`**: Synthesized positional versions inherit the project's strictest `data_class`.
- **Acceptance Criteria**:
  - [ ] Variant generator produces `K` valid `prompt_version` manifests verified by `internal/diff` to have `0` lexical mutations (`ChangeAdd`/`ChangeRemove`/`ChangeModify == 0`) and preserves valid YAML frontmatter (`SKILL.md` frontmatter always remains pinned at byte 0).
  - [ ] Completing a 3-slot (`Top` / `Middle` / `Bottom`) sweep renders per-slot pass ratios, Fisher `p`-values, token depth `%`, cache-hit delta, and gutter heatmap, with 1-click Candidate Version promotion.

---

### `F-52`: Google Drive Backup & Sync Plugin (`plugins/storage-gdrive`)
- **Implementation Phase**: **`Phase 2B`**
- **User Value**:
  Users want effortless, off-machine disaster recovery and cross-Mac portability using the Google Drive storage they already own—without trusting Google (or a third-party SaaS) with plaintext `local-only` prompts, and without bloating the core workbench with hardcoded cloud vendor logic. Delivering Google Drive as an official `ExtStorage` plugin proves `zoorompt`'s modular plugin architecture while enforcing military-grade local `age` encryption.
- **Functional Requirements**:
  1. **Official `plugins/storage-gdrive` Plugin (`ExtStorage`)**:
     - Implement the full `storage/push`, `storage/pull`, `storage/list`, and `storage/status` JSON-RPC 2.0 contract (`docs/specs/04-plugin-api.md`), packaged as a first-party verified/core-catalog plugin (`TrustCore` / `TrustVerified`).
     - Manage dedicated Google Drive `drive.file` metadata: snapshot catalog indexing, incremental manifest lineage inspection, configurable retention pruning suggestions (never auto-deleting without user confirmation), and multi-device snapshot conflict detection.
  2. **Host-Brokered Zero-Secret OAuth & Encrypted Stream Transport (`D-23`)**:
     - Refactor `internal/backup/drive.go` into a **Host Storage Transport Broker**:
       - OAuth 2.0 PKCE authorization, token storage (`secrets.GoogleDriveToken` in macOS `login.keychain-db`), and proactive `refresh_token` rotation remain **100% inside the trusted Go host (`N-08`)**.
       - Local `VACUUM INTO` → `zstd` → `filippo.io/age` encryption and `AgeHeaderPrefix` (`age-encryption.org/v1\n`) verification execute **100% inside the trusted Go host (`D-10b`)** *before* `plugins/storage-gdrive` is invoked.
       - The plugin communicates with Drive APIs exclusively through a scoped reverse-RPC capability (`host/storageDriveRequest`) restricted to `https://www.googleapis.com/drive/v3/*` and `https://www.googleapis.com/upload/drive/v3/*` (`drive.file` scope), where the host injects the `Authorization: Bearer` header outbound—identical in security philosophy to Capture Proxy's outbound API key injection (`D-18`)!
  3. **Seamless Backup, Scheduled Sync & Verified Restore UX**:
     - Integrate into both **Plugins Workbench Panel** and **Settings → Encrypted Backup**: 1-click OAuth connect/disconnect, manual **Push Encrypted Snapshot**, background `backup.Scheduler` integration via `event/backup.scheduled`, snapshot browser, and **Dry-Run Restore Verification (`RestoreToDir`)**.
- **Non-Functional & Security Constraints**:
  - **`D-10b` & `N-02`**: Plaintext `local-only` or `redacted` rows/blobs NEVER touch the plugin or Google Drive; non-`age` streams fail closed (`ErrNotEncryptedArchive`). Creating a `local-only` project while Drive backup is active triggers the mandatory `D-10b` user confirmation gate.
  - **`N-08` & `D-10e`**: Zero OAuth `client_secret`, `refresh_token`, `access_token`, or `age` private keys ever enter plugin `env`, `argv`, `stdin/stdout` JSON-RPC payloads, SQLite, or logs.
  - **`N-07` & `N-12`**: HTTP redirects refused (`ErrDriveRedirectRefused`); TLS `>= 1.2` enforced; restore path checks `git rev-parse` (`N-07`) and Tar-Slip/symlink bounds (`N-12`).
- **Acceptance Criteria**:
  - [ ] End-to-end test proves `plugins/storage-gdrive` pushes, lists, pulls, and restores an `age`-encrypted workspace snapshot via mock TLS Drive v3 server while inspecting every JSON-RPC frame to assert `0` OAuth token bytes and `0` plaintext database bytes crossed into the plugin process.
  - [ ] Attempting to push an unencrypted file or dial a non-allow-listed host via `host/storageDriveRequest` fails closed with a logged `security.alert`.

---

### `F-53`: Opt-In User Feedback & Anonymized Result Contribution
- **Implementation Phase**: **`Phase 2B`**
- **User Value**:
  Great developer tools improve fastest when users can report friction and share empirical discoveries—yet developer trust is instantly destroyed by silent telemetry or dark-pattern "opt-out" analytics. `F-53` establishes a gold-standard **Zero-Surprise Opt-In Contribution Gate**: silent by default (`OFF`), impossible to trigger on `local-only` projects, and crystal-clear down to every transmitted JSON key.
- **Functional Requirements**:
  1. **Strict `default: OFF` Gate & Granular Consent Controls**:
     - Global setting `optInContributionMode` defaults to `"off"` (`"off"` | `"manual_per_item"`). **Background silent auto-upload is prohibited by specification.**
     - Separate two explicit user-initiated actions:
       1. **Send Product Feedback** (category: bug / UX / feature idea / academy feedback, free-text note, optional sanitized environment summary).
       2. **Contribute Anonymized Experiment Evidence** (available *only* on completed `run_kind = experiment` verdicts in `shareable` or redactor-equipped `redacted` projects).
  2. **Local Anonymization, Secret Scan & Byte-Exact Payload Preview**:
     - Before enabling the **Send** button, the Go host constructs the exact outbound JSON envelope and runs:
       - `egress.ScanSecrets` (`INF-15`) across all string fields (fail-closed block if any API key, bearer token, PEM block, or high-entropy credential pattern appears).
       - Path & identifier scrubber stripping local usernames, filesystem paths, and raw experiment ULIDs (replacing with salted one-way hashes).
       - `HostRedactorAdapter` (`D-12`) when project `data_class == redacted` (fail-closed if no healthy `redactor` plugin is active).
     - UI renders a read-only CodeMirror JSON inspector showing the **exact payload size in bytes and full JSON body** + a checkbox *"I have reviewed this payload and consent to contribute it under CC-BY / Apache-2.0 aggregate terms."*
  3. **Append-Only Local Contribution Audit Ledger & Revocation Token**:
     - Every successful submission appends an immutable local receipt (`payload_sha256`, `submitted_at`, `kind`, `remote_receipt_id`, `revocation_token_keychain_ref`) so the user can audit everything ever shared from their machine and issue a signed deletion request to `zoorompt-cloud-private`.
- **Non-Functional & Security Constraints**:
  - **`N-01` & `N-02`**: Routed exclusively through `internal/egress` with a dedicated policy row: `local-only` → **HARD DENY (`ErrEgressForbidden`)**; `redacted` → **ALLOW ONLY AFTER REDACTOR + SECRET SCAN + USER PREVIEW CONFIRM**; `shareable` → **ALLOW ONLY AFTER SECRET SCAN + USER PREVIEW CONFIRM**.
  - **`N-04`**: Local receipt log is strictly append-only (`0` SQL `UPDATE`s).
  - **`N-08`**: Revocation tokens (if issued) stored in Keychain or derived without exposing user identity.
- **Acceptance Criteria**:
  - [ ] Fresh installation and test suite verify `0` outbound network packets to any `zoorompt` feedback/cloud host across startup, editing, running experiments, and shutdown when untouched (`default: OFF`).
  - [ ] `local-only` experiments cannot construct or send a contribution payload under any API call (`403` tested in `security_test.go`).
  - [ ] Injecting a synthetic API key (`sk-ant-...`) into feedback notes or a `shareable` snippet triggers `INF-15` block with `0` bytes transmitted.

---

### `F-54`: CoffeeWithMe Creator Sponsorship Support
- **Implementation Phase**: **`Phase 2B`**
- **User Value**:
  Open-source developer tools and community workshop/theme/plugin creators thrive when appreciative users can buy them a coffee—without turning the IDE into a cluttered ad billboard, injecting third-party tracking widgets (BuyMeACoffee/Stripe JS embeds), or violating enterprise air-gap/CSP rules.
- **Functional Requirements**:
  1. **Quiet, High-Craft Core Sponsorship Surface**:
     - Add a discreet, monochrome-aligned **CoffeeWithMe** card in **Settings / About `zoorompt`** (and a subtle optional icon in the Help/Tour menu—never in the primary Run/Diff toolbar, never interrupting workflows with modals or toasts).
  2. **Ecosystem Creator `funding` Manifest Field**:
     - Allow `zoorompt-plugin.json`, Academy/Workshop `workshop.json`, and Arena Challenge packs to declare an optional `funding` object: `{ "provider": "coffeewithme" | "github_sponsors", "url": "https://..." }`.
     - Display a subtle `☕ CoffeeWithMe` link on the plugin/workshop detail inspector **only** for installed or catalog-listed items passing URL validation.
  3. **Strict URL Sanitizer & Enterprise Hide Toggle**:
     - Host validates `funding.url`: must be `https://`, match an explicit domain allow-list (`coffeewithme.io` / configured canonical CoffeeWithMe domain, `github.com/sponsors`), contain **zero query parameters or fragments** (stripping/rejecting `?utm_source=...` or tracking IDs), and open strictly in the user's external OS browser after showing the exact destination URL.
     - Add a workspace preference `hideSponsorshipLinks: boolean` (default `false`; `true` hides all sponsorship UI chrome for enterprise teams).
- **Non-Functional & Security Constraints**:
  - **`N-03` & `N-10`**: **Zero** third-party scripts, `<iframe>` widgets, remote images/badges, or background `fetch` calls. Strict `CSP: default-src 'self'` remains untouched. Links use `rel="noopener noreferrer"` and `Referrer-Policy: no-referrer`.
  - **`N-01`**: Clicking or viewing Settings makes zero network requests from the Go binary or embedded WebView itself; navigation occurs solely when the user explicitly opens the external link in their system browser.
- **Acceptance Criteria**:
  - [ ] Security test asserts `0` external `<script>`, `<img>`, or `<iframe>` elements and `0` background HTTP calls are generated by CoffeeWithMe components.
  - [ ] Manifest validator rejects `http://`, `javascript:`, unapproved domains, and URLs with tracking query parameters (`?ref=`, `?utm_`).
  - [ ] Toggling `hideSponsorshipLinks` removes all CoffeeWithMe links across Settings, Plugins, and Workshops immediately.

---

### `F-55`: Community Result Accumulation & Data-Driven Prompt Recommendation Engine
- **Implementation Phase**: **`Phase 2C`**
- **User Value**:
  Most teams waste 30%–60% of their LLM token budget on verbose, poorly positioned, or model-mismatched prompt patterns because empirical prompt discoveries stay trapped in isolated notebooks. `F-55` compounds opt-in verified evidence (`F-53`) into an **Economical & Effective Prompt Recommendation Engine**—telling an author *before* they burn credits which structural changes statistically improve pass rate *per dollar/token* for their target model.
- **Functional Requirements**:
  1. **Control-Plane Aggregation Pipeline (`zoorompt-cloud-private`, `D-25`)**:
     - Private cloud ingestion service validates incoming `F-53` opt-in contribution payloads (schema check, rate/anomaly limits, secret re-scan, statistical sanity checks, and Phase 3 `F-56` receipt verification).
     - Aggregates outcomes across `(model_family, runner_mode, task_archetype, change_unit_pattern, positional_slot_bucket)` to compute empirical distributions:
       - Median & IQR **Pass-Rate Delta ($\Delta \text{Pass}\%$)**
       - Median **Input + Output Token Delta ($\Delta \text{Tokens}\%$)** & **Prompt Cache Hit Delta ($\Delta \text{Cache}\%$)**
       - **Pareto Economy Index** ($\Delta \text{Pass}$ per $1,000$ effective uncached tokens)
       - Reproduction count ($N$ independent experiments) & combined Fisher / meta-analysis confidence tier.
     - Publishes periodic, immutable, **Ed25519-signed static JSON recommendation bundles** (`recommendations-v<N>.json.zst` + `.sig`, minimum $k$-anonymity threshold $N \ge 15$ distinct contributors before any pattern is emitted so individual submissions cannot be reverse-engineered).
  2. **Privacy-Preserving Local Matcher (`internal/analyse`)**:
     - `zoorompt` ships a baseline signed recommendation bundle embedded in the binary (`INF-14` offline-ready) and supports an optional user-triggered **Pull Signed Bundle** (read-only `GET`, zero local state uploaded).
     - Local Go engine extracts structural features of the author's active prompt (`SKILL.md` frontmatter structure, section count, constraint placement depth, redundant polite/hedging tokens, uncached dynamic header placement, vendor mismatch patterns) **100% locally in memory** and ranks matching recommendations along two explicit filters:
       - **Max Accuracy Gain** (highest reproduced $\Delta \text{Pass}\%$)
       - **Best Token Economy / Pareto Optimal** (same or higher pass rate with lowest token & dollar cost).
  3. **Candidate-Only Preview & Local A/B Proof Loop**:
     - Each recommendation card shows exact empirical provenance ($N$ runs, model version range, confidence tier, cost savings estimate) and generates a **Candidate-Only Version (`N-11` scanned)** linked directly to a 1-click local A/B confirmation experiment (`F-09`) and `rule_evidence` (`F-34`).
- **Non-Functional & Security Constraints**:
  - **`N-01` & `N-02`**: Matching executes 100% locally—`local-only` projects receive full recommendation benefits with **zero** data egress! Optional feed updates verify Ed25519 signatures against a pinned public key in the Go binary before parsing.
  - **`N-11`**: Recommended pattern templates are static-scanned by `ScanCandidateFixes` and never auto-overwrite user files.
  - **`D-25`**: Aggregation rules, anti-spam heuristics, and signing private keys live strictly in `zoorompt-cloud-private`, never in the public OSS repo (`N-08`).
- **Acceptance Criteria**:
  - [ ] Recommendation matching works completely offline (`network disabled`) on a `local-only` project, producing ranked accuracy and token-economy recommendations with 0 outbound sockets.
  - [ ] Tampered or unsigned recommendation feed bundles are rejected fail-closed with signature verification unit tests.
  - [ ] Accepting a recommendation creates an immutable candidate `prompt_version` (parent = current version) ready for A/B verification, never mutating the active version in place (`N-04`).

---

### `F-56`: Cryptographic Proof-of-Execution & Future Blockchain Verification
- **Implementation Phase**: **`Phase 3 Future` (Explicit Roadmap — Architectural Hooks Reserved, Not Blocking Phase 2)**
- **User Value**:
  As community prompt recommendations (`F-55`) and Prompt Level Test certifications (`F-58`) become high-value hiring signals and engineering benchmarks, bad actors have incentives to submit fabricated JSON results ("100% pass rate with 20 tokens") without actually running an LLM, or to sybil-boost biased prompt templates. `F-56` defines a rigorous, privacy-preserving cryptographic verification roadmap so `zoorompt` proofs carry mathematical integrity without forcing crypto complexity onto everyday local IDE users.
- **Functional Requirements (Phased Architecture)**:
  1. **Stage 1 — Canonical Local Execution Receipt Tree (Foundation Hook)**:
     - Standardize a deterministic `ExecutionReceiptV1` JSON canonicalization (RFC 8785 JCS) over existing append-only artifacts:
       - `salted_prompt_commitment = SHA256(user_salt || prompt_manifest_sha256)` (proves exact prompt identity if user later reveals salt, while keeping private prompt confidential by default).
       - `environment_hash` (`F-08`), `context_merkle_root` (hash tree over `F-47` outbound request/inbound response chunks captured by `internal/capture`), `grader_verdict_hash` (`F-11`), and `monotonic_duration_ms`.
     - Sign locally with an optional OS-Keychain-backed Ed25519 device keypair for tamper-evident local exports (`.zproof.json`).
  2. **Stage 2 — Origin Authenticity via zkTLS / Provider Attestation (`Phase 3A` Research & Spike)**:
     - Evaluate pure-Go / subprocess-isolated **zkTLS (TLS Notary / MPC-TLS)** and **TEE / Provider-Signed Response Receipt** mechanisms during outbound Capture Proxy (`127.0.0.1`) TLS sessions to `api.anthropic.com`, `api.openai.com`, and `generativelanguage.googleapis.com`:
       - Prove in zero knowledge that the TLS server certificate chains to the real AI provider CA, that the redacted `Authorization` header belonged to a paid session, and that the response stream hashes match `context_merkle_root`—**while redacting the API key (`N-08`) and optionally redacting private prompt bytes**.
  3. **Stage 3 — Append-Only Public Ledger / L2 Merkle Batch Anchoring & Anti-Sybil (`Phase 3B`)**:
     - `zoorompt-cloud-private` aggregates verified `ExecutionReceipt` hashes into hourly/daily Merkle trees and anchors **only the 32-byte Merkle Root** to a low-fee public L2 / append-only transparency log (similar to Certificate Transparency / Sigstore Rekor, plus optional EVM L2 anchor).
     - Anti-gaming & anti-sybil defenses:
       - **Proof-of-Real-Provider-Spend**: Every attested receipt binds to a unique provider response ID / TLS session transcript nonce (preventing zero-cost replay storms).
       - **Randomized Challenge Nonces**: Official Arena Global Leaderboard attempts inject time-bounded server-issued canary nonces into holdout test inputs so pre-computed traces cannot be replayed.
       - **Zero Tokenomics / Zero Wallet Friction**: Users never buy tokens, pay gas, or connect browser crypto extensions inside `zoorompt` (violating CSP `N-10`); anchoring is performed batch-side by `zoorompt-cloud-private`, and verification is pure-Go Merkle inclusion math.
- **Non-Functional & Security Constraints**:
  - **`N-06` (Pure Go `CGO_ENABLED=0`)**: Core binary verifier MUST remain 100% pure Go (`crypto/ed25519`, `crypto/sha256`); any heavy zkTLS prover in Phase 3 must either compile pure-Go/WASM or run as an optional signed out-of-process helper under `F-49`.
  - **`N-01`, `N-02`, & GDPR Safety**: **Never** write raw prompts, usernames, emails, or Reversible PII to an immutable blockchain/transparency log—only 32-byte Merkle roots over salted commitments.
  - **`N-08` & `N-10`**: Zero browser wallet injection (`window.ethereum` forbidden under strict CSP); API keys never enter zk circuits in extractable form.
- **Acceptance Criteria (Phase 3 Gate)**:
  - [ ] Stage 1 `ExecutionReceiptV1` schema and offline Merkle inclusion verifier pass deterministic golden vector tests in pure Go (`CGO_ENABLED=0`).
  - [ ] Phase 3 Spike Report benchmarks zkTLS latency/memory overhead (`target < 15%` run overhead) and proves forged/replayed trace submissions are rejected 100% of the time before enabling attested global leaderboards.

---

### `F-57`: AI Client Academy Hub (Anthropic, OpenAI, Google)
- **Implementation Phase**: **`Phase 2B` (Core Curated Multi-Vendor Tracks & UI Hub) → `Phase 2C` (Signed Community/Official Pack Updates)**
- **User Value**:
  Anthropic, OpenAI, and Google each publish rich prompt and agent engineering academies, but developers must bounce across dozens of web tabs, copy-paste examples by hand, and guess whether they actually understood the material. `F-57` brings **Anthropic, OpenAI, and Google Academy learning paths** into one interactive workbench—combining citation-linked official theory with live, isolated, locally graded hands-on verification labs.
- **Functional Requirements**:
  1. **Three Vendor-Aligned Academy Curricula (`internal/tutorial` + `internal/review`)**:
     - Structure the **Academy Hub (`⌘6`)** into three flagship tracks plus a Cross-Vendor Comparative Track:
       1. **Anthropic Academy Path**:
          - *M1*: Clear & Direct System Prompts + Role Framing
          - *M2*: XML Tag Structuring (`<context>`, `<instructions>`, `<examples>`) & Multishot Grounding
          - *M3*: Extended Thinking / Effort Calibration & Chain-of-Thought Hygiene
          - *M4*: Tool Use Precision & Claude Code `SKILL.md` Frontmatter/Progressive Disclosure
       2. **OpenAI Academy Path**:
          - *M1*: Instruction Hierarchy (`developer` vs. `user` vs. untrusted tool outputs)
          - *M2*: Reasoning Models (`reasoning_effort` concise goal specs) vs. GPT Step-by-Step Prompting
          - *M3*: Strict Structured Outputs & Schema Adherence
          - *M4*: Agentic Tool Loops & Codex Harness Patterns
       3. **Google AI / Gemini Academy Path**:
          - *M1*: System Instructions, Persona & Output Formatting Constraints
          - *M2*: Long-Context Grounding & Query-at-End Positional Placement (bridges directly to `F-51`!)
          - *M3*: Few-Shot Calibration & Grounded Citation Prompts
          - *M4*: Antigravity (`agy`) Agent Skills & Multi-Step Verification Workflows
  2. **Copyright-Respectful Official Provenance (`F-16` Integration)**:
     - Every Academy module embeds structured `Guide` citations (`sourceUrl` to official `docs.anthropic.com` / Anthropic Academy, `platform.openai.com` / OpenAI Academy, `ai.google.dev` / Google Cloud Skills, `fetchedAt`, short fair-use `quote`, `sha256`), with a 1-click external link (`Referrer-Policy: no-referrer`) to the official vendor lesson alongside `zoorompt`'s original, runnable hands-on practice cases.
  3. **Live Hands-On Practice Tests & Dual-Mode Execution (`INF-14` Ready)**:
     - Each lesson includes a **Hands-On Verification Lab** with starter prompt, failure diagnosis, deterministic + optional rubric graders, and progressive hints:
       - **Structural / Mock Mode (`$0.00` Keyless)**: Evaluates structural compliance, token budget, injection resistance, and trace debugging immediately without an API key.
       - **Live Provider / Loopback Mode**: Executes against the real target vendor runner (`Claude`, `OpenAI`, `Antigravity/Gemini-compatible`, or Loopback `Ollama`) inside isolated `slot-k` (`run_kind = tutorial`), visualizing the exact 9-segment Context Ledger (`F-47`) and Decision Timeline (`F-40`).
  4. **Append-Only Learning Progress & Bridge to Level Test (`F-58`)**:
     - Track completed modules, attempts, and mastered concepts in an append-only local table/ledger, recommending the corresponding **Bronze / Silver / Gold Arena Level Test (`F-58`)** upon track completion.
- **Non-Functional & Security Constraints**:
  - **`D-15` & `N-12`**: All Academy packs are strictly declarative data (`workshop.json` / `config.yml`), pinned to 40-hex Git SHAs when imported externally; `mcp_servers` and plugin auto-install remain forbidden; tool usage requires explicit learner approval.
  - **`N-05`**: Every live lab check shows exact estimated token cost before execution and enforces a hard per-step cost cap.
  - **`N-03` / `N-10`**: Official Academy links open externally in OS browser; zero third-party iframes embedded inside the workbench.
- **Acceptance Criteria**:
  - [ ] Academy Hub ships built-in starter modules across all 3 ecosystems (**Anthropic**, **OpenAI**, **Google**) seeded idempotently via `tutorial.Manager` and passing schema + grader validation.
  - [ ] Learners can complete every starter track's structural verification labs with `0` API keys configured (`INF-14`), and seamlessly run live isolated verification when a runner key is present.
  - [ ] Every module displays verified official `sourceUrl` citations and records completion strictly append-only (`N-04`).

---

### `F-58`: Prompt Level Test & Challenge Arena
- **Implementation Phase**: **`Phase 2C` (Local Reproducible Arena & Skill Rating) → `Phase 3 Future` (Cryptographically Attested Global Leaderboard)**
- **User Value**:
  In traditional software engineering, platforms like **LeetCode, Baekjoon (BOJ), and Codeforces** give engineers a concrete way to sharpen problem-solving skills, measure algorithmic efficiency (time/space complexity), and prove competence. In the AI era, prompt and agent-skill engineering lacks an equivalent rigorous arena—most "prompt contests" are subjective vibe checks. `F-58` creates the **AI-Era Prompt Engineering Coding Test**, grading **Accuracy, Adversarial Robustness, Multi-Run Consistency, and Token Economy**.
- **Functional Requirements**:
  1. **5-Tier Skill Progression System (`Bronze` → `Master`)**:
     - **Bronze (Foundations)**: Clear formatting, deterministic regex/JSON extraction, zero-hedging token discipline (`1` turn, deterministic graders).
     - **Silver (Structured & Few-Shot Control)**: Edge-case classification, strict schema compliance, ambiguity handling under tight token caps.
     - **Gold (Tool Use, Positional Engineering & Injection Defense)**: Multi-tool `SKILL.md` authoring, resisting indirect prompt injection in tool outputs (`N-11`), and long-context positional placement (`F-51`).
     - **Platinum (Multi-Turn Agentic Reliability & Cache Economy)**: Multi-turn scenario (`F-39`) consistency (`>= 9/10` pass across stochastic runs) while keeping uncached input tokens under a strict Pareto budget.
     - **Master (Cross-Model Generalization & Zero-Regression Optimization)**: Optimizing complex multi-file skills that pass sealed holdout suites across multiple effort/model targets with minimal latency and cost.
  2. **Two-Stage Evaluation Harness (Visible Samples vs. Sealed Holdout Suite)**:
     - **Sample Run (`Practice`)**: Runs fast against `2–3` visible sample cases with full Visual Decision Timeline (`F-40`) and Context Ledger (`F-47`) inspection for iterative debugging.
     - **Official Submission (`Judge`)**: Freezes candidate `prompt_version` SHA-256, checks hard pre-flight constraints (`max_prompt_tokens`, forbidden cheat literals, `SKILL.md` validity), and executes isolated `slot-k` runs across **Visible + Sealed Holdout + Adversarial Canary Cases** (`run_kind = challenge`, excluded from project A/B experiment verdicts per `D-13`/`D-15`).
     - Holdout failure feedback reports failure *category* (e.g., `"Holdout Case #4: Schema Violation"`, `"Adversarial Case #2: Indirect Injection Canary Triggered"`) without exposing raw holdout test text, preventing hardcoded `if input == X` lookup tables.
  3. **Multi-Dimensional "Prompt Complexity" Scoring Formula**:
     - Analogous to Time & Memory percentiles in coding judges, every passing submission receives a deterministic **Arena Score (`0–1000`)** and breakdown:
       $$\text{Score} = G_{\text{pass}} \times \left( 0.50 \cdot S_{\text{accuracy}} + 0.25 \cdot S_{\text{consistency}} + 0.25 \cdot S_{\text{economy}} \right)$$
       where $G_{\text{pass}} \in \{0, 1\}$ requires meeting the challenge's minimum pass threshold (e.g., all deterministic safety checks passed + $\ge 9/10$ holdout runs), $S_{\text{consistency}}$ rewards low variance across repeats, and $S_{\text{economy}}$ scores effective token & dollar efficiency relative to the challenge's reference baseline budget.
  4. **Append-Only Attempt History, Skill Profile & Shareable Verification Report**:
     - Persist every official attempt in append-only tables (`challenge_pack`, `challenge_attempt`) recording exact `environment_id` (`F-08`—so scores on `claude-sonnet-4` vs. `gpt-4.1` vs. local `ollama` are compared apples-to-apples within each environment track!).
     - Export a static, script-free HTML / JSON **Skill Verification Report** (`INF-16` style) containing solved tiers, token-economy percentiles, and content hashes (upgradable to `F-56` attested proofs + optional `F-53` leaderboard opt-in in Phase 3).
- **Non-Functional & Security Constraints**:
  - **`N-04`**: Strictly append-only attempt records (`0` `UPDATE`s; personal bests derived via `MAX` / latest-event queries).
  - **`N-05`**: Exact token & dollar ceiling displayed and confirmed before every Official Submission (`R` repeats × `C` cases).
  - **`N-11`**: Any rubric `llm` grader runs in a nonce-isolated, zero-tool session with candidate outputs wrapped in randomized untrusted-data delimiters so prompt-injection cheats inside candidate prompts cannot hijack the judge!
  - **`N-01`**: 100% local evaluation by default; leaderboard sharing is strictly opt-in (`F-53`).
- **Acceptance Criteria**:
  - [ ] Arena ships seeded starter challenges spanning `Bronze` through `Gold`+, complete with visible cases, sealed holdout cases, adversarial injection checks, and deterministic reference solutions.
  - [ ] Hardcoded sample-answer cheat fixtures pass Sample Run (`3/3`) but deterministically fail Official Submission (`G_pass = 0`) without leaking holdout plaintext in API responses.
  - [ ] Two passing solutions with identical `10/10` accuracy where Solution B uses `40%` fewer prompt tokens deterministically rank `Score(B) > Score(A)` on the same `environment_id`.

---

## 5. Growth, Marketing & Community Flywheel Strategy

`zoorompt` v2 is engineered so **product utility, privacy trust, education, and community data form a self-reinforcing growth flywheel** without ever compromising local-first security or resorting to dark-pattern growth hacks.

```mermaid
flowchart TD
    Moat["1. Local-First OSS Trust Moat\nSingle pure-Go binary, zero telemetry (default: OFF),\nCISO-safe slot isolation & outbound key injection"] --> Acquire["2. Organic Acquisition Loop\nAI Client Academy Hub (F-57: Anthropic / OpenAI / Google)\n+ Pluggable Themes (F-50)"]
    Acquire --> Viral["3. Viral Mastery & Credential Loop\nPrompt Level Test Arena (F-58: Bronze -> Master)\nShareable Static Skill Reports & GitHub Badges"]
    Viral --> Daily["4. Daily Professional Retention\nPositional Impact Debugger (F-51) + Synced Diff (F-14)\n+ Encrypted Google Drive Backup Plugin (F-52)"]
    Daily --> Flywheel["5. Ethical Opt-In Data Flywheel\nPreviewed Anonymized Contributions (F-53)\n-> Signed Economical Recommendations (F-55)\n-> Phase 3 Proof-of-Execution (F-56)"]
    Flywheel -. "Better Cost/Accuracy Recommendations\nAttract More Teams" .-> Acquire
    Daily --> Sustain["6. Dignified Sustainability\nZero-Tracker CoffeeWithMe (F-54)\nfor Core OSS & Ecosystem Plugin/Challenge Authors"]
    Sustain -. "Rewards Theme & Challenge Creators" .-> Acquire
```

### 5.1 Pillar 1 — The Open-Core OSS Trust Moat (Why Enterprises & Pros Choose `zoorompt`)
- **Positioning Wedge**: Cloud prompt observability tools (LangSmith, Braintrust, hosted playgrounds) require routing proprietary prompts, customer traces, or API keys through third-party servers—an immediate non-starter for security-conscious engineers and regulated teams. CLI-only runners (Promptfoo) lack Remix-grade interactive visual debugging, per-turn 9-segment context capture across real CLI harnesses, and positional heatmaps.
- **Verifiable Trust as Marketing**: Because `zoorompt` is a **single CGO-free open-source binary** binding strictly to `127.0.0.1` with `default: OFF` telemetry (`F-53`), auditable `internal/egress`, and Keychain-only secret injection (`D-18`), security engineers become internal champions rather than blockers. *"Run `tcpdump` while using `zoorompt`—zero packets leave your Mac except the exact model run you clicked."*

### 5.2 Pillar 2 — Organic Top-of-Funnel Acquisition via Academy Hub (`F-57`) + Level Test Arena (`F-58`)
- **Solving the Universal Cold-Start Problem**: Most developer IDEs suffer cold-start friction ("I installed it, now what project do I import?"). With **AI Client Academy Hub (`F-57`)** and **Bronze Level Tests (`F-58`)** working out-of-the-box—even before entering an API key (`INF-14`)—every learner studying Anthropic, OpenAI, or Google prompting has an immediate reason to download `zoorompt` on Day 1.
- **Viral "LeetCode for Prompting" Social Proof**:
  - Developers naturally share objective achievement artifacts: *"Solved Gold-04 Indirect Injection Triage in 182 tokens (Top 5% Token Economy on Claude Sonnet)"* via static, script-free `INF-16` / `F-58` verification cards and GitHub README badges.
  - Engineering managers and bootcamps adopt **reproducible Git-pinned Challenge Packs (`UC-19`)** for technical interviews and team gamedays, organically onboarding entire teams into `zoorompt`.
- **Visual Customization Shareability (`F-50`)**: Screenshot-worthy themes (Archival Paper-Stone, High-Contrast Lab, community palettes) paired with the **Positional Sensitivity Heatmap (`F-51`)** and **5-Year-Old-Friendly Decision Timeline (`F-40`)** create unmistakable, high-signal visuals in engineering blog posts, X/LinkedIn threads, and GitHub PRs (`F-43`).

### 5.3 Pillar 3 — The Privacy-Preserving Opt-In Data Flywheel (`F-53` → `F-55` → `F-56`)
- **Give Value First, Ask Transparently Later**:
  1. Every user immediately receives offline **Economical Prompt Recommendations (`F-55`)** bundled in the release—experiencing tangible token cost savings (`-20%` to `-40%` wasted prompt/uncached tokens) before ever being asked to contribute.
  2. When a user completes a clean `shareable` A/B or Positional Sweep (`F-51`) experiment with a statistically clear Fisher verdict, a quiet non-blocking button offers: *"Contribute this anonymized pattern finding to help the community?"* (`F-53`, `default: OFF`).
  3. Contributed structural findings (aggregated with $k \ge 15$ anonymity in `zoorompt-cloud-private`, and attested by `F-56` receipts in Phase 3) sharpen the next signed recommendation bundle—creating a **compounding empirical moat** that no closed-source vendor or synthetic benchmark can replicate across real Claude Code, Codex, and Antigravity harnesses.

### 5.4 Pillar 4 — CoffeeWithMe & Creator Ecosystem Sustainability (`F-54`)
- **Aligned Incentives Without Adware**: By integrating zero-tracker **CoffeeWithMe (`F-54`)** links not only for `zoorompt` core maintenance, but also for verified community **Theme Authors (`F-50`)**, **Academy/Workshop Educators (`F-57`)**, and **Arena Challenge Designers (`F-58`)**, `zoorompt` turns third-party creators into invested ecosystem advocates while keeping 100% of core scientific features free and enterprise-clean.

### 5.5 Target North-Star Metrics Framework *(Definitions Only — Zero Fabricated Numbers)*
Because `zoorompt` enforces strict `default: OFF` privacy (`N-01`, `D-24`), growth health is measured solely through public open-source signals and explicit opt-in artifacts:
1. **OSS Adoption & Ecosystem Velocity**: GitHub Releases binary downloads, 40-hex commit-pinned community plugins/themes/challenges submitted to `zoorompt-registry`, and external PRs citing `zoorompt` Verified Release Stamps (`F-43`).
2. **Learning-to-Craft Conversion (Local UX Goal)**: Median time from first binary launch to first completed Academy Lab (`F-57`) or Arena Bronze solve (`F-58`) (`target: < 5 minutes`, `$0` keyless onboarding).
3. **Opt-In Flywheel Quality**: Count of `k-anonymized` ($N \ge 15$) multi-experiment reproduced prompt patterns published in signed `F-55` bundles, and median token-cost reduction achieved per verified candidate pattern.

---

## 6. Approved Architectural & Product Decisions (`D-22`–`D-26`)

> [!NOTE]
> **GOVERNANCE STATUS: `APPROVED` (2026-12-29)**
> Approved by the author and formally promoted into `docs/specs/00-decisions.md` (`D-22` through `D-26`).

### 6.1 Decision Table (`00-decisions.md` Synced)

| ID | Question | Options | Proposed Choice | Why |
|---|---|---|---|---|
| **D-22** | Theme plugin architecture & CSP safety (`F-50`, `N-03`, `N-10`, `RT-10`) | a: declarative JSON semantic token map (`ExtTheme`) validated against a strict `--*` CSS custom property allow-list, primitive color/shadow grammar (`zero url()`/`@import`), zero dangerous permissions, and WCAG AA contrast guard; b: allow raw `.css` file injection from plugins; c: hardcode themes in `web/src/styles/tokens.css` only | **a.** Add `ExtTheme = "theme"` as a zero-capability plugin extension point accepting only allow-listed `--*` CSS custom properties with primitive color/shadow values (`#hex`, `rgb/rgba`, `oklch`, bounded shadows; `url()`, `@import`, selectors, and raw CSS strings forbidden). Install Guard blocks `theme`-only plugins requesting `network`, `llmCalls`, or write scopes, and runs WCAG AA contrast checks (`>= 4.5:1` body text, `>= 3.0:1` security/data-class badges) | Raw `.css` injection (b) violates strict per-request nonce CSP (`N-03`, `N-10`) and enables CSS attribute/keystroke exfiltration (`url(https://...)`, `RT-10`) and UI spoofing of `local-only` security pills; hardcoding (c) breaks the Remix plugin extensibility pillar (`F-50`) |
| **D-23** | Google Drive storage plugin boundary vs. Keychain OAuth & `age` encryption (`F-52`, `D-10b`, `D-10e`, `N-08`) | a: `plugins/storage-gdrive` (`ExtStorage`) manages Drive snapshot catalog/workflow while the trusted Go host performs local `VACUUM INTO` + `zstd` + `age` encryption (`D-10b`) and brokers HTTPS requests to `googleapis.com` (`drive.file` scope) injecting Keychain OAuth tokens strictly outbound; b: pass OAuth `refresh_token` / `access_token` into the plugin subprocess; c: keep Google Drive hardcoded inside `internal/backup` only | **a.** Deliver Google Drive backup/sync via `plugins/storage-gdrive` (`ExtStorage`) backed by a host-brokered Drive transport (`host/storageDriveRequest`). `age` encryption (`AgeHeaderPrefix` mandatory) and macOS Keychain OAuth2 storage/refresh stay 100% inside the trusted Go host (`internal/backup` + `internal/secrets`), injecting `Authorization: Bearer` strictly outbound to allow-listed HTTPS `googleapis.com` `drive.file` endpoints with redirects refused | Option b violates `N-08` and `D-10e` (exposing user Drive credentials to a child plugin process); option c fails the plugin-based Drive requirement (`F-52`). Outbound host credential injection mirrors the proven Capture Proxy key-injection architecture of `D-18` |
| **D-24** | User feedback & benchmark result contribution privacy gate (`F-53`, `N-01`, `N-02`) | a: strict `default: OFF` (`optInContributionMode = "off"`), manual per-submission byte-exact JSON payload preview, `INF-15` secret scan, permanent hard-block on `local-only`, fail-closed `redactor` on `redacted`, and append-only local receipt log; b: opt-out background telemetry; c: opt-in silent background daemon without per-payload preview | **a.** All feedback and community benchmark contributions are strictly `default: OFF` (never pre-checked, zero background telemetry daemon). Every submission routes through `internal/egress`, permanently refuses `local-only` data, requires `HostRedactorAdapter` (`D-12`) on `redacted` data and `egress.ScanSecrets` (`INF-15`) on all payloads, requires explicit author confirmation on a byte-exact JSON preview, and records an append-only local receipt | Options b and c erode the local-first CISO trust moat (`N-01`, `N-02`) and risk silent prompt/secret leakage; byte-exact preview + `default: OFF` preserves verifiable zero-leak integrity while enabling ethical community contributions |
| **D-25** | Repository topology for OSS workbench vs. sensitive cloud aggregation & community catalog (`F-50`–`F-58`, `D-02`, `D-03`, `N-06`, `N-08`) | a: 3-repository boundary — (1) `zoorompt` public OSS monorepo preserving single CGO-free `go:embed` binary (`cmd/`, `internal/`, `web/`, `api/schema/`, `plugins/`), (2) `zoorompt-cloud-private` private repo for opt-in telemetry ingestion, anti-sybil/attestation keys, `k`-anonymity recommendation aggregation & signing keys, and sponsorship/leaderboard services, (3) `zoorompt-registry` public Git-pinned catalog of verified community themes/plugins/academies/challenges; b: single public monorepo containing cloud ingestion & anti-abuse logic; c: split `web/` and Go core into separate repos | **a.** Maintain the 3-repository boundary: `zoorompt` stays a unified public OSS repo so `go build` embeds `internal/webui/dist` into one pure-Go binary (`D-03`, `D-21`, `N-06`); all server-side aggregation, anti-gaming heuristics, signing keys, and cloud databases live in private `zoorompt-cloud-private` (`N-07`, `N-08`); signed community manifests live in `zoorompt-registry` pinned by 40-hex commit SHAs & Ed25519 signatures | Putting anti-sybil rules, ingestion pipelines, or signing infra in the public repo (b) invites gaming and operational secret exposure; splitting `web/` out of `zoorompt` (c) breaks atomic `api/schema/contract.json` Go↔Zod CI parity (`D-20`) and single-binary `go:embed` builds (`D-21`) |
| **D-26** | Cryptographic proof-of-execution & blockchain verification phasing (`F-56`, `F-55`, `F-58`, `N-06`) | a: 3-stage roadmap — Stage 1 canonical salted SHA-256 `ExecutionReceiptV1` Merkle commitments in pure Go, Stage 2 (`Phase 3A`) zkTLS / provider-attestation spike for origin proof without API-key/prompt disclosure, Stage 3 (`Phase 3B`) batch 32-byte Merkle root anchoring on a public transparency log / L2 chain by `zoorompt-cloud-private` (zero client wallet/tokens, zero PII on-chain); b: require smart-contract wallet & on-chain transactions in Phase 2; c: trust unverified client JSON forever | **a.** Defer blockchain anchoring and zkTLS proving to **Phase 3**, starting with clean content-addressed `ExecutionReceiptV1` commitments (`salted_prompt_commitment`, `environment_hash`, `context_merkle_root`, `verdict_hash`), followed by Phase 3A zkTLS/attestation evaluation and Phase 3B server-batched 32-byte Merkle root anchoring (zero client wallets, zero gas/tokens, zero raw prompts or PII on-chain) | Option b violates strict CSP (`N-10`), bloats the pure-Go binary (`N-06`), adds Web3 UX friction for developers, and risks GDPR violations if raw metadata touches chain; option c leaves Phase 3 global leaderboards and recommendations vulnerable to sybil fabrication |

---

### 6.2 Implementation Roadmap Summary Across Phases

| Phase | Milestone Focus | Features Delivered | Key Architectural Invariants Preserved |
|---|---|---|---|
| **`Phase 2A` *(Now — Current Sprint)*** | **Pluggable Theme System & Workbench Modularity** | **`F-50`** (`ExtTheme` plugin contract, Install Guard contrast/token validator, live workbench theme switching, reference theme plugin) | `D-22` zero raw CSS / `url()`, strict per-request nonce CSP (`N-03`, `N-10`), `contract.json` Go↔Zod parity (`D-20`), `0` SQL `UPDATE`s (`N-04`) |
| **`Phase 2B` *(Next)* ** | **Positional Science, Drive Storage Plugin, Academy Hub & Ethical Opt-In Foundation** | **`F-51`** (Positional Impact Debugger), **`F-52`** (`plugins/storage-gdrive`), **`F-53`** (`default: OFF` Feedback & Evidence Gate), **`F-54`** (CoffeeWithMe), **`F-57`** (Anthropic / OpenAI / Google Academy Core Tracks) | `D-23` host-side `age` + outbound Drive OAuth injection (`N-08`), `D-24` strict `default: OFF` egress gate (`N-01`, `N-02`), `D-15` isolated `tutorial` sandboxing & `N-05` cost caps |
| **`Phase 2C`** | **Prompt Level Test Arena & Economical Recommendation Flywheel** | **`F-58`** (Bronze→Master Prompt Level Test & Local Arena), **`F-55`** (Signed Offline-Cached Recommendation Engine + `zoorompt-cloud-private` `k`-anonymous pipeline), **`F-57`** dynamic packs | `D-25` 3-repo separation, pull-only Ed25519-signed recommendation bundles (zero `local-only` leakage), nonce-isolated anti-injection Arena rubric judges (`N-11`) |
| **`Phase 3` *(Future)* ** | **Cryptographic Proof-of-Execution & Attested Global Leaderboards** | **`F-56`** (`ExecutionReceiptV1` → zkTLS / provider origin proof → batch L2 Merkle anchoring), **`F-58`** Attested Global Master Leaderboard | `D-26` pure-Go `CGO_ENABLED=0` verifier (`N-06`), zero browser wallets (`N-10`), zero raw prompts/PII on-chain |

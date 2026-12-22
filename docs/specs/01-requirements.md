# zoorompt requirements

Status: draft for review (updated 2026-12-22). Source: [`inputs/2026-12-13-user-requirements.md`](inputs/2026-12-13-user-requirements.md)
(R1 to R11 are its numbered considerations, P is its plugin follow-up) and the Remix-aligned workbench,
visual decision-flow debugging, session context ledger, plugin security review, and CISO threat
requirements (PM-1 to PM-7). Decisions are cited as `D-nn` from [`00-decisions.md`](00-decisions.md)
(`D-01`–`D-15` approved; `D-16`–`D-18` open for author approval).

## 1. Problem

A model's output changes with the wording, format, and structure of a prompt, even when the meaning
stays the same (R11). People who write skills and system prompts change sentences on intuition and
cannot say what a given sentence did or what exact context the model saw during a session.
Experiments that do measure it are run by hand, in sessions that other prompts can influence, and
their results are scattered across folders and lost.

zoorompt lets an author:

1. author, pre-flight validate, and review a prompt or skill against layered guides for the model it targets,
2. iterate rapidly in an isolated playground and measure what a change between two versions does in a controlled, fresh A/B environment across agent clients and LLM APIs while recording the exact per-turn context sent to the LLM,
3. keep every version, context snapshot, run, trace, and result as append-only raw data that can be queried, compared via synchronized v1↔v2 prompt and result diffs, and debugged through a beginner-friendly visual time-series decision diagram,
4. analyse why a change had the effect it had, and turn that into the next candidate version to test,
5. extend safely through standardized plugins protected by a security guard and review system, and package/publish verified `shareable` prompts/skills to GitHub with provenance and live verification,
6. learn and teach model-specific prompt engineering through interactive graded tutorials built from real experiments.

## 2. Users

| User | Needs |
|---|---|
| Author (first user) | Writes prompts and skills; audits session context; debugs LLM decisions visually; wants evidence for each sentence before adopting, publishing, and installing it; reviews and approves plugins safely |
| Plugin author | Adds checks, guides, analysis lenses, runners, graders, storage, or redactors that pass security review without changing the core |
| Learner / Team member | Learns model-specific prompt/skill engineering through interactive graded workshops and verified A/B case studies |
| Reader (later, cloud) | Looks at shared experiments, diffs, timelines, and analyses read-only without running anything |

## 3. Terms

| Term | Meaning |
|---|---|
| Prompt version | An immutable snapshot of a prompt or a skill folder, identified by the SHA-256 hash of its raw-byte manifest |
| Change | The pair (version A, version B) being compared |
| Change unit | One difference inside a change: kind (`add`, `remove`, `modify`, `reorder`, `format`) and scope (`word`, `sentence`, `structure`) |
| Case | One test input: the user message (or multi-turn scenario), input files, and the graders that judge the run |
| Scenario | A recorded multi-turn sequence of user messages and optional mocked tool results that can be replayed deterministically across versions |
| Grader | A check on one run: file exists, regex on a file or reply, a behaviour in the trace, an LLM judgement, or a grader plugin |
| Arm | One side of an experiment, A or B |
| Run | One fresh session of one arm on one case (`experiment`), a quick trial (`exploratory`), or a tutorial check (`tutorial`) |
| Experiment | A change, a run environment, a set of cases, runs per case, cost cap, and criteria written before the first run |
| Run environment | Everything about a run except the prompt: harness and its version, harness mode (`D-04`), auth mode (`D-09`), model, effort, tools, settings |
| Context snapshot (Turn context) | The exact outbound data loaded into the LLM context per turn (system prompt, tool schemas, messages, injected skills/files, tool results, token breakdown), recorded with credentials stripped (`F-47`) |
| Decision timeline | A chronological, plain-language visual flowchart of a run (`Context Loaded → LLM Decision → Skill/Tool Action → Observation → Final Answer`) with click-to-inspect details and A/B divergence highlighting (`F-40`) |
| Behaviour event | Something the model did, read from the trace (9 normalized kinds: `tool_call`, `tool_result`, `command`, `file_read`, `file_write`, `permission_denied`, `install_attempt`, `network_attempt`, `skill_load`) |
| Guide | Advice on writing prompts, in layers: `common`, `vendor`, `model`. Each entry has a source URL, fetch date, quoted span, and content hash |
| Review | A check of a prompt version against a set of guides, by a reviewer model at an effort level, in an isolated zero-tool session |
| Lens | One way of analysing a change and its result difference. Lenses are data and keep growing (`R10`) |
| Analysis | The output of one lens, by one analyser model at one effort level, over a set of runs |
| Claim | One statement in an analysis, with the runs it rests on; a hypothesis until an experiment verifies or refutes it |
| Release | A verified `shareable` prompt version packaged for one or more agent clients and published to GitHub with `shareable`-only evidence provenance (`D-14`) |
| Workshop / Tutorial | A Git-backed sequence of model-aware graded prompt-engineering lessons (`config.yml`, starter prompt, cases/graders, hints, verified answer; `D-15`) |
| Plugin trust tier | Security review status of a plugin (`core`, `verified`, `reviewed-local`, `unverified`) enforced by the Plugin Security Guard (`F-49`, `D-17`) |
| Data class | `shareable < redacted < local-only`; decides what may leave the machine (`D-10a`–`D-10f`, `D-12`) |

## 4. Use cases

These 9 primary use cases map 1:1 to the individual per-case Use Case diagrams (`UC-01`–`UC-09`) in
[`../diagrams/zoorompt-diagrams.md`](../diagrams/zoorompt-diagrams.md#4-유스케이스-다이어그램-케이스별-개별-다이어그램-uc-01--uc-09)
and cover every feature (`F-01`–`F-49`).

| ID | Use case | Primary actor | Lifecycle axis | Core flow and outcome | Linked features |
|---|---|---|---|---|---|
| UC-01 | Author, validate, and version prompts/skills | Author | `a` | Import or edit prompt/skill, run zero-cost import validation (`SKILL.md` frontmatter, missing refs, `private/`), hash manifest SHA-256, compute 3-pass Change Units, show live LSP/token/compatibility diagnostics | F-01, F-02, F-03, F-37 |
| UC-02 | Run interactive playground & record/replay multi-turn scenarios | Author | `b`, `c` | Fast `exploratory` trial in isolated `slot-k` (excluded from verdicts), record per-turn context ledger, save multi-turn scenarios (mocked tool replay on API/`controlled`), promote to formal case | F-38, F-39, F-47 |
| UC-03 | Execute controlled A/B experiment & verdict | Author | `b`, `c` | Fix immutable criteria & fingerprint, run interleaved A/B pairs on shared `slot-k` across runners (Claude, Ollama, OpenAI, Codex, Agy), record per-turn context ledger, verify isolation/model, separate env failures, compute 9-4 & Fisher verdict | F-04–F-12, F-32, F-35, F-36, F-47, F-48 |
| UC-04 | Debug visually, inspect context, compare synchronized v1↔v2 diffs & blind vote | Author | `c` | Compare synchronized prompt/skill diff alongside output/JSON/file diff, context diff, and beginner-friendly visual time-series decision timeline with A/B divergence highlighting; search sentence history; cast server-masked blind votes; export CSV/JSON | F-13, F-14, F-15, F-24, F-40, F-47 |
| UC-05 | Run layered-guide review & multi-lens claim analysis | Author | `a`, `c` | Compose `common + vendor + model` guides, run cached isolated zero-tool review with citation check (`uncited` fallback), run multi-lens analysis (loopback-only Ollama for `local-only`), verify claims, promote scanned candidate suggestions | F-16–F-23, F-48 |
| UC-06 | Scan, review, approve, install & run plugins safely | Author / Plugin author | `d` | Browse commit-pinned catalog, run Install Guard static security scan & trust-tier review, lock `tree_sha256`, isolate subprocess per `data_class` with zero-secret reverse RPC and CSP-enforced declarative `uiCards[]`, apply candidate-only fixes, link rule evidence | F-28–F-34, F-41, F-49 |
| UC-07 | Package, publish `shareable` GitHub release & verify live client | Author | `e` | Build cross-vendor bundles, verify `max(version, cited) == shareable`, open GitHub PR/Tag/Release via Keychain & `egress`, run default read-only live check or explicit opt-in install + undo capture + smoke test isolated from `slot-k` | F-42, F-43, F-44 |
| UC-08 | Complete model-specific interactive tutorials & export playbooks | Learner / Author | `f` | Load untrusted Git workshops (40-hex commit pinned) into isolated `tutorial` runs, grade edits automatically with model-trait feedback & verified answer diff, export `shareable` experiments as workshop steps & UI tours | F-45, F-46 |
| UC-09 | Run encrypted incremental backup & RLS cloud sync | Author / Reader | infra | Snapshot SQLite (`VACUUM INTO`), compress (`zstd`), locally encrypt (`age`), verify via Tar-Slip-safe restore test; verify Postgres RLS via `egress`, exclude `local-only`, fail-closed `redactor`, sync rows/blobs; Reader views shared data | F-25, F-26, F-27 |

## 5. Features

Phase: the step of `03-plan.md` that delivers the feature. 1 is the first usable release.

### Prompts and changes

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-01 | Import a prompt file or a skill or plugin folder as a prompt version; link it to its parent; label it | 1 | Importing the same content twice gives the same version ID; a one-byte change gives a new one |
| F-02 | Split a change into change units | 1 | For a fixture pair, the units listed match a hand-written expected list |
| F-03 | Edit a prompt or skill folder in the UI with an A/B diff view, saving each save as a new version | 2 | An edit saved in the UI appears as a version whose parent is the version it was opened from |
| F-37 | Pre-flight prompt/skill structural validation: import-time zero-cost checks (`SKILL.md` frontmatter parse, missing referenced files, `private/` report) in phase 1; per-section token budget and cross-harness compatibility as a built-in/sample `linter` (F-29/F-30) in phase 3 | 1, 3 | Importing a skill folder with invalid frontmatter, a missing referenced file, or a `private/` path reports structured diagnostics with zero model calls; phase 3 linter emits token and compatibility diagnostics |

### Cases, runs, and session context

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-04 | Define cases and graders; import the `claude plugin eval` folder format | 1 | The `make_dashboard` eval suite of hr-skill-lite 0.5.0 imports and runs unchanged |
| F-05 | Run each run in a fresh, isolated session (R1, R2): a new process, a temporary home, only the plugin under test, no user settings, memory, CLAUDE.md, hooks, or MCP servers unless the experiment declares them, no session persistence, a fixed working path | 1 | The loaded list in each run's trace (skills, plugins, tools, MCP servers, memory paths, working folder) matches the experiment's allow-list, and a run that loads anything else is an environment failure; no run resumes or reads another run's session |
| F-06 | Harness modes (D-04): `harness` pins the harness version and stores the system prompt and tools actually sent; `controlled` sends only the author's system prompt | 1 | Each run record holds the mode, `system_prompt_hash`, and `tools_hash` sent |
| F-07 | Fix and verify the model and effort: no fallback model; the model that actually answered is read from the trace and a mismatch fails the run | 1 | A run whose trace shows a different model is marked failed with the reason |
| F-08 | Record a run environment fingerprint; two runs with the same fingerprint differ only in what cannot be fixed (sampling, server-side changes) | 1 | The fingerprint lists harness, version, mode, `auth_mode`, model, effort, tools, settings hash, allow-list hash, and OS |
| F-09 | Execute an experiment: criteria text is required before the first run; A and B runs are interleaved; concurrency limit; cost estimate before start and a cost cap; cancel | 1 | An experiment without criteria text does not start; the run order alternates A and B per case |
| F-10 | Collect per run: trace, final reply, written files (never a folder named `private`), cost, tokens, duration, exit status | 1 | Every run of F-09 has these items in storage, and none from a `private` folder |
| F-38 | Interactive playground / quick-run mode (D-13): fast single-shot or multi-turn trial in an isolated slot with live streaming trace and cost meter, tagged `exploratory` and strictly excluded from formal A/B verdicts | 2 | A playground run executes in an isolated slot, stores its trace as `run_kind = exploratory`, and never alters any experiment verdict |
| F-39 | Multi-turn scenario recorder and replay: record an interactive session as a scenario JSON and replay across versions; mocked tool replay is `ClaudeAPIRunner` / `controlled` only with a `mock` flag in the environment fingerprint (never mixed with unmocked verdicts); CLI unmocked multi-turn gated by phase 0 spike | 2 | Replaying a recorded 3-turn scenario against version A and version B produces comparable run records; mocked runs carry a distinct fingerprint and cannot mix into unmocked verdicts |
| F-47 | Session Context Inventory & Ledger (PM-4): record per-run, per-turn outbound data sent into the LLM context (`system_prompt`, `tools_schema`, sanitized `messages`, injected skills/files, tool results, token counts per segment, excluded `private/` list) with auth headers stripped, enabling exact context inspection and v1↔v2 context diff | 1 (capture), 2 (UI) | Every proxied or direct-API run stores per-turn `run_context_turn` snapshots with zero auth headers; the UI shows what entered the LLM context per turn and diffs context between v1 and v2 |

### Results and visual debugging

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-11 | Verdict per case and per grader: pass counts, the 9-4 rule, and Fisher's exact test | 1 | For the hr-skill-lite round 1 data, the case and grader counts match the recorded results (t2 total and ratio 0/3 against 3/3) |
| F-12 | Behaviour events (9 normalized kinds) and their difference between arms; failures caused by the environment (for example a denied command) are counted apart | 1 | For the hr-skill-lite R3 removal runs, the three install attempts are listed; for the joint J runs, the two denied-command failures are marked as environment failures |
| F-13 | Blind pairwise vote: order randomised, arm names hidden, votes stored with the pair | 2 | Votes are stored with which arm was shown first; arm names do not appear in the page |
| F-14 | Results views & synchronized v1↔v2 diff studio (PM-2): experiment list, case and grader table, synchronized A/B diff of prompts/skills alongside output diffs (reply text/JSON, written files), context diff, visual trace debugger, and metric deltas | 2 | Every item of F-10, F-11, F-40, and F-47 is reachable from the experiment page; selecting v1 and v2 displays synchronized prompt and output/context diffs |
| F-15 | Export an experiment as CSV and JSON | 2 | The export has one row per run with case, arm, model, effort, pass, failed graders, cost |
| F-40 | Visual time-series decision flow debugger & Change-Unit divergence view (PM-1): render each run as a beginner-friendly ("5-year-old-friendly") visual step diagram (`Context Loaded → LLM Decision → Skill/Tool Action → Observation → Final Answer`) with click-to-inspect details, step through Arm A vs Arm B side by side, highlight the first divergent turn/tool call, and cross-link to Change Units in the prompt diff | 2 | Opening a run renders its chronological visual decision diagram with expandable turn details; comparing Arm A and Arm B highlights their first divergent step and navigates to the corresponding prompt/skill Change Units |

### Guides and review

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-16 | Guide library in layers (R3, R5): common, vendor, model; each entry has source URL, fetch date, content hash; selecting a target model composes its guide set | 3 | Choosing a model shows exactly the common layer, its vendor layer, and its model layer, each with a version |
| F-17 | Review a prompt version against the composed guides (R3); each finding cites the guide entry it rests on, or is marked uncited | 3 | Every finding has a guide citation or an `uncited` mark |
| F-18 | Review runs in its own session, separate from test runs (R4); its output is never given to a runner | 3 | The runner has no access to review records; a test asserts it |
| F-19 | Record the reviewer model and effort; cache a review by (project, prompt version, guide set, model, effort, lens version) | 3 | Repeating a review with the same key returns the stored one without a model call |

### Analysis and suggestions

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-20 | Lenses as data, versioned; the first lenses follow change units: a sentence added, removed, or modified; a word replaced; order; format (R10) | 4 | A new lens can be added without code changes |
| F-21 | Analyse a change and its result difference with a chosen lens, analyser model, and effort (R8, R10); store the output with all three | 4 | Two analyses of the same experiment with different models are stored side by side |
| F-22 | Claims: each claim lists the runs it rests on; its status moves from hypothesis to verified or refuted by a linked experiment | 4 | A claim can be linked to a follow-up experiment and its status changes when that experiment's verdict is in |
| F-23 | Suggest the next change: candidate versions built from guides, claims, and past results, statically security-scanned (`N-11`), saved as new prompt versions with `version_floor` for the next experiment; never adopted automatically | 4 | A suggestion becomes version B of a new experiment in one action, suspicious directives are flagged, and nothing is adopted without the author |
| F-24 | Search past results by sentence, word, change unit, or model, and show a sentence's history across experiments and models | 4 | Searching a sentence from the hr-skill-lite data returns every experiment that added or removed it |

### Storage

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-25 | Local store by default (R6): SQLite for records, a content-addressed folder for blobs | 1 | The store opens with no network; the same blob is stored once |
| F-26 | Backup (R7): consistent snapshot, compression, client-side encryption, copy to Google Drive (API or the Drive folder) or the iCloud Drive folder; schedule; Tar-Slip-safe restore test (`N-12`) | 5 | A backup restores on an empty machine to the same record counts and blob hashes; crafted `../` tar-slip archives are refused |
| F-27 | Cloud sync (R6, D-07): Postgres for records (RLS verified via `egress`), S3-compatible storage for blobs; push and pull by hash | 6 | Two machines synced through the cloud hold the same records; nothing classed `local-only` is sent |

### Plugins and security review

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-28 | Install a plugin from a folder or a git URL pinned to a commit (D-06); the manifest declares permissions and reserves `publisher` and `signature` | 3 | Installing a plugin shows its permissions and risk report and requires approval; an unpinned git URL is refused |
| F-29 | Run each plugin as a separate process over JSON-RPC on stdio; diagnostics use the Language Server Protocol shape (range, severity, rule ID, message, fixes) | 3 | A sample linter plugin written in another language returns diagnostics shown in the editor |
| F-30 | Extension points: linter, reviewer, formatter, snippet, guide pack, runner, grader, lens, storage, redactor (phase 4, D-12) | 3 to 7 | Each point has a sample plugin and a test |
| F-31 | Events: `prompt.changed` (deterministic linters only), `prompt.saved`, `experiment.before`, `run.completed` (cleaned artifacts only), `experiment.completed`, `analysis.completed`, `backup.scheduled` | 3 | Each event reaches only the plugins subscribed to it and allowed to receive its data class (redacted first if required by `D-12`); raw traces are never exposed on `run.completed` |
| F-32 | Runners are trusted core extensions; run events are delivered after a run ends and read-only (R1, R4) | 1 | No plugin can send input to a run in progress; a test asserts it |
| F-33 | Formatter and reviewer fixes are not applied automatically; each is security-scanned (`N-11`) and becomes a candidate version for an experiment (R11) | 3 | Accepting a fix creates a version, and the editor offers to start an experiment with it |
| F-34 | Lint rules carry their evidence: the experiments behind them and an evidence level (guide only, one experiment, reproduced across models) | 4 | A rule's page lists its experiments and host-computed level |
| F-41 | Plugin catalog discovery and declarative UI contributions: browse commit-pinned plugin catalogs and render host-controlled declarative UI cards/tables returned by plugins (no untrusted scripts and no remote resources of any kind, enforced with UI CSP `default-src 'self'`) | 3 | A sample plugin returns a declarative summary card rendered safely by the host UI; injected scripts and remote image/resource URLs are stripped and blocked by CSP |
| F-49 | Plugin Security Guard, Integrity Lock & Review System (PM-5, `D-17`): automated pre-install static security scanner (manifest invariants, path/symlink/`sh -c` containment, suspicious API/secret/obfuscation scan → Risk Report), pre-spawn `tree_sha256` integrity check (`-32008`), trust tiers (`core`, `verified`, `reviewed-local`, `unverified`), `plugin_review` checklist & revocation list, `rlimit` + RPC rate limits (`-32009`) | 3 | A malicious plugin (path traversal, `local-only` + network, post-install tampered file, or revoked ID) is blocked before execution and logged in `audit` |

### Publishing, release & live agent client integration (D-14)

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-42 | Cross-vendor release packager: export a verified prompt/skill version into target client layouts (Claude Code `.claude-plugin` + `marketplace.json`, Codex `.agents/skills`, Antigravity `.antigravity-plugin`) | 5 | Exporting a verified skill version produces valid bundles that pass target CLI validators (`claude plugin validate`, etc.), or built-in schema checks where a target has no validator |
| F-43 | GitHub release publish with evidence provenance (`shareable` only, narrowing D-12 under D-14): open a PR from a new branch, or create a tag or GitHub Release on a merged commit (never a direct push to the default branch, never a force push), via Keychain token and `egress`; `provenance_blob` cites only `shareable` experiments, claims, and cases (others may be counted anonymously, never named or quoted) | 5 | Publishing a `shareable` version opens a PR or creates a tag on GitHub with `shareable`-only provenance and records a `release` + `audit` row; publishing `local-only` or `redacted` versions is refused |
| F-44 | Live agent client verification and opt-in install: default to a read-only check of installed version; opt-in live install shows exact command and target path, requires explicit author confirmation (never from an event/batch), records prior state and undo command, runs a smoke test, and never contaminates `slot-k` | 7 | Read-only check reports live status; opt-in install records previous state, undo command, and `deployment_smoke_test`, leaving `slot-k` isolation unaffected |

### Interactive tutorials & workshops (D-15)

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-45 | Declarative Git-based model-specific prompt/skill tutorials (PM-6): import workshops (`config.yml` tagged by `common`/`vendor`/`model` traits + ordered steps with `README.md`, starter prompt/skill, cases/graders, hints, and verified answer) into an isolated tutorial workspace (`run_kind = tutorial`) and grade learner edits automatically | 7 | Importing a sample 3-step model-specific workshop loads step 1, grades an incorrect edit as fail with feedback, grades a valid edit as pass, and shows diff against the verified answer |
| F-46 | Export verified experiments as tutorial steps and guided UI walkthroughs: package an author's own verified `shareable` A/B experiment and claim into a reusable workshop step, plus interactive UI tours for onboarding | 7 | Exporting an A/B experiment produces a valid workshop step folder that imports cleanly under F-45 |

### Runners

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-35 | Runners for Claude Code and the Claude API (D-05) | 1 | Both pass the isolation checks of F-05 to F-08 and context capture of F-47 |
| F-36 | Runner interface fits Codex and Antigravity (D-05): before `02-design.md` fixes it, each is checked for a non-interactive mode, isolation options, skill format, and trace format | design, 7 | The check results are recorded in `02-design.md`; a tool without a non-interactive mode is marked review-only; phase 7 runners pass isolation tests |
| F-48 | Local loopback Ollama / OpenAI-compatible provider (Phase 4) and OpenAI / ChatGPT API runner (Phase 7) (PM-3, `D-10a`, `D-10d`, `D-16`) | 4, 7 | Phase 4 loopback Ollama provider runs `local-only` analysis strictly over verified loopback (`127.0.0.0/8`, `::1`); Phase 7 OpenAI/ChatGPT runner executes `controlled` runs with full `run_context_turn` capture |

## 6. Non-functional requirements

| ID | Requirement |
|---|---|
| N-01 | Local by default. Nothing leaves the machine except model calls the author starts, and data the author classed for it. Every external send (including Capture Proxy forwarding, GitHub publish, and cloud RLS checks) passes through `internal/egress` and checks the data class |
| N-02 | Data classes and redaction: a project has a class; a redaction step (a plugin) runs and succeeds before data classed `redacted` is sent to any destination or purpose that `local-only` data may not reach, and otherwise the send is refused (amended by D-12); `local-only` data is never sent to a cloud or an analyser model, and reaches a backup target only inside an archive encrypted on the machine whose key never leaves it (amended by D-10b) |
| N-03 | The local server binds to 127.0.0.1 only, requires per-launch auth, checks `Host`, `Origin`, and `Sec-Fetch-Site` on every request, sends no CORS headers, and sets `Cache-Control: no-store` and `Content-Security-Policy: default-src 'self'` (D-03) |
| N-04 | Raw data is append-only: versions, runs, context snapshots, and results are never edited; corrections are new records |
| N-05 | Every cost is visible before it is spent: estimate before an experiment, review, analysis, or tutorial run; caps stop it |
| N-06 | One CGO-free Go binary serves the API and the bundled UI (D-03); the UI uses only the HTTP and WebSocket API |
| N-07 | The repository holds no raw data, databases, backups, or results; `.gitignore` and an agent rule enforce it from the first commit |
| N-08 | Secrets (API keys, GitHub tokens, cloud and Drive credentials, `age` identity) live in the non-synced local OS keychain, never in the database, files, URLs, logs, or process `argv` |
| N-09 | macOS first (D-08); keychain, iCloud folder path, file permissions, and process sandboxing sit behind interfaces |
| N-10 | Anti-XSS, Sandboxed Artifact Rendering & Token/Auth Theft Defense (PM-7, `D-18`): opaque `<iframe sandbox>` (no `allow-same-origin`/`allow-scripts`) for untrusted HTML/SVG artifacts, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, single-use `#code` bootstrap exchange (`HttpOnly; SameSite=Strict`) avoiding long-lived tokens in URL/argv, and Capture Proxy outbound key injection keeping real API keys out of untrusted child CLI environments where supported |
| N-11 | Prompt Injection & Indirect Injection Defense (PM-7): nonce-delimited structural isolation of untrusted replies/traces in `judge`, `review`, and `analyse` calls; zero-tool inference for judges/reviewers/analysers; JSON-schema constrained parsing; static security scan on all AI-proposed `candidateFixes` and `suggestedEdits` prior to author acceptance |
| N-12 | Secure Coding & Path/Archive Containment (PM-7): canonical symlink-resolved containment on all imports, workshops, plugin file scopes, and backup restores (blocking path traversal, symlink escape, Tar-Slip `../`, and `private/` bypass); strict payload size, timeout, and RPC rate limits |

## 7. Out of scope

- A hosted, multi-tenant web service. The cloud is the author's own Postgres and storage.
- Adopting a change automatically. The tool recommends; the author decides.
- Runners other than Claude Code and the Claude API in the Phase 1 release (`D-05`); Ollama local loopback arrives in Phase 4 (`D-16`), and OpenAI/ChatGPT, Codex, and Antigravity in Phase 7.
- Fine-tuning or training models.

## 8. Traceability

| Source | Use cases | Features & NFRs |
|---|---|---|
| R1 controlled environment | UC-03 | F-04, F-05, F-06, F-07, F-08, F-32 |
| R2 same environment, fresh session | UC-03 | F-05, F-08, F-09 |
| R3 target model and its guides | UC-03, UC-05 | F-16, F-17, F-19, F-35, F-36 |
| R4 review and test in separate sessions | UC-03, UC-05 | F-18, F-19, F-32 |
| R5 common and model-specific guides | UC-05, UC-08 | F-16, F-45 |
| R6 raw data in a local or cloud database | UC-01, UC-03, UC-04, UC-09 | F-01, F-10, F-15, F-25, F-27, N-04 |
| R7 backup to Google Drive and iCloud | UC-09 | F-26, N-12 |
| R8 analysis by a separate LLM, stored | UC-05 | F-21, F-22 |
| R9 linked schema of versions, results, differences, model, effort | UC-01, UC-03, UC-04 | F-01, F-02, F-04, F-08, F-10, F-11 (`02-design.md` §11) |
| R10 many lenses, with analyser model and effort recorded | UC-05 | F-20, F-21 |
| R11 understand, debug, evaluate, improve | UC-04, UC-05, UC-06 | F-12, F-13, F-14, F-15, F-23, F-24, F-33, F-34, F-40 |
| P plugins, linters, formatters, events | UC-06 | F-28–F-34, F-41, F-49 |
| End-to-end prompt/skill lifecycle (a–f) | UC-01–UC-08 | a: F-01–F-03, F-37; b: F-04–F-10, F-38, F-47; c: F-11–F-15, F-20–F-24, F-39, F-40; d: F-28–F-34, F-41, F-49; e: F-42–F-44; f: F-45, F-46 |
| PM-1 visual time-series decision flow debugger | UC-04 | F-12, F-14, F-40 |
| PM-2 synchronized v1↔v2 prompt/skill & result diff | UC-01, UC-04 | F-02, F-03, F-14 |
| PM-3 multi-agent/LLM clients (Claude, ChatGPT, Codex, Agy, Ollama) | UC-03, UC-05 | F-35, F-36, F-48 |
| PM-4 session context inventory & ledger | UC-02, UC-03, UC-04 | F-06, F-10, F-47 |
| PM-5 plugin security guard & review system | UC-06 | F-28, F-31, F-41, F-49, N-12 |
| PM-6 model-specific prompt tutorials | UC-08 | F-16, F-45, F-46 |
| PM-7 CISO injection, token/auth theft & secure coding defense | UC-02–UC-09 | N-01–N-03, N-08, N-10, N-11, N-12 |

## 9. Assumptions to confirm

A-01 (macOS first) became decision D-08.

| ID | Assumption |
|---|---|
| A-02 | The author's own provider subscriptions or API keys pay for runs; the tool stores no billing data |
| A-03 | The default analyser and reviewer model is chosen per use; there is no fixed default in the first release |

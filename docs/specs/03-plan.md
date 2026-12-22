# zoorompt implementation plan

Status: draft for review (updated 2026-12-22); cites D-01 to D-18 (all approved; Spikes A–E empirically verified 2026-12-22).
Implements [`01-requirements.md`](01-requirements.md), [`02-design.md`](02-design.md), and
[`04-plugin-api.md`](04-plugin-api.md). Decisions are cited as `D-nn` from
[`00-decisions.md`](00-decisions.md).

---

## 1. Repository layout

```text
zoorompt/
├── cmd/zoorompt/              # Single CGO-free Go binary entrypoint (serves API + embedded web UI)
├── internal/
│   ├── api/                   # HTTP REST + WS server (127.0.0.1, auth exchange, Host/Origin/Sec-Fetch-Site, no CORS, strict CSP, sandboxed artifacts)
│   ├── engine/                # Experiments and playground runs (D-13): schedule, interleave, slot pool, cost cap, cancel
│   ├── runners/               # Core Runner interface: claudecode, claudeapi (Ph1); ollama (Ph4); openai, codex, antigravity (Ph7)
│   ├── capture/               # Local 127.0.0.1 proxy: per-turn context ledger (F-47), outbound key injection, via egress
│   ├── trace/                 # Stream-json -> 6 decision steps (F-40), 9 behaviour events (F-12), cleaned_trace, env_failed, divergence diff
│   ├── grade/                 # file/regex/behaviour/llm(anti-injection)/plugin graders, 9-4 verdict, Fisher exact test
│   ├── diff/                  # Content-addressed manifest, import structural checks (F-37), 3-pass Change Units, synced diff (F-14)
│   ├── review/                # Layered guide composition, isolated zero-tool reviewer session, citation verifier, per-project cache
│   ├── analyse/               # Versioned lenses, analysis runner, claim lifecycle, security-scanned candidate suggestions
│   ├── publish/               # (D-14) Cross-vendor packager, shareable-only GitHub publish & live check (F-42..F-44)
│   ├── tutorial/              # (D-15) Declarative model-aware Git workshops, isolated learner grading & playbook export (F-45, F-46)
│   ├── store/                 # Strictly append-only 39-table SQLite (modernc.org/sqlite) + Postgres (pgx) + content-addressed blobs (D-18)
│   ├── egress/                # Single network gate (Send + Authorize + loopback dial hook + redactor + audit)
│   ├── plugins/               # Subprocess JSON-RPC 2.0 host, Install Guard scanner, tree_sha256 lock, data-class restart, ACL, timeouts, redactor
│   ├── backup/                # VACUUM INTO + tar/zstd + age encryption + iCloud/Drive/storage + Tar-Slip-safe restore verifier
│   ├── sync/                  # Egress-routed Postgres RLS guard + content-hash push/pull + S3 blobs (Phase 6)
│   ├── secrets/               # Keychain wrapper (darwin `/usr/bin/security -i` stdin targeting non-synced `login.keychain-db`, Spike D)
│   └── osx/                   # OS interfaces (darwin: keychain, iCloud/remote-mount detection, 0700/0600, sandbox-exec)
├── migrations/
│   ├── sqlite/                # Plain SQL migrations for SQLite (core tables per 02-design.md §11)
│   └── postgres/              # Matching SQL migrations for Postgres (D-07)
├── web/                       # React local web UI (Phase 2; Vite, CodeMirror 6, typed reducers, Zod, pnpm per D-11)
├── examples/plugins/          # Reference plugins for every extension point (F-30), incl. Python linter (F-29)
├── testdata/fixtures/         # Anonymized fixture pairs & hr-skill-lite format evaluation fixtures
└── docs/specs/                # 00-decisions.md .. 04-plugin-api.md
```

---

## 2. Engineering & testing guardrails (applied across all phases)

1. **TDD first**: Write failing unit/integration tests for each feature's "Done when" criteria before implementation.
2. **CGO-free invariant (`N-06`)**: CI builds with `CGO_ENABLED=0 go build ./cmd/zoorompt` and verifies zero dynamic C library linkage (`otool -L` on macOS).
3. **No raw data in git (`N-07`)**: `.gitignore`, `AGENTS.md`, and `CLAUDE.md` already exist (`N-07`). Phase 0 adds the pre-commit guard and runtime `git rev-parse` refusal check on the data folder.
4. **Dual SQL dialect CI (`D-07`)**: Every migration in `migrations/sqlite` has a twin in `migrations/postgres`; schema tests run against in-memory SQLite and a Postgres test container from Phase 1 onward.
5. **Frontend stack (`D-11`)**: `D-03` fixes only "React" communicating strictly over `127.0.0.1` HTTP + WebSocket. The Phase 2 UI stack (bundler, editor component, state management, schema validator, package manager) is fixed by `D-11`; package versions and the schema generator are chosen in Step 2.0, and nothing in Phase 0 or Phase 1 depends on them.

---

## 3. Phased implementation roadmap

### Phase 0: Pre-flight repo checks & empirical spikes

**Goal**: Run the five empirical spikes (`A`–`E`) closing `Q-03`, `R-02`, `R-05`, `R-08`, `N-08` keychain behavior, and CLI multi-turn replay (`F-39`), and set up the Go module and pre-commit guard. *(Spikes A–E empirically completed on 2026-12-22 against macOS + Claude Code `2.1.354`; results recorded in `02-design.md` §5.2, §5.3, §4, §16, §17.)*

| Step | Deliverable | Status / Verification |
|---|---|---|
| 0.1 | Initialize Go module (`go.mod`), `cmd/zoorompt` skeleton, pre-commit hook enforcing `N-07`, and CI workflow (no `web/` setup until Phase 2, `D-11`) | Pending code bootstrap: `CGO_ENABLED=0 go build ./cmd/zoorompt` and `go test ./...` pass |
| 0.2 | **Spike A (`R-05`)**: Run `claude -p --bare --system-prompt-file ... --output-format stream-json` and inspect `system/init` | **Done (2026-12-22, 2.1.354)**: `--bare` drops `memory_paths` to `null`, tools `25→3`, payload `55.6KB→4.3KB`, while 18 bundled skills & 7 built-in `cc-plugin-*` remain in `system/init`; allow-list records CLI built-in baseline (`02-design.md` §5.2) |
| 0.3 | **Spike B (`R-02`, `R-08`)**: Run `claude -p` in `harness` mode against `127.0.0.1` capture proxy via `ANTHROPIC_BASE_URL` under OAuth | **Done (2026-12-22, 2.1.354)**: OAuth honors `ANTHROPIC_BASE_URL`; proxy received `POST /{secret}/v1/messages` (`system` 3-block list + `cache_control`, `tools`, `messages` with `user`+`system` roles) and streamed `OK` cleanly (`02-design.md` §5.3) |
| 0.4 | **Spike C (`Q-03`, `R-08`, `D-18`)**: Run `claude -p --bare` with dummy `ANTHROPIC_API_KEY` against `ANTHROPIC_BASE_URL` capture proxy | **Done (2026-12-22, 2.1.354)**: **Closes `Q-03`** — `--bare` honors `ANTHROPIC_BASE_URL` and sends `x-api-key: <dummy>`, proving outbound proxy real-key injection (`D-18`) |
| 0.5 | **Spike D (`N-08`, `D-10b`)**: Verify non-synced `login.keychain-db` storage with zero `ps`/argv secret exposure | **Done (2026-12-22)**: `/usr/bin/security -i` stdin (`add-generic-password ... -X <hex> login.keychain-db`) passed round-trip & delete with zero argv exposure; replaces `zalando/go-keyring` `-w` argv path in `internal/osx` |
| 0.6 | **Spike E (`F-39`)**: Verify unmocked multi-turn inside a single `claude -p --no-session-persistence` via `--input-format stream-json` | **Done (2026-12-22, 2.1.354)**: 2-turn conversation retained state (`ZOO42`) within one non-persistent process (`returncode=0`); Phase 2 CLI unmocked multi-turn unblocked (`02-design.md` §4) |

---

### Phase 1: First usable release — Core engine, isolation, Claude runners, local store & CLI/API

**Features**: `F-01`, `F-02`, `F-04`–`F-12`, `F-25`, `F-32`, `F-35`, `F-37`, `F-47` (capture), `N-01`–`N-12`, `D-09`, `D-10a`–`D-10f`, `D-12`, `D-18`.

| Step | Package(s) | Work | Verification ("Done when") |
|---|---|---|---|
| 1.1 | `internal/osx`, `internal/secrets` | macOS `darwin` impl: `0700` data dir, `0600` `session.json`, non-synced login keychain (informed by Spike D), symlink + remote-mount (`MNT_LOCAL == 0`) / cloud-folder detector (`D-10b`), `git rev-parse` refusal check (`N-07`, `N-08`, `N-09`) | Unit tests: refusing a dir inside a git repo; remote-folder & symlink detection; keychain round-trip; secret redaction check ensuring logs never print keys |
| 1.2 | `internal/store`, `migrations/` | Strictly append-only 39-table schema (`02-design.md` §11, incl. `version_lineage`, `experiment_event`, `claim_event`, `plugin_event`, `run_context_turn`, `trace_step`, `plugin_review`, `version_floor`, `D-18`) in SQLite (`modernc.org/sqlite`) + Postgres mirror; effective data-class derivation (`shareable < redacted < local-only`, `D-10f`); `redacted` projects may be created and behave as `local-only` while no redactor exists (`D-12`); atomic content-addressed blob store (`blobs/<2hex>/<sha256>`) (`F-25`, `N-04`) | Integration tests on SQLite & Postgres: zero `UPDATE` statements; revert preserves `version_lineage` without mutating `prompt_version`; duplicate blob stores once; class-elevation confirmation works; `redacted` project without redactor fails closed |
| 1.3 | `internal/diff` | Manifest SHA-256 importer (exact bytes, excluding `.git/`, `.DS_Store`, `private/`) (`F-01`); 3-pass Change Unit parser (`F-02`); import-time zero-cost structural checks (`SKILL.md` frontmatter parse, missing referenced files, `private/` report, `F-37` phase 1) | Unit + property tests: same bytes → identical ID; 1-byte/CRLF diff → new ID; fixture pair matches expected Change Units; invalid frontmatter, missing referenced file, or `private/` fails import validation with zero model calls |
| 1.4 | `internal/egress` | Single network gate: `egress.Send` (Go calls) + `egress.Authorize` (pre-spawn CLI runner approval) enforcing `D-10a`–`D-10d` (`run`/`judge`/`review`/`analyse`, loopback-only dial hook `127.0.0.0/8` & `::1` with redirects refused; `redacted` follows the `local-only` rules where `local-only` may go and needs a successful redactor elsewhere, fail-closed, `D-12`) and writing `audit` rows (`N-01`, `N-02`) | Table-driven tests covering every row of §13; verify DNS-rebind/redirect to non-loopback rejected for local models; verify every allowed & blocked call writes an `audit` row |
| 1.5 | `internal/capture` | Hardened streaming pass-through HTTP proxy on `127.0.0.1` with constant-time 256-bit per-run secret path, verified upstream allow-list (no SSRF/redirects), routed via `internal/egress`, outbound real-key injection when supported (`D-18`), capturing per-turn `run_context_turn` + `system_prompt` + `tools_schema` blobs without auth headers (`F-06`, `F-47`, `N-10`) | Test with mock upstream SSE server: chunks stream without buffering, headers absent from blobs/logs, wrong path returns 403, `system_prompt_hash`/`tools_hash` and per-turn `run_context_turn` recorded |
| 1.6 | `internal/runners` | Core `Runner` interface (`F-32`), `ClaudeCodeRunner` (clean env, fixed slot `slot-k/home` & `slot-k/work`, `--strict-mcp-config`, `--no-session-persistence`, `--setting-sources ""`, `harness` & `controlled` with `D-09` API-key enforcement and `auth_mode` in fingerprint), `ClaudeAPIRunner` (direct `run_context_turn` recording) (`F-05`–`F-08`, `F-35`, `F-47`) | Integration tests: `controlled` without API key fails (never bypasses `--bare`); `auth_mode` mismatch marks `env_failed`; `system/init` extra skill/CLAUDE.md/MCP fails as `env_failed`; answered model mismatch fails run (`F-07`); `private/` deleted uncollected (`F-10`); A and B share identical `cwd` |
| 1.7 | `internal/trace`, `internal/grade` | Stream-json parser → **6 `trace_step` kinds** (`F-40`), **9 `behaviour_event` kinds** (`02-design.md` §7), `cleaned_trace` blob, and env-failure classifier; `claude plugin eval` importer (`F-04`); `file`/`regex`/`behaviour`/`llm` (nonce-delimited zero-tool anti-injection judge, `N-11`, `D-10a`) graders; 9-4 verdict & two-sided Fisher exact test (`F-11`, `F-12`) | Fixture replay tests against `hr-skill-lite` round 1, R3 removal (3 install attempts), and joint J (2 denied-command env failures excluded from verdict denominator); prompt-injection fixture fails to trick LLM judge |
| 1.8 | `internal/engine` | Experiment lifecycle: criteria-first validation, fingerprint check per run, `(i+r)%2` A/B interleaving on shared slot, concurrency pool, pre-run cost estimate, per-run cost cap pause, process-group cancellation (`F-09`) | Engine tests with fake runner: empty criteria rejected; order alternates A/B; mid-experiment fingerprint change marks `env_failed`; cost cap pauses; cancel kills process group |
| 1.9 | `internal/api`, `cmd/zoorompt` | `127.0.0.1:<random>` server, single-use `#code` bootstrap exchange (`D-18`), `Host`/`Origin`/`Sec-Fetch-Site` strict checks, no CORS, `Cache-Control: no-store`, `nosniff`, strict CSP (`N-03`, `N-10`); REST + WS endpoints for Phase 1 + CLI subcommands (`import`, `run`, `status`, `verdict`, `context`) | Security test suite: replayed `#code`, wrong `Host` (DNS rebind), foreign `Origin`, missing `Sec-Fetch-Site`, WS without auth within 2 s all rejected; CSP verified; end-to-end CLI experiment succeeds |

---

### Phase 2: React Local Web UI, Playground, Divergence Debugger, Blind Voting & Export

**Features**: `F-03`, `F-13`, `F-14`, `F-15`, `F-38`, `F-39`, `F-40`, `F-47` (UI).
**Prerequisite**: `D-11` (Phase 2 UI stack) and `D-13` (exploratory playground boundary) are decided; add `02-design.md` §18 (UI architecture) before starting Step 2.1.

| Step | Area | Work | Verification ("Done when") |
|---|---|---|---|
| 2.0 | `docs/specs/` | Pin `D-11` package versions, choose the OpenAPI/JSON-Schema generator backing `05-api-contract.md`, and finalize `02-design.md` §18 (UI/UX shell, visual timeline & diff studio) | `05-api-contract.md` and `02-design.md` §18 agreed; Go↔TS contract golden test runs in CI; CI installs with `--frozen-lockfile` |
| 2.1 | `web/` boot & API client | Single-use `#code` exchange → hash clear → authenticated REST/WS 2 s handshake; opaque `<iframe sandbox>` for HTML/SVG artifacts (`D-03`, `N-10`, `D-18`) | Unit + browser E2E: URL hash cleared immediately; XSS payload in mock reply/`output.html` cannot read cookie/token or call API |
| 2.2 | `web/` Workbench Shell | Layout that shows prompt, synced diff, visual timeline, context inspector, runs, and verdicts together (`F-14`); exact panel structure follows `D-11` and `02-design.md` §18 | Browser E2E: panel toggle, resize, and navigation work with zero shell-specific bindings |
| 2.3 | `web/` Editor & Synchronized Diff Studio | Prompt/skill editor (`F-03`): saving creates new immutable `prompt_version` linked to `parent_id`; synchronized v1↔v2 prompt/skill diff + output/JSON/file diff + context diff + Change Units + `D-09` cross-`auth_mode` confound warning (`F-14`) | Browser E2E: edit + save creates new version linked to parent; selecting v1 & v2 shows synchronized prompt, output, and context diffs |
| 2.4 | `web/` + `internal/api` Blind Vote | Server-masked blind pairwise endpoint (strips arm names & version identifiers before sending, randomizes `shown_first`) + blind vote UI (`F-13`) | API + browser E2E: DOM and network responses contain zero arm names (`A`/`B`); stored vote records `shown_first` and `choice` |
| 2.5 | `internal/api`, `web/` Export | Experiment CSV & JSON exporter (`F-15`); a local export outside synced folders is the raw file, an export to a synced folder or for sharing of `redacted` data is refused until a redactor exists (`D-12`) | Unit test: export has 1 row per run with `case, arm, model, effort, pass, failed_graders, cost` |
| 2.6 | `internal/engine`, `internal/trace`, `web/` | Isolated playground quick-run (`run_kind = exploratory`, excluded from verdicts, `F-38`, `D-13`); multi-turn scenario recorder & replay (`F-39`); **beginner-friendly visual time-series decision flow diagram** (`trace_step`, `F-40`) with Arm A vs Arm B first-divergence & Change-Unit linking + **Session Context Inspector** (`run_context_turn` & v1↔v2 context diff, `F-47`) | Tests: exploratory run uses `slot-k` and never alters verdicts; non-experiment run without `project_id`/`version_id`/`environment_id` rejected; scenario wrapped in a case yields verdict; visual diagram renders step nodes with clickable turn context & prompt link; divergence debugger pinpoints first divergent tool/turn |

---

### Phase 3: Layered Guides, Isolated Review & Plugin Host Runtime

**Features**: `F-16`, `F-17`, `F-18`, `F-19`, `F-28`, `F-29`, `F-30` (linter, reviewer, formatter, snippet, guidePack), `F-31`, `F-33`, `F-37` (phase 3 token/compatibility linter), `F-41`, `F-49` (`D-17`). (`redactor` arrives in phase 4, `D-12`; until then plugins with network or synced-folder writes never receive `redacted` data.)

| Step | Area | Work | Verification ("Done when") |
|---|---|---|---|
| 3.1 | `internal/review` | Layered guide store (`common`, `vendor/*`, `model/*`) with URL, fetch date, hash; model → composed `guide_set` (`F-16`); isolated reviewer session via `ClaudeAPIRunner` with zero access to run tables (`F-18`); strict citation/span verifier (`uncited` fallback) (`F-17`); cache by `(version, guide_set, model, effort, lens_version)` (`F-19`); `D-10a` author-initiated-only enforcement for `local-only` | Tests: model selection returns exact 3 layers; fabricated guide ID/quote stored as `uncited`; repeated review returns cached record with 0 API calls; architecture test asserts `internal/runners` never reads `review` tables |
| 3.2 | `internal/plugins` | Subprocess manager (`Content-Length` JSON-RPC 2.0 over stdio, fail-fast framing), **pre-spawn `tree_sha256` integrity check (`-32008`)**, `rlimit` + RPC rate limits (`-32009`), one-process-per-plugin data-class restart, clean env, macOS `sandbox-exec`, per-method timeouts, `$/cancelRequest`, `$/progress`, 3-crash quarantine, **`cleanedTraceBlob`-only `run.completed`**, blob-scoped `host/readBlob`, host-derived `host/requestLlmCall` (`04-plugin-api.md`) | Conformance suite (`04-plugin-api.md` §9): tampered file triggers `-32008` & quarantine; framing violation kills process; data-class switch restarts process; raw trace / out-of-scope blob rejected (`-32003`); outside-request LLM call rejected (`-32006`); no event while run active (`F-32`) |
| 3.3 | `internal/plugins/install` | **Plugin Security Guard & Review (`F-49`, `D-17`)**: local folder or 40-hex commit-pinned git install, static security scanner (D-10e invariants, path/symlink/`sh -c` containment, suspicious API/secret/obfuscation Risk Report), Trust Tiers (`core`/`verified`/`reviewed-local`/`unverified`), `plugin_review` checklist & revocation list, upgrade re-approval (`F-28`, `D-06`), fail-closed `redacted` guard (`D-12`) | Tests: unpinned URL refused; path traversal / `sh -c` / `local-only`+network refused; revoked plugin blocked; unreviewed plugin blocked by default; `redacted` fails closed without redactor |
| 3.4 | `examples/plugins/`, `web/` | Sample plugins: **Python linter** (`F-29`), token-budget & cross-harness compatibility linter (`F-37` phase 3), formatter, reviewer, snippet, guidePack (`F-30`); editor LSP diagnostics, hover citations (`F-17`), **Candidate Fix Diff** (`F-33`), plus commit-pinned plugin catalog discovery & host-rendered declarative UI cards with zero remote resources & CSP `default-src 'self'` (`F-41`) | E2E test: Python & token/compatibility linters return LSP diagnostics; accepting a fix creates a new version without mutating original; declarative UI card strips scripts/remote image URLs and is enforced by CSP |

---

### Phase 4: Local Loopback Model (Ollama), Analysis Lenses, Claims, Suggestions, History Search & Redactor

**Features**: `F-20`, `F-21`, `F-22`, `F-23`, `F-24`, `F-30` (lens, grader, redactor), `F-34`, `F-48` (Ollama loopback, `D-16`), `D-12`.

| Step | Area | Work | Verification ("Done when") |
|---|---|---|---|
| 4.0 | `internal/runners/ollama` | **Loopback Ollama / OpenAI-compatible local provider (`F-48`, `D-10a`, `D-10d`, `D-16`)**: verified strictly at dial time (`127.0.0.0/8`, `::1`, redirects refused) via `internal/egress` | Tests: local Ollama executes `local-only` analysis and test runs; non-loopback `OLLAMA_HOST`, DNS rebind, or redirect rejected and audited |
| 4.1 | `internal/analyse` | Data-driven versioned `lens` records (`F-20`); run analysis recording `(lens, lens_version, model, effort, inputs_hash, cost)` with nonce-delimited anti-injection prompts (`N-11`) and `D-10a`/`D-10d` loopback-only gate for `local-only` (`F-21`) | Test: new lens added without code changes; two analyses of same experiment with different models stored side by side; `local-only` analysis to non-loopback endpoint rejected |
| 4.2 | `internal/analyse` | `claim` lifecycle (`hypothesis` → `verified` \| `refuted` via linked follow-up experiment verdict) (`F-22`); security-scanned (`N-11`) candidate `suggestion` creation linked to parent version B with `D-10f` data-class floor, never auto-adopted (`F-23`) | Tests: linking follow-up experiment verdict transitions claim status; suspicious suggested edit flagged; 1-click "Start Experiment" populates A & B |
| 4.3 | `internal/store`, `web/` | Full history search by sentence hash, word, change unit kind/scope, or model across all experiments (`F-24`) | Fixture test: searching a sentence from `hr-skill-lite` returns every experiment that added or removed it |
| 4.4 | `internal/plugins`, `internal/store`, `web/` | Evidence links on lint rules (`guide-only`, `one-experiment`, `reproduced`) per `Q-04` (open; candidate agreed for review: append-only `rule_evidence` with `plugin_version_ref` (git commit, or manifest/folder hash for folder installs), `supported_arm`, direction `supports`/`contradicts`/`withdrawn`; only the author links; the host computes the level; re-checked against phase 1 traces and decided before phase 4) (`F-34`); sample `grader` and `lens` plugins (`F-30`) | UI + API test: rule page & editor hover list linked experiments and derived evidence level per `Q-04`; `local-only` evidence links excluded from cloud sync |
| 4.5 | `internal/plugins`, `examples/plugins/` | `redactor` extension point (`F-30`, `D-12`): sample redactor (no network, no LLM calls); unsupported content types refused; every pass writes an `audit` row | Conformance test: `redacted` data reaches an external analyser or a networked plugin only as successful redactor output; error, timeout, unsupported content type, or no redactor blocks the send; `run` payloads and `judge` payloads to the run's provider and `auth_mode` or a loopback model are not redacted, while a cross-provider `judge` payload is |

---

### Phase 5: Encrypted Incremental Backup, Restore Verification & GitHub Release Publishing

**Features**: `F-26`, `F-42`, `F-43`, `D-10b`, `D-14`.

| Step | Area | Work | Verification ("Done when") |
|---|---|---|---|
| 5.0 | **Spike F (`F-42`, `D-14`)** | Check the Claude Code, Codex, and Antigravity package layouts and whether each CLI has a validator | Record results in `02-design.md` §5.6 and §15.1 and clear or keep each `unverified` mark before Step 5.4 |
| 5.1 | `internal/backup` | Full `VACUUM INTO` snapshot, tar + `zstd` + `filippo.io/age` X25519 encryption (identity in non-synced local login keychain + author-confirmed recovery code), incremental blob manifest (`D-10b`) | Unit test: backup runs under concurrent SQLite writes; ciphertext unreadable without identity; second backup skips existing blobs |
| 5.2 | `internal/backup/targets` | iCloud Drive folder, Google Drive desktop folder, Drive API (`drive.file` scope) via `internal/egress`, `local_disk` symlink/remote-mount detection (`D-10b`), explicit confirmation when enabling remote target with `local-only` projects or creating `local-only` project under active remote target | Tests: declining confirmation cancels project creation; symlink into `~/Library/CloudStorage` classified as remote |
| 5.3 | `internal/backup/verify` | Automated restore test into clean temp dir with canonical Tar-Slip (`../`) & symlink-escape rejection (`N-12`), verifying per-table row counts and SHA-256 of every blob; unverified backups flagged | E2E test: backup → wipe temp machine dir → restore → exact table counts and blob hashes match; crafted Tar-Slip archive rejected |
| 5.4 | `internal/publish` | Cross-vendor release packager (Claude Code `.claude-plugin` + `marketplace.json`, Codex `.agents/skills`, Antigravity `.antigravity-plugin`, `F-42`) + `shareable`-only GitHub publisher (new branch + PR, or tag/Release on a merged commit; no default-branch or force push, `D-14`) with `shareable`-only `provenance_blob` via Keychain token & `egress` (narrowing `D-12` for `github:<owner/repo>`, `F-43`) | Tests: packaged bundle passes target CLI validator, or built-in schema checks where none exists; direct default-branch push and force push are refused; `local-only` and `redacted` publish refused; non-shareable experiments never named in `provenance_blob`; `shareable` publish creates `release` + `audit` rows |

---

### Phase 6: Cloud Sync (Postgres + S3 + RLS Guard)

**Features**: `F-27`, `D-07`, `D-10c`, `D-10f`, `D-12`.

| Step | Area | Work | Verification ("Done when") |
|---|---|---|---|
| 6.1 | `internal/sync` | Content-hash incremental push/pull for Postgres (`jackc/pgx`, Supabase compatible) and S3-compatible object storage; strict effective `data_class` filtering (`local-only` never sent; `redacted` only as redactor output, fail-closed; how redacted copies sync, given their new content hashes, is defined before this phase, `D-12`) | Integration test with local Postgres + MinIO: two SQLite stores converge to identical rows/blobs; `local-only` project has 0 rows/blobs in cloud |
| 6.2 | `internal/sync/rls` | Pre-sync RLS guard routed strictly through `internal/egress` + `internal/secrets` querying `pg_class.relrowsecurity` for every synced table (38 tables; machine-local `audit` excluded); refuse sync if any table lacks RLS (`02-design.md` §15) | Test: disabling RLS on 1 table aborts sync before any row or blob leaves the machine and writes an `audit` row |

---

### Phase 7: Multi-Vendor Runners, Live Client Install/Smoke Test, Interactive Tutorials & Desktop Shell

**Features**: `F-30` (storage), `F-36` (live runners), `F-44`, `F-45`, `F-46`, `F-48` (OpenAI/ChatGPT, `D-16`), `D-03` (Electron shell), `D-14`, `D-15`.

| Step | Area | Work | Verification ("Done when") |
|---|---|---|---|
| 7.0 | `internal/runners/openai` | `OpenAIRunner` (`controlled` mode for ChatGPT/OpenAI API via `internal/egress`, full `run_context_turn` capture, answering model verification, `F-48`, `D-16`) | Isolation, model verification, and context ledger tests pass |
| 7.1 | `internal/runners/codex` | Live-verify Codex CLI isolation (`CODEX_HOME`, `--ephemeral`, `--ignore-user-config`, `AGENTS.md`, JSONL trace) and implement `CodexRunner` (`ReportsModel=false`, `ReportsCost=false`, `SkillInstall="workdir-skills"`) | Isolation test passes; verdict UI shows `model: unverified` and `cost_source: price_table` |
| 7.2 | `internal/runners/antigravity` | Live-verify `agy -p --output-format stream-json` isolation (`HOME=<temp>`, state cleanup, plugin install) and implement `AntigravityRunner` (`ReplaceSystemPrompt=false`, `SkillInstall="home-install"`) | Isolation & trace normalization tests pass |
| 7.3 | `examples/plugins/storage-sample` | Sample `storage` plugin (`storage/push`, `storage/pull`, `storage/list`, `age`-archive only + `D-10b` consent gate) (`F-30`) | Conformance & `D-10b` consent gate tests pass |
| 7.4 | `internal/publish` | Live agent client read-only status check by default + opt-in live install showing exact command/target path, requiring explicit confirmation (never from event/batch), recording prior state & undo command, and running a non-destructive smoke test strictly separated from `slot-k` (`F-44`) | Integration test: read-only check alters nothing; opt-in install records prior state, undo command, and `deployment_smoke_test`, leaving `slot-k` isolation allow-list unaffected |
| 7.5 | `internal/tutorial`, `web/` | Declarative Git-based prompt/skill workshops (`config.yml`, starter, cases/graders, hints, verified answer, `F-45`), exporting verified A/B experiments as workshop steps & guided UI walkthroughs (`F-46`, `D-15`) | E2E test: 3-step workshop loads starter, grades wrong/right edits automatically, shows answer diff; exporting an experiment produces a valid importable step; a workshop that declares `mcp_servers` or an uninstalled `plugin` grader is refused; `allowedTools` wait for learner approval |
| 7.6 | `desktop/` (Electron) | Thin Electron shell spawning `zoorompt` Go binary, reading `session.json`, loading `http://127.0.0.1:<port>` with zero shell-specific UI bindings (`D-03`) | Same React bundle runs unmodified in browser and Electron |

---

## 4. Verification traceability matrix

| Category | IDs | Primary Automated Verification |
|---|---|---|
| Prompts, Compile & Diff | `F-01`, `F-02`, `F-03`, `F-37` | Manifest hash property tests, EN/KR Change Unit golden fixtures, pre-flight frontmatter/link/token compiler tests, save-as-version browser E2E |
| Isolation, Context, Playground & Runners | `F-04`–`F-10`, `F-32`, `F-35`, `F-36`, `F-38`, `F-39`, `F-47`, `F-48`, `D-09`, `D-16` | Slot path identity, `controlled` API-key & `auth_mode` fingerprint, `system/init` allow-list failure, hardened Capture Proxy + per-turn `run_context_turn` + dummy-key injection, exploratory verdict-isolation, 3-turn scenario replay, Ollama loopback & OpenAI tests |
| Verdicts, Visual Debugger & UI | `F-11`–`F-15`, `F-40` | `hr-skill-lite` round 1 / R3 / J golden replay, 6 `trace_step` & 9 `behaviour_event` tests, visual decision timeline + divergence alignment E2E, synchronized v1↔v2 output/context diff, server-masked blind-vote network/DOM test, CSV/JSON export |
| Guides & Review | `F-16`–`F-19` | Layer composition test, citation/span verifier (`uncited`) test, review-table isolation test, per-project cache hit test |
| Analysis & History | `F-20`–`F-24`, `F-34` | Data-only lens registration test, multi-model side-by-side analysis test, claim state transition test, sentence search test, `Q-04` evidence-level derivation test |
| Storage, Backup, Sync | `F-25`–`F-27`, `D-10b`–`D-10f`, `D-12`, `D-18` | Dual SQLite/Postgres 39-table append-only migration tests, `VACUUM INTO`+`age` Tar-Slip-safe restore test, symlink/remote-mount detector test, egress-routed Postgres RLS refusal (38 tables) + `local-only` exclusion + fail-closed `redactor` test |
| Plugins, Catalog & Security Guard | `F-28`–`F-33`, `F-41`, `F-49`, `D-10e`, `D-17` | Unpinned git refusal, Install Guard static scan, pre-spawn `tree_sha256` tampering (`-32008`), Python stdio linter E2E, framing fail-fast, data-class restart, `cleanedTraceBlob`-only `run.completed`, host-derived `requestLlmCall`, scanned candidate-only fix, declarative UI card sanitization |
| Publish & Tutorials | `F-42`–`F-46` | Cross-vendor bundle validator tests, GitHub `egress` `shareable`-only & provenance test, live smoke-test isolation check, 3-step model-specific workshop grading & experiment-to-tutorial export test |
| Security & Non-functional | `N-01`–`N-12`, `D-18` | `127.0.0.1`/single-use `#code`/`Host`/`Origin`/`Sec-Fetch-Site`/CSP/opaque `<iframe sandbox>` XSS suite, anti-injection judge/fix tests, `egress` rule-table & loopback dial-hook tests, `CGO_ENABLED=0` build check, `git rev-parse` refusal check, keychain secret-leak scan |

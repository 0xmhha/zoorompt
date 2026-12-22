# zoorompt design

Status: draft for review (2026-12-15). Implements [`01-requirements.md`](01-requirements.md);
decisions are cited as `D-nn` from [`00-decisions.md`](00-decisions.md). Plugin details are in
`04-plugin-api.md`; this document fixes only what the core needs from plugins.

Facts marked *(checked)* were verified on this machine on 2026-12-15 (Claude Code 2.1.347,
Antigravity CLI `agy` 1.5.26) or read from an existing trace. Facts marked *(docs)* come from vendor
documentation and were not run. Everything else is design.

## 1. Components

```
                 browser / Electron (later)
                         | HTTP + WebSocket, 127.0.0.1, token
+------------------------v-------------------------------------------+
| zoorompt (one Go binary)                                           |
|  api        REST + WS, serves the bundled React UI                 |
|  diff       manifest SHA-256, import checks (F-37), change units   |
|  engine     experiments and playground runs (D-13)                 |
|  runners    claudecode, claudeapi (core); codex, antigravity later |
|  capture    local recording proxy for the system prompt (5.3)      |
|  trace      normalise traces, behaviour events & divergence diff   |
|  grade      graders, verdicts, statistics                          |
|  review     guide composition, reviewer sessions                   |
|  analyse    lenses, analyses, claims, suggestions                  |
|  publish    release packager, GitHub & live check (D-14)           |
|  tutorial   Git-based workshops & learner grading (D-15)           |
|  store      SQLite (records) + blob folder (content-addressed)     |
|  egress     the only path to the network; checks data class        |
|  plugins    host: spawn, JSON-RPC over stdio, permissions, events  |
|  backup     snapshot, compress, encrypt, copy                      |
|  sync       Postgres + S3-compatible storage (phase 6)             |
|  secrets    OS keychain                                            |
+--------------------------------------------------------------------+
        | child processes                     | child processes
   claude / codex / agy (one per run)    plugin processes
```

Go packages follow the boxes (`internal/api`, `internal/engine`, ...). OS-specific code (keychain,
iCloud path, file permissions, plugin sandbox) sits behind interfaces in `internal/osx` with a
`darwin` implementation only (D-08). Dependencies stay CGO-free (N-06): `modernc.org/sqlite`,
`jackc/pgx`, `zalando/go-keyring` (calls `/usr/bin/security` on macOS), `filippo.io/age`.

Data folder: `~/Library/Application Support/zoorompt/` (`zoorompt.db`, `blobs/`, `runs/`,
`plugins/`, `logs/`), mode 0700. It is never inside a git repository; the binary refuses a data
folder that `git rev-parse` resolves (N-07).

## 2. Local server security (N-03)

1. Listen on `127.0.0.1:<random free port>`. Never `0.0.0.0`, never `localhost` (it can resolve to
   `::1` or be remapped).
2. A 256-bit token is generated per launch and written to `<data>/session.json` (mode 0600) with the
   port. The binary opens the UI at `http://127.0.0.1:<port>/#token=<token>`; the fragment is not
   sent to the server or written to history by most browsers' referrer logic. The UI moves it into
   memory and clears the fragment.
3. Every request needs `Authorization: Bearer <token>`. The WebSocket sends the token in its first
   message; the server closes the socket if it is missing or wrong within 2 seconds.
4. `Host` must be `127.0.0.1:<port>` (blocks DNS rebinding). `Origin`, when present, must be
   `http://127.0.0.1:<port>`; requests with another Origin are refused (blocks cross-site requests
   from pages the user has open).
5. No CORS headers are ever sent. Responses carry `Cache-Control: no-store` and
   `Content-Security-Policy: default-src 'self'` (blocking remote images, embeds, or scripts from
   making browser network requests that bypass `egress`, N-01).
6. The Electron shell (later) reads `session.json` and passes the token the same way.

## 3. Prompt versions and change units

### Content addressing (F-01)

A prompt version is a file or a folder. Its ID is `sha256` of a manifest: one line per file,
sorted by path, `path\tmode\tsha256(bytes)`. Bytes are hashed as they are, without normalising
line endings, because a format change is itself something to test. Each file body is a blob.
`.git/`, `.DS_Store`, and any folder named `private` are skipped and listed in the import report.

### Change units (F-02)

Units are computed from the text, per file, in three passes:

1. **Blocks.** Markdown is parsed into blocks: front matter keys, headings, paragraphs, list items,
   table rows, code blocks. Blocks of A and B are aligned by an LCS over their normalised hashes
   (whitespace collapsed). A block found at another position with the same hash is `reorder`.
   Same normalised text with different bytes (indentation, markup, punctuation spacing) is
   `format`.
2. **Sentences.** Inside an aligned block whose text changed, sentences are split (rules for
   English and Korean: `.`, `?`, `!`, `다.`, `요.`, line ends in lists) and aligned again.
3. **Words.** Inside an aligned sentence pair, a word diff gives `modify` at word scope when at most
   three words changed; otherwise the sentence is `modify` at sentence scope.

Each unit stores: kind (`add`, `remove`, `modify`, `reorder`, `format`), scope (`word`, `sentence`,
`structure`), file, A range, B range, A text hash, B text hash. Sentence hashes let F-24 search a
sentence's history across experiments.

### Import-time structural validation (F-37)

At import time (`internal/diff`), before any model call, the importer runs deterministic zero-cost
checks: `SKILL.md` YAML frontmatter parsing (`name`, `description`), existence of relative
referenced resource files, and the `private/` exclusion report (F-01). Per-section token budget
estimates and cross-harness compatibility checks live in phase 3 as a built-in/sample `linter`
plugin (F-29/F-30) so core import checks and the linter extension point do not overlap.

## 4. Cases, scenarios and graders (F-04, F-39)

A case is a user message (or a multi-turn `scenario`), input files, and graders. The `claude plugin eval`
folder format is imported as it is; its graders map to:

| Grader kind | Checks |
|---|---|
| `file` | a file exists, matches a glob, size range |
| `regex` | a pattern in a written file or the final reply, with `must` or `must_not` |
| `behaviour` | a behaviour event exists or not, for example no `install_attempt` (section 7) |
| `llm` | a judge model answers a rubric question; judge model and effort are recorded |
| `plugin` | a grader plugin returns pass, fail, or error with a reason |

Input files are copied into the run's working folder before the run. Inputs may come from a
project folder; the import refuses any path with a `private` segment.

### Multi-turn scenarios and replay (F-39)

Interactive sessions from the playground (F-38) can be saved as a replayable scenario
(ordered user turns, initial input files manifest, and optional mocked tool responses). Two limits
apply:

1. **Mocked tool replay is `ClaudeAPIRunner` / `controlled` only**: mocked tool results cannot be
   injected into `claude -p`. Mocked runs include a `mock` flag in their environment fingerprint
   (F-08) and never feed a verdict alongside unmocked runs.
2. **CLI unmocked multi-turn**: running unmocked multi-turn inside a single `claude -p` process
   without session persistence (via `stream-json` input) is verified in phase 0 (Spike E) before
   phase 2 commits to it.

A formal experiment runs a scenario through a case: the case sets `scenario_id` instead of
`message_blob` and adds the graders. Experiments and verdicts therefore refer only to cases.

## 5. Runs

### 5.1 Runner interface

```go
type Runner interface {
    Name() string
    Version(ctx context.Context) (string, error)   // pinned per experiment
    Capabilities() Capabilities
    Prepare(ctx context.Context, spec RunSpec) (Prepared, error) // temp home, workdir, skill install
    Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error)
}

type Capabilities struct {
    ReplaceSystemPrompt bool // controlled mode (D-04)
    CaptureSystemPrompt bool // harness mode can record what was sent (5.3)
    NoPersistence       bool // session not written, or written only into the temp home
    ReportsModel        bool // trace names the model that answered (F-07)
    ReportsCost         bool // trace has a cost; otherwise tokens x price table
    ReportsLoaded       bool // trace lists the skills, plugins, tools, MCP servers loaded (F-05)
    SkillInstall        string // "plugin-dir", "workdir-skills", "home-install"
}
```

`RunSpec` holds the prompt version folder, case, model, effort, harness mode, the system prompt for
controlled mode, allowed tools, declared MCP servers, timeout, and the slot (5.4). `RunResult` holds
exit status, final reply, written files, usage, cost, answered models, the loaded list, and the
blob IDs of the raw trace and stderr. Runners are trusted core code (F-32): `EventSink` is
write-only from the runner to the engine, and nothing else can write to a running process.

### 5.2 Claude Code runner

Command, per run *(flags checked in `claude --help` 2.1.347)*:

```
claude -p <message> --output-format stream-json --verbose
  --model <model> --effort <effort>            # never --fallback-model (F-07)
  --plugin-dir <prompt version folder>
  --setting-sources ""                         # no user, project, or local settings
  --strict-mcp-config --mcp-config <declared or empty>
  --no-session-persistence
  --permission-mode dontAsk --allowedTools <declared>
  [controlled] --bare --system-prompt-file <file>
cwd = <slot workdir>
env = only PATH, HOME=<temp home>, CLAUDE_CONFIG_DIR=<temp home>/.claude, TMPDIR=<temp>,
      the auth variable, ANTHROPIC_BASE_URL=<capture proxy> (harness mode)
```

The environment is built from an empty map, never inherited, so no variable from the author's
shell reaches the run.

What the trace gives *(checked in a stream-json trace from Claude Code 2.1.345)*:

| Need | Field |
|---|---|
| What was loaded (F-05) | `system/init`: `skills`, `plugins`, `tools`, `mcp_servers`, `memory_paths`, `cwd`, `model`, `claude_code_version` |
| Model that answered (F-07) | `assistant.message.model` on every turn; `result.modelUsage` keys |
| Cost, tokens, time (F-10) | `result.total_cost_usd`, `usage`, `duration_ms`, `num_turns` |
| Denied commands (F-12) | `result.permission_denials`, tool results with `is_error` |

The same trace shows a gap: a run made with `--plugin-dir` alone listed 19 skills, 3 built-in
plugins, and the plugin under test. Bundled skills such as `dataviz` and `deep-research` were
loaded. The hr-skill-lite experiments therefore ran with harness skills present, so R1 is not met
by `--plugin-dir` alone.

**Isolation check (replaces the self-report check of F-05).** Before grading, the engine compares
`system/init` with the experiment's allow-list: the plugin under test plus the harness's own
built-ins, recorded once per experiment as part of the environment. Anything else loaded (a user
plugin, a CLAUDE.md in `memory_paths`, an MCP server, a different `cwd`) fails the run as an
environment failure. In `harness` mode the built-ins are part of the harness being measured and
are allowed; in `controlled` mode `--bare` is used, and whether bundled skills still load under it
is checked in phase 1 and recorded.

**Constraint found.** `--bare` accepts only `ANTHROPIC_API_KEY` or an `apiKeyHelper` for
authentication; OAuth and the keychain are not read *(checked, `--help`)*. Controlled mode therefore
needs an API key, while harness mode can use the author's subscription. Decided in D-09: without a
key, controlled mode fails; it never runs without `--bare`. The authentication path (`auth_mode`:
`oauth`, `api_key`, `api_key_helper`) is part of the run environment (section 6).

### 5.3 What the system prompt was (F-06)

Correction to D-04: `--system-prompt-snapshot` records the system prompt to reuse it on later
turns of the same conversation; it does not export the prompt *(checked, `--help`)*. It cannot be
how the tool stores the prompt that was sent.

Design instead: in `harness` mode the runner sets `ANTHROPIC_BASE_URL` to a capture proxy inside
the zoorompt process, on `127.0.0.1` with a per-run path secret. The proxy forwards each request
unchanged to the real endpoint and stores, per request, only the `system` field and the `tools`
list as blobs, plus their hashes in the run record. It never stores headers, so credentials are not
written anywhere. The proxy passes streaming responses through without buffering.

If the harness ignores `ANTHROPIC_BASE_URL` for the auth in use, the run records
`system_prompt_hash = unknown` and the fingerprint says so; the experiment still runs. This is
verified in phase 1.

### 5.4 Slots and the working folder

Paths appear in the harness system prompt (`cwd`, env info) unless they are excluded. The hr-skill-lite
runs used random temp folders, so A and B saw different paths. Design: the engine keeps N slots
(N = concurrency). Slot `k` always uses `<data>/runs/slot-k/home` and `<data>/runs/slot-k/work`,
emptied and recreated before each run, outside any git repository. The A and B runs of the same
case and repeat use the same slot, one after the other, so their paths are identical. After a run
the slot's contents are moved to `<data>/runs/<run id>/` and collected (F-10); a `private` folder
is deleted without being read.

### 5.5 Claude API runner

Calls the Messages API directly with the prompt version's text as the system prompt (always
`controlled`), no tools unless the case declares them, a fixed `max_tokens`, and the model and
effort of the experiment. The response's `model` field gives the answering model. This runner
tests system prompts, not skills.

### 5.6 Codex and Antigravity (F-36)

| Check | Codex CLI *(docs)* | Antigravity CLI `agy` 1.5.26 *(checked, `--help` only)* |
|---|---|---|
| Non-interactive mode | `codex exec`; JSONL events with `--json` | `agy -p`; `--output-format stream-json`; also an `acp` stdio server |
| Model, effort | `-m`; effort through `-c model_reasoning_effort=...` (exec support not confirmed) | `--model`, `--effort low..max` |
| No persistence | `--ephemeral` | none seen; conversations are saved (`agy conversations clean`) |
| Isolate user state | `CODEX_HOME=<temp>` relocates config, auth, logs, sessions; `--ignore-user-config` | state in `~/.gemini/antigravity-cli/`; no home flag seen; `--settings` applies settings for one session |
| Replace system prompt | `model_instructions_file` replaces the built-in instructions | no flag seen |
| Project instructions | `AGENTS.md` from the git root down to cwd, and from `CODEX_HOME`; no flag to disable, so a temp `CODEX_HOME` and a workdir outside git are needed | not checked |
| Skill format | folder with `SKILL.md` (`name`, `description`), found in `.agents/skills` from cwd up to the repo root and in `$HOME/.agents/skills` | own plugin format (`plugin.json` at root or `.antigravity-plugin/`); `agy plugin validate` on a Claude Code plugin says `plugin install` converts it |
| Trace | `thread.*`, `turn.*`, `item.*` (agent message, reasoning, command execution, file change, MCP tool call); `turn.completed` has token usage | stream-json schema not checked (no run made) |
| Model that answered | not in the documented events | not checked |
| Cost | not in the stream; tokens x price table | not checked |
| Sandbox | `--sandbox read-only / workspace-write / danger-full-access` | `--sandbox`, `--mode` |

Conclusion for the interface: both have a non-interactive mode, so neither is review-only. Codex
fits `Capabilities` with `ReportsModel = false`, `ReportsCost = false`, `SkillInstall =
"workdir-skills"`; the engine then marks the model as `unverified` instead of failing the run, and
computes cost from tokens. Antigravity fits with `SkillInstall = "home-install"` and
`ReplaceSystemPrompt = false`; its isolation (does `HOME=<temp>` move its state?) and trace schema
are checked in phase 7 before its runner is written. The `Capabilities` fields above exist because
of these gaps; the verdict screen shows which ones a run lacked.

## 6. Experiments (F-09)

1. **Criteria first.** An experiment stores, before any run: the question, the target cases, the
   pass line in words, and the decision rule (section 8). The engine refuses to start without them;
   once a run exists they are read-only (N-04).
2. **Order.** For case `i` and repeat `r`, the pair runs A then B when `(i + r)` is even, else B
   then A, on the same slot. This balances order and time of day across arms.
3. **Environment.** The fingerprint (F-08) is computed once at start and checked on every run:
   runner, runner version, mode, `auth_mode` (D-09), model, effort, tools, settings hash,
   allow-list hash, OS version.
   A run whose fingerprint differs (for example the CLI updated mid-experiment) is an environment
   failure. Comparing a `harness` experiment with a `controlled` one whose `auth_mode` differs is
   allowed but shown with a confound warning, and the tool offers to rerun the harness experiment
   with the same API key (D-09).
4. **Cost.** The estimate is the mean cost of past runs with the same runner, model, and case, or a
   per-model default from a price table, times runs. The cap is checked after each run; when the
   next pair would exceed it, the experiment pauses and asks.
5. **Cancel.** Kills the run's process group, marks the run `cancelled`, keeps what was collected.

### Playground / exploratory runs vs formal experiments (F-38, D-13)

Rapid editing needs fast feedback without forcing formal criteria and repeated A/B
runs on every edit. Playground runs reuse the isolated `slot-k` runner and capture proxy, and obey
the same cost caps (N-05), egress rules (section 13), and class rules (D-10f). They carry
`run_kind = exploratory` with `experiment_id = null`. Verdicts read `run_kind = experiment` rows
only; a test asserts that exploratory and tutorial runs never enter one. Promoting a playground run
creates a new `case`, or a `scenario` and a `case` that wraps it (F-39), and runs a fresh formal
experiment; the exploratory run itself is never moved into an experiment.

## 7. Traces, behaviour events and divergence debugging (F-12, F-40)

Each runner's raw trace is stored as a blob and normalised into events:

| Event | From (Claude Code) |
|---|---|
| `tool_call` (tool, input digest) | `assistant` content `tool_use` |
| `tool_result` (ok or error, output digest) | `user` content `tool_result` |
| `command` (argv digest) | `Bash` tool calls |
| `file_read`, `file_write` (path) | `Read`, `Write`, `Edit` calls |
| `permission_denied` | `result.permission_denials`, sandbox denial messages |
| `install_attempt` | commands matching `pip`, `npm`, `brew`, `uv`, `go install` |
| `network_attempt` | `curl`, `wget`, web tools |
| `skill_load` | `Skill` tool calls |

**Environment failures.** A run is an environment failure, not a prompt failure, when: the
isolation check failed, the fingerprint differed, the API returned a rate limit or server error,
the process crashed or timed out without a model turn, or the run failed and its last error event
is a sandbox or permission denial of a command the case allows. Environment failures are counted
apart and excluded from the verdict's denominator; the verdict shows how many there were. With
this rule the two denied-`find` failures of the hr-skill-lite J runs are environment failures
(F-12 done-when).

### Trace divergence and Change-Unit step debugger (F-40)

To turn raw traces into an interactive debugger (analogous to source-mapped step debugging):

1. `internal/trace` aligns the normalized event streams (`behaviour_event` + turn sequence) of a
   paired Arm A run and Arm B run for the same case.
2. It computes the **first divergence point**: the earliest step where tool selection, command
   argv digest, skill load, permission denial, or error status diverges between A and B.
3. Each step exposes the active prompt version's `change_unit` list and skill-load references so
   the UI can synchronize the trace timeline slider with the A/B prompt diff.

## 8. Verdicts (F-11)

Per case, with `k_A`, `k_B` passing runs out of `n_A`, `n_B` valid runs (environment failures
removed), the 9-4 rule from the handbook, as used by `tools/skill-ab`:

| Condition | Verdict |
|---|---|
| all runs pass on both arms | Tie |
| no run passes on either arm | Hold |
| `k_A = k_B` otherwise | Tie, unstable |
| `k_B > k_A` | B wins |
| `k_A > k_B` | A wins |

The same table is computed per grader. Fisher's exact test (two-sided) is shown per case and per
grader with its p-value and the run counts, labelled as descriptive because the runs per case are
few. Adoption line: B may be adopted when no case is "A wins" and every target case is "B wins" or
a full-pass tie, and no grader outside the change's intent got worse. The tool shows the result of
the rule; the author decides.

## 9. Guides and review (F-16 to F-19)

- A guide entry is a short rule with its source URL, fetch date, quoted span, and content hash.
  Layers: `common`, `vendor/<vendor>`, `model/<model>`. A guide set is the list of entry hashes
  composed for a target model, stored as one record so a review names exactly what it used.
- A review runs through the Claude API runner (or another runner in `controlled` mode with no
  tools), in its own process, with the prompt version and the guide set as input. Its records are
  in tables the run engine never reads; a test asserts that no run's input includes a review blob
  (F-18).
- Each finding must cite a guide entry ID and quote the span it rests on; the core checks that the
  ID exists in the set and the quote occurs in the entry. A finding that fails the check is stored
  as `uncited`.
- Cache key: (prompt version, guide set, reviewer model, effort, review lens version).

## 10. Analysis and claims (F-20 to F-24)

- A lens is a versioned record: name, question, input selector (which change units, which runs,
  which traces), output schema. The first lenses: sentence added, removed, modified; word replaced;
  reorder; format; behaviour difference; environment failures.
- An analysis stores lens version, analyser model, effort, inputs (hashes), output, and cost.
- A claim stores its text, the analysis it came from, the runs it cites, and a status
  (`hypothesis`, `verified`, `refuted`). Linking a follow-up experiment makes its verdict move the
  status by a rule set at link time.
- A suggestion is a new prompt version whose parent is version B and whose origin is the claim or
  review finding it came from. It is never adopted; "start experiment" fills A and B.

## 11. Data model (R9)

All records are append-only (N-04). IDs are content hashes for content, ULIDs for events.

Data classes (D-10f): a project has a class. Prompt versions and cases keep global content-hash
IDs (F-01) and belong to projects through membership tables; their class is the strictest class
of all projects they belong to (`shareable < redacted < local-only`), so the same bytes never have
two classes. Importing content that raises the class of objects in other projects asks first.
No class is stored on a prompt version or case: it is derived, so raising it never edits a row
(N-04). A prompt version produced by a suggestion (F-23) also gets a `version_floor` row with the
class of its source claim or review; its class is the strictest of its projects and its floor rows.
Experiments, runs, analyses, and claims take the strictest class of their project, prompt versions
A and B, and cases; a review takes the strictest of project and prompt version; a suggestion takes
at least the class of its source claim or review.

| Table | Key columns |
|---|---|
| `project` | `id`, `name`, `data_class`, `created_at` |
| `project_prompt` | `project_id`, `version_id`, `added_at` |
| `project_case` | `project_id`, `case_id`, `added_at` |
| `project_scenario` | `project_id`, `scenario_id`, `added_at` |
| `prompt_version` | `id` (manifest hash), `parent_id`, `label`, `kind` (file, skill, plugin), `manifest_blob`, `created_at` |
| `version_floor` | `version_id`, `data_class`, `source_kind` (claim, review), `source_id`, `added_at` |
| `change` | `id`, `a_version`, `b_version`, `created_at` |
| `change_unit` | `change_id`, `seq`, `kind`, `scope`, `file`, `a_range`, `b_range`, `a_text_hash`, `b_text_hash` |
| `sentence` | `text_hash`, `text_blob`, `lang` (for history search) |
| `environment` | `id` (fingerprint hash), `runner`, `runner_version`, `mode`, `auth_mode`, `model`, `effort`, `tools`, `settings_hash`, `allow_list_hash`, `os` |
| `case` | `id` (hash of message or `scenario_id`, inputs, graders), `suite`, `message_blob`, `scenario_id` (nullable), `inputs_manifest`, `graders_blob` |
| `scenario` | `id` (hash of turns, inputs, mocked tools), `name`, `turns_blob`, `inputs_manifest`, `mock_tools_blob`, `created_at` (F-39) |
| `experiment` | `id`, `project_id`, `change_id`, `environment_id`, `criteria_blob`, `runs_per_case`, `cost_cap`, `status`, `created_at` |
| `experiment_case` | `experiment_id`, `case_id`, `is_target` |
| `run` | `id`, `run_kind` (experiment, exploratory, tutorial), `experiment_id`, `project_id`, `version_id`, `environment_id`, `case_id`, `scenario_id`, `arm`, `repeat`, `slot`, `order`, `status` (passed, failed, env_failed, cancelled), `env_failure_reason`, `system_prompt_hash`, `answered_models`, `cost_usd`, `cost_source`, `tokens_in`, `tokens_out`, `duration_ms`, `started_at` |
| `run_artifact` | `run_id`, `kind` (trace, reply, stderr, file, system_prompt, loaded_list), `path`, `blob` |
| `grader_result` | `run_id`, `grader_id`, `result`, `reason`, `judge_model`, `judge_effort` |
| `behaviour_event` | `run_id`, `seq`, `kind`, `subject`, `detail_hash`, `is_error` |
| `verdict` | `experiment_id`, `case_id`, `grader_id` (null for the case), `k_a`, `n_a`, `k_b`, `n_b`, `env_failures`, `result`, `fisher_p` |
| `vote` | `experiment_id`, `case_id`, `pair`, `shown_first`, `choice`, `voter`, `at` |
| `guide_entry` | `hash`, `layer`, `source_url`, `fetched_at`, `quote`, `text_blob` |
| `guide_set` | `id`, `target_model`, `entry_hashes` |
| `review` | `id`, `project_id`, `version_id`, `guide_set_id`, `model`, `effort`, `lens_version`, `output_blob`, `cost_usd` |
| `review_finding` | `review_id`, `seq`, `range`, `severity`, `entry_hash` or `uncited`, `message`, `fix_version_id` |
| `lens` | `name`, `version`, `definition_blob` |
| `analysis` | `id`, `experiment_id`, `lens`, `lens_version`, `model`, `effort`, `inputs_hash`, `output_blob`, `cost_usd` |
| `claim` | `id`, `analysis_id`, `text`, `cited_runs`, `status`, `followup_experiment_id` |
| `plugin` | `id`, `source`, `commit`, `manifest_blob`, `granted_permissions`, `installed_at` |
| `release` | `id`, `project_id`, `version_id`, `target_format`, `repo_url`, `git_ref`, `commit_sha`, `provenance_blob`, `published_at` |
| `deployment_smoke_test` | `id`, `release_id`, `client_name`, `client_version`, `prior_state`, `undo_command`, `status`, `log_blob`, `tested_at` |
| `tutorial_progress` | `id`, `workshop_id`, `step_id`, `version_id`, `run_id`, `status`, `updated_at` |
| `audit` | `seq`, `at`, `actor`, `action`, `target`, `destination` (every egress and install) |

A `CHECK` constraint ties `run` columns to `run_kind` (D-13): an `experiment` run has
`experiment_id` and takes its project, version, and environment from the experiment; an
`exploratory` or `tutorial` run has `experiment_id = null` and must set `project_id`, `version_id`,
and `environment_id` itself, so its class (D-10f) and fingerprint (F-08) can be computed. Its class
is the strictest of its project, prompt version, and case or scenario. A scenario gets its class
through `project_scenario`, as a case does through `project_case`.

A `case` has exactly one of `message_blob` and `scenario_id`, enforced by a `CHECK` constraint. A
case that wraps a scenario takes its input files from the scenario, and its class is the strictest
of its own projects and the scenario's class, so wrapping never lowers a class.

Blobs live in `blobs/<first 2 hex>/<sha256>`, written to a temp file and renamed. The same schema
runs on SQLite and Postgres (D-07); migrations are plain SQL kept per dialect and tested on both.

## 12. Plugins and events (F-28 to F-34)

- The host starts each plugin as a child process with a minimal environment and talks JSON-RPC 2.0
  over stdio. Diagnostics use the LSP `Diagnostic` shape. Full API in `04-plugin-api.md`.
- The host enforces what it hands out: a plugin receives only events it subscribed to and whose
  data class its grant allows, and only the blobs referenced by that event. Network and file
  permissions are also enforced at the OS level with a `sandbox-exec` profile on macOS; that tool
  is deprecated by Apple, so this layer is best-effort and is tested on every macOS update
  (risk R-03).
- Events and what they carry: `prompt.changed` (text, to deterministic linters only, no network
  grant allowed), `prompt.saved` (version ID), `experiment.before` (experiment, read-only),
  `run.completed` (run record and artifacts, after the process has exited), `experiment.completed`,
  `analysis.completed`, `backup.scheduled`. No event is sent while a run is in progress (F-32).
- Fixes from formatters and reviewers come back as text edits; accepting one creates a prompt
  version, never an edit in place (F-33).
- Invariants (D-10e): a plugin never declares the data class or purpose of its own model calls;
  the host derives both from the active request and refuses calls outside one. One process per
  plugin; when a request's data class differs from the process's, the host restarts it, and its
  state folder is split by data class. A plugin that may receive `local-only` data has no network
  grant and no write scope under a synced folder. Host allow-lists for network are not offered
  until a host-side proxy enforces them. A `redactor` extension point joins F-30 in phase 4 (D-10c, D-12).

## 13. Data classes and egress (N-01, N-02)

All network access the Go process makes goes through `egress.Send(dest, payload, classes)`. A
CLI runner's child process connects on its own, so the engine calls `egress.Authorize` before it
spawns the process; both write an `audit` row. `dest` is one of `model_provider:<name>`, `cloud`,
`backup:<target>`, `github:<owner/repo>`, `plugin:<id>`. The rule table is in one file and has a test per row.

Model calls carry a purpose with a fixed payload; the host sets the purpose (D-10a):

| Purpose | Payload | `local-only` |
|---|---|---|
| `run` | prompt version, case (never `private/`) | allowed when the author starts the experiment, after cost and provider confirmation (N-01) |
| `judge` | final reply, declared output files, model and tool turns with `system/init`, stderr, and local paths removed | same provider and same `auth_mode` as the run, or a local model; another `auth_mode` needs the author's approval before the experiment starts |
| `review` | prompt version, guide set (F-18) | allowed when the author starts it; never from an event |
| `analyse` (includes F-23 suggestions) | analysis inputs | local model only (N-02) |

Other destinations: `cloud` never receives `local-only` (D-07, D-10c). `redacted` data follows
the `local-only` rules wherever `local-only` may go, unredacted. Where `local-only` may not go and
`shareable` may (cloud, external `analyse`, cross-provider `judge`, `plugin:<id>` with network or
synced-folder writes, exports for sharing), only the output of a redactor that ran and succeeded
is sent; with no redactor, or on its failure, the send is refused (D-12). For `github:<owner/repo>`
(D-14), only `shareable` versions and `shareable` cited provenance objects may be published
(narrowing D-12 explicitly under D-14, because redacting alters the content hash and invalidates
verified provenance); `egress` checks `max(version, every cited object)`. A model counts as local only
if the address actually dialled is loopback (`127.0.0.0/8`, `::1`), checked in the transport's
dial hook, with redirects refused (D-10d). Backups follow section 14.

## 14. Backup (F-26)

1. Snapshot with SQLite's `VACUUM INTO` to a temp file (consistent while the app runs).
2. Pack the snapshot and the blob folder into a tar stream, compress with zstd, encrypt with age
   (X25519 recipient; the identity lives in the keychain and is printed once as a recovery code).
3. Copy to a target: the iCloud Drive folder (`~/Library/Mobile Documents/com~apple~CloudDocs/zoorompt/`),
   the Google Drive desktop folder, or the Drive API with the `drive.file` scope. Blobs already in
   the previous backup are skipped by hash (incremental after the first).
4. Restore test: restore into a temp folder, compare record counts per table and blob hashes, and
   record the result. A backup without a passed restore test is shown as unverified.

Because backups are encrypted on the machine, the targets see only ciphertext. Decided in D-10b:
- `local-only` data may go to a backup target only inside this archive; the age identity is kept
  only in the non-synced local login keychain and a recovery code the author has confirmed.
- Backups stay full snapshots. Turning on a remote target lists the `local-only` projects it will
  include; creating a `local-only` project while a remote target is on asks again. Declining does
  not create the project; the author turns the remote target off or uses a separate data folder.
- A `local_disk` target counts as remote if, after resolving symlinks, it is under
  `~/Library/Mobile Documents`, `~/Library/CloudStorage`, Dropbox, OneDrive, an iCloud ubiquitous
  item, or a non-local mount. Other sync tools (Syncthing) cannot always be detected.

## 15. Cloud sync (F-27, phase 6)

Records sync by ID: push sends rows the cloud lacks, pull fetches rows the machine lacks; rows are
never updated, so there are no conflicts except `status` columns, which take the latest event.
Blobs go to object storage under their hash. Supabase is configured with a Postgres URL and S3
keys from the keychain. Row Level Security is required on every table; the sync refuses to run if
`pg_class.relrowsecurity` is false for any of them. Redacted copies have their own content
hashes, so how `redacted` data syncs (for example, publish-only snapshots) is defined before
phase 6 (D-12).

### 15.1 Publishing, release & live agent client integration (`internal/publish`, F-42 to F-44, D-14)

Once an author adopts a verified prompt/skill version (section 8), `internal/publish`
bridges the lab to production agent clients without ever mixing live client state with `slot-k`:

1. **Cross-vendor packaging (F-42)**: Builds deterministic target layouts from the immutable
   `prompt_version` manifest (Claude Code `.claude-plugin` + `marketplace.json`, Codex
   `.agents/skills/<name>/SKILL.md`, Antigravity `.antigravity-plugin/plugin.json`). Export to a
   local folder is the default; a synced folder follows D-10b and D-12. The Codex validator and the
   Antigravity layout are **unverified** until the spike before phase 5; a target without a CLI
   validator falls back to built-in schema checks.
2. **Provenance & GitHub publish (F-43)**: Requires effective class **`shareable` only** (narrowing
   D-12 explicitly under D-14 so published bytes always match the verified content hash).
   `provenance_blob` cites only `shareable` experiments, claims, and cases (others may be counted
   anonymously, e.g., "2 further experiments not shown", never named or quoted). `egress` verifies
   `max(version, every cited object) == shareable`, authenticates with the Keychain GitHub token
   (N-08; never in a URL or argv; a single-repository fine-grained token is recommended), and
   writes an `audit` row. Publishing is a separate, explicitly approved author action. It opens a
   PR from a new branch, or creates a tag or Release on a merged commit; it never pushes to the
   default branch directly and never force-pushes.
3. **Live agent client verification & opt-in install (F-44)**: Defaults to a **read-only check**
   (whether the plugin is listed and its version). Live installation is strictly opt-in: before
   running, the UI shows the exact command and target path, requires explicit author confirmation
   (never triggered from an event or batch), records the prior state (installed version or absent)
   and exact undo command, and runs a non-destructive smoke check. Isolated `slot-k` experiments
   remain unaffected because `slot-k` uses a clean temporary `HOME` and `--setting-sources ""`.

### 15.2 Interactive tutorials & workshops (`internal/tutorial`, F-45, F-46, D-15)

Runs structured Git-backed prompt-engineering workshops inside an isolated tutorial
workspace without mixing learner runs into formal experiment verdicts:

- **Workshop package format**: A Git repository (pinned to a 40-hex commit SHA) or a local folder containing
  `config.yml` (id, name, level, tags, ordered `steps[]`) and per-step folders with `README.md`,
  `starter` prompt/skill, `cases/` + `graders`, optional `hints`, and `answer` (with optional
  verified A/B evidence explaining why the answer outperforms the starter).
- **Untrusted content**: A workshop is data. Import refuses `private` paths and never installs a
  plugin. Graders are limited to the non-code kinds of section 4 (`file`, `regex`, `behaviour`,
  `llm`) and `plugin` graders that are already installed and approved. A workshop cannot declare
  `mcp_servers`; its `allowedTools` need the learner's explicit approval before a run; cost
  estimates and caps apply (N-05).
- **Automated grading loop**: Loads starter files into a tutorial project, runs import validation
  + `internal/grade` (and optional `internal/review`) on learner edits, shows side-by-side diff
  against the reference answer on request, and records progress.
- **Self-authored playbooks (F-46)**: Exports an author's own verified A/B `experiment` + `claim`
  into a workshop step folder, only if every cited object (experiment, claim, versions, cases) is
  `shareable`, so empirical lessons become reusable team tutorials.

## 16. Risks

| ID | Risk | Handling |
|---|---|---|
| R-01 | A harness update changes the system prompt between A and B | Version pinned per experiment; fingerprint check per run (section 6, item 3) |
| R-02 | The capture proxy may not work with subscription auth | Record `unknown`; check in phase 1 (5.3) |
| R-03 | `sandbox-exec` is deprecated | Host-side enforcement is the primary control; OS layer tested per macOS update |
| R-04 | The 9-4 rule and Fisher's test on 3 to 5 runs per case have little power | Show counts and p-values together; never a single "significant" badge |
| R-05 | Bundled harness skills affect results in `harness` mode | Recorded in the allow-list and fingerprint; `controlled` mode measures without them |

## 17. Open questions

| ID | Question | Why it matters |
|---|---|---|
| Q-01 | Authentication for `controlled` mode: `--bare` needs an API key | Closed by D-09 |
| Q-02 | Which destinations `local-only` data may reach | Closed by D-10a to D-10f |
| Q-03 | Does `controlled` mode (`--bare` with an API key) honour `ANTHROPIC_BASE_URL`? If it does, controlled runs also go through the capture proxy | Checked in phase 0; decides whether the system prompt sent in controlled mode is recorded or only known |
| Q-04 | Where F-34 evidence links between a lint rule and experiments are stored, and how "reproduced across models" is counted. Candidate (agreed for review): an append-only `rule_evidence` table with `plugin_version_ref` (git commit, or manifest or folder hash for folder installs), `rule_id`, `experiment_id`, `supported_arm`, and direction `supports`, `contradicts`, or `withdrawn`; only the author links; a link counts when the supported arm meets the section 8 adoption line with at least one strict win (all ties do not count); `reproduced` needs two or more verified `run.answered_models`; contradicting links warn but do not lower the level; old plugin versions show as stale; a row's class is the strictest of its experiment and claim. The host computes the level; a level sent by a plugin is never trusted above `guide-only` | Re-checked against phase 1 traces, decided before phase 4; without it a rule's evidence level cannot rise above its manifest default |
| Q-05 | Does redaction apply to `run` and `judge` calls, or only to destinations `local-only` may not reach? | Closed by D-12 |
| Q-06 | Exploratory playground runs vs formal A/B experiments (`run_kind = exploratory` in append-only store vs ephemeral) and multi-turn scenarios (F-38, F-39) | Closed by D-13 |
| Q-07 | Scope of cross-vendor release packaging, `shareable`-only GitHub publish (narrowing D-12) and opt-in live agent client install/smoke test (F-42 to F-44) | Closed by D-14 |
| Q-08 | Tutorial engine placement (`internal/tutorial` core + `tutorialPack` plugin vs plugin-only) and workshop schema (F-45, F-46) | Closed by D-15 |

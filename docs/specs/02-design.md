# zoorompt design

Status: draft for review (updated 2026-12-22). Implements [`01-requirements.md`](01-requirements.md);
decisions are cited as `D-nn` from [`00-decisions.md`](00-decisions.md) (`D-01`–`D-18` approved).
Plugin protocol details are in [`04-plugin-api.md`](04-plugin-api.md); HTTP/WS contract is in
[`05-api-contract.md`](05-api-contract.md); Egress truth table and red-team tests are in
[`06-security-matrix-and-redteam.md`](06-security-matrix-and-redteam.md).

Facts marked *(checked)* were verified on this machine on 2026-12-15 / 2026-12-22 (Claude Code
2.1.347–2.1.354, Antigravity CLI `agy` 1.5.26, macOS `login.keychain-db`, Phase 0 Spikes A–E).
Facts marked *(docs)* come from vendor documentation and were not run. Everything else is design.

## 1. Components

```
                 browser / Electron (later)
                         | HTTP + WebSocket, 127.0.0.1, token
+------------------------v-------------------------------------------+
| zoorompt (one Go binary)                                           |
|  api        REST + WS, serves the bundled React UI (CSP, sandbox)  |
|  diff       manifest SHA-256, import checks (F-37), synced diff    |
|  engine     experiments and playground runs (D-13)                 |
|  runners    claudecode, claudeapi (Ph1); ollama (Ph4);             |
|             openai, codex, antigravity (Ph7)                       |
|  capture    local 127.0.0.1 proxy: context ledger & key injection  |
|  trace      6 decision steps, 9 behaviour events & divergence diff |
|  grade      graders (anti-injection judge), verdicts, statistics   |
|  review     guide composition, isolated zero-tool reviewer         |
|  analyse    lenses, analyses, claims, scanned suggestions          |
|  publish    release packager, GitHub & live check (D-14)           |
|  tutorial   Git-based workshops & learner grading (D-15)           |
|  store      SQLite + Postgres (39 append-only tables, D-18) + blobs  |
|  egress     SINGLE network gate (proxy, RLS, GitHub, loopback)     |
|  plugins    stdio JSON-RPC host, Install Guard, integrity, events  |
|  backup     VACUUM INTO, zstd, age, Tar-Slip-safe restore test     |
|  sync       egress-routed Postgres RLS check + S3 sync (phase 6)   |
|  secrets    non-synced local OS keychain                           |
+--------------------------------------------------------------------+
        | child processes                     | child processes
   claude / codex / agy (one per run)    plugin processes
```

Go packages follow the boxes (`internal/api`, `internal/engine`, ...). OS-specific code (keychain,
iCloud path, file permissions, plugin sandbox) sits behind interfaces in `internal/osx` with a
`darwin` implementation only (D-08). Dependencies stay CGO-free (N-06): `modernc.org/sqlite`,
`jackc/pgx`, `filippo.io/age`, and a thin `internal/osx` darwin wrapper calling
`/usr/bin/security -i` over `stdin` (`-X <hex>`, explicitly targeting `login.keychain-db`,
verified in Spike D 2026-12-22 so secrets never appear in `ps`/argv and never sync to iCloud
Keychain — replacing `zalando/go-keyring`'s `-w` argv path).

Data folder: `~/Library/Application Support/zoorompt/` (`zoorompt.db`, `blobs/`, `runs/`,
`plugins/`, `logs/`), mode 0700. It is never inside a git repository; the binary refuses a data
folder that `git rev-parse` resolves (N-07).

## 2. Local server and web UI security (N-03, N-10, D-18)

1. Listen on `127.0.0.1:<random free port>`. Never `0.0.0.0`, never `localhost` (it can resolve to
   `::1` or be remapped).
2. A 256-bit token is generated per launch and written to `<data>/session.json` (mode 0600) with the
   port. To avoid exposing long-lived tokens in URL history or `argv` (`N-10`, `D-18`), the
   browser bootstrap uses a single-use, 30-second `#code=<oneTimeCode>` exchanged via
   `POST /api/auth/exchange` for an `HttpOnly; SameSite=Strict` session cookie (or short-lived
   in-memory bearer token) plus a single-use WebSocket ticket; the UI clears the fragment
   immediately.
3. Every HTTP request needs valid session auth, exact `Host: 127.0.0.1:<port>` (blocks DNS
   rebinding), exact `Origin: http://127.0.0.1:<port>` when present, and
   `Sec-Fetch-Site: same-origin` on state-changing requests (blocks cross-site requests from other
   open tabs). The WebSocket authenticates in its first message within 2 seconds or closes.
4. No CORS headers are ever sent. Responses carry `Cache-Control: no-store`,
   `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and
   `Content-Security-Policy: default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'`
   (blocking remote images, embeds, or scripts from bypassing `egress`, N-01, and blocking clickjacking).
5. **Sandboxed untrusted artifact rendering (`N-10`)**: Untrusted LLM replies, traces, and context
   payloads render strictly as plain text or sanitized Markdown. Previewing written HTML/SVG
   artifacts (e.g., `output.html`) uses an opaque `<iframe sandbox>` without `allow-same-origin` or
   `allow-scripts`; raw downloads set `Content-Disposition: attachment`.
6. The Electron shell (later) reads `session.json` directly with zero URL fragment.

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

### Import-time structural validation and synchronized diffs (F-37, F-14)

At import time (`internal/diff`), before any model call, the importer runs deterministic zero-cost
checks: `SKILL.md` YAML frontmatter parsing (`name`, `description`), existence of relative
referenced resource files (enforcing canonical symlink-resolved containment, `N-12`), and the
`private/` exclusion report (F-01). Per-section token budget estimates and cross-harness
compatibility checks live in phase 3 as a built-in/sample `linter` plugin (F-29/F-30) so core
import checks and the linter extension point do not overlap.

For comparing any pair `(version A, version B)` or experiment (`F-14`), `internal/diff` produces a
synchronized comparison bundle aligning `change_unit` hunks with reply diffs (text/JSON), written
file diffs, decision-timeline divergence (`F-40`), per-turn context diffs (`F-47`), and metric
deltas.

## 4. Cases, scenarios and graders (F-04, F-39)

A case is a user message (or a multi-turn `scenario`), input files, and graders. The `claude plugin eval`
folder format is imported as it is; its graders map to:

| Grader kind | Checks |
|---|---|
| `file` | a file exists, matches a glob, size range |
| `regex` | a pattern in a written file or the final reply, with `must` or `must_not` |
| `behaviour` | a behaviour event exists or not, for example no `install_attempt` (section 7) |
| `llm` | a zero-tool judge model answers a rubric over nonce-delimited cleaned content (`N-11`); judge model and effort are recorded |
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
2. **CLI unmocked multi-turn *(checked, Spike E 2026-12-22, Claude Code 2.1.354)***: running
   unmocked multi-turn inside a single `claude -p --input-format stream-json --output-format
   stream-json --no-session-persistence` process retains conversation state across turns without
   writing persistent sessions (2-turn recall test returned `ACK1` then `ZOO42` with `returncode=0`).
   Phase 2 CLI unmocked multi-turn replay is confirmed feasible.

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
    ReplaceSystemPrompt bool   // controlled mode (D-04)
    CaptureSystemPrompt bool   // harness mode can record what was sent (5.3)
    CaptureFullContext  bool   // per-turn outbound context ledger available (F-47)
    NoPersistence       bool   // session not written, or written only into the temp home
    ReportsModel        bool   // trace names the model that answered (F-07)
    ReportsCost         bool   // trace has a cost; otherwise tokens x price table
    ReportsLoaded       bool   // trace lists the skills, plugins, tools, MCP servers loaded (F-05)
    LocalLoopbackOnly   bool   // eligible for local-only analyse/suggestions (D-10d, F-48)
    SkillInstall        string // "plugin-dir", "workdir-skills", "home-install", "system-prompt"
}
```

`RunSpec` holds the prompt version folder, case, model, effort, harness mode, the system prompt for
controlled mode, allowed tools, declared MCP servers, timeout, and the slot (5.4). `RunResult` holds
exit status, final reply, written files, usage, cost, answered models, the loaded list, and the
blob IDs of the raw trace and stderr. Runners are trusted core code (F-32): `EventSink` is
write-only from the runner to the engine, and nothing else can write to a running process.

### 5.2 Claude Code runner

Command, per run *(flags checked in `claude --help` 2.1.347 and 2.1.354)*:

```
claude -p <message> --output-format stream-json --verbose
  --model <model> --effort <effort>            # never --fallback-model (F-07)
  --plugin-dir <prompt version folder>
  --setting-sources ""                         # no user, project, or local settings
  --strict-mcp-config --mcp-config <declared or empty>
  --no-session-persistence --no-chrome
  --permission-mode dontAsk --permission-prompts none --allowedTools <declared>
  --max-budget-usd <run cap>                   # defense-in-depth cost cap (N-05)
  [controlled] --bare --system-prompt-file <file>
cwd = <slot workdir>
env = only PATH, HOME=<temp home>, CLAUDE_CONFIG_DIR=<temp home>/.claude, TMPDIR=<temp>,
      ANTHROPIC_BASE_URL=<capture proxy>, auth variable (ephemeral dummy key per D-18 for API key runs)
```

The environment is built from an empty map, never inherited, so no variable from the author's
shell reaches the run.

What the trace gives *(checked in stream-json traces from Claude Code 2.1.345 and 2.1.354)*:

| Need | Field |
|---|---|
| What was loaded (F-05) | `system/init`: `skills`, `plugins`, `tools`, `mcp_servers`, `memory_paths`, `cwd`, `model`, `claude_code_version` |
| Model that answered (F-07) | `assistant.message.model` on every turn; `result.modelUsage` keys |
| Cost, tokens, time (F-10) | `result.total_cost_usd`, `usage`, `duration_ms`, `num_turns` |
| Denied commands (F-12) | `result.permission_denials`, tool results with `is_error` |

**Spike A empirical finding *(checked 2026-12-22, Claude Code 2.1.354)***: Even under `--bare` +
`--system-prompt-file` + empty `HOME`/`CLAUDE_CONFIG_DIR` + `--setting-sources ""` +
`--strict-mcp-config`, `system/init` still lists 18 built-in bundled skills (`deep-research`,
`dataviz`, `code-review`, etc.) and 7 built-in `cc-plugin-*` entries. However, `--bare` eliminates
`memory_paths` (`null` vs auto-memory dir in `harness`), reduces active tools from 25 to 3, and
cuts outbound request size from 55.6 KB to 4.3 KB (a 13× reduction). For pure system-prompt tests
without skills, `--disable-slash-commands` may also be added.

**Isolation check (replaces the self-report check of F-05).** Before grading, the engine compares
`system/init` with the experiment's allow-list: the plugin under test plus the CLI version's
recorded built-in baseline (captured once per experiment as part of the fingerprint). Anything
outside the allow-list (a user plugin, a `CLAUDE.md` or unexpected `memory_paths` entry, an
undeclared MCP server, a different `cwd`) fails the run as `env_failed`. Note that under OAuth
`harness` mode, Claude Code reads subscription credentials from the user's Keychain/config;
setting `CLAUDE_CONFIG_DIR=<slot home>/.claude` while keeping `memory_paths` allow-list verified
prevents auto-memory bleed between runs.

**Constraint found.** `--bare` accepts only `ANTHROPIC_API_KEY` or an `apiKeyHelper` for
authentication; OAuth and the keychain are not read *(checked, `--help`)*. Controlled mode therefore
needs an API key, while harness mode can use the author's subscription. Decided in D-09: without a
key, controlled mode fails; it never runs without `--bare`. The authentication path (`auth_mode`:
`oauth`, `api_key`, `api_key_helper`) is part of the run environment (section 6).

### 5.3 Hardened capture proxy and session context ledger (F-06, F-47, N-10, D-18)

Correction to D-04: `--system-prompt-snapshot` records the system prompt to reuse it on later
turns of the same conversation; it does not export the prompt *(checked, `--help`)*. It cannot be
how the tool stores the prompt that was sent.

Design instead: in `harness` mode (and `controlled` if Spike C confirms) the runner sets
`ANTHROPIC_BASE_URL` to a hardened capture proxy inside `internal/capture`, bound strictly to
`127.0.0.1`:

1. **Proxy security (`N-01`, `N-08`, `N-10`, `D-18`)**: Each run receives a 256-bit random path
   secret checked in constant time; upstream forwarding targets only the verified provider host
   (never an open proxy; blocks SSRF and refuses redirects) and routes strictly through
   `internal/egress`. Auth headers (`Authorization`, `x-api-key`, `Cookie`) are never stored in
   blobs, DB rows, or logs. Under `D-18` (verified in Spikes B/C), API-key runs pass an ephemeral
   dummy token to the child CLI and `internal/capture` injects the real Keychain key outbound so a
   prompt-injected Bash call (`env`) cannot steal `ANTHROPIC_API_KEY`.
2. **Per-turn session context ledger (`F-47`)**: For each outbound turn request (`turn_seq = 1..T`),
   the proxy (or a direct API runner) stores `system_prompt` and `tools_schema` blobs + hashes
   (`run.system_prompt_hash`, `run.tools_hash`) and stages a `run_context_turn` record (blobs
   written immediately for crash safety; committed atomically with the terminal `run` row per §11)
   holding the sanitized outbound `messages_blob`, a canonical 9-kind `segments_json` breakdown
   (`harness_system`, `author_prompt`, `skill_body`, `tool_definitions`, `harness_reminder`,
   `user_input`, `assistant_history`, `tool_results`, `excluded_private`), token counts per
   segment, and cache read/creation tokens. Streaming responses pass through without buffering.

**Spikes B & C empirical findings *(checked 2026-12-22, Claude Code 2.1.354)***:
- **OAuth `harness` mode (Spike B)** honours `ANTHROPIC_BASE_URL=http://127.0.0.1:{port}/{secret}`,
  sending `POST /{secret}/v1/messages` with `Authorization` (forwarded untouched, never stored)
  and streaming SSE cleanly (`returncode=0`).
- **API-key `controlled` mode (`--bare`, Spike C)** also honours `ANTHROPIC_BASE_URL` and sends
  `x-api-key: <dummy>` (`has_authorization=false`), closing `Q-03` and validating outbound Keychain
  key injection (`D-18`) so the child CLI never holds the real `ANTHROPIC_API_KEY`.
- **Observed `/v1/messages` context structure**: top-level keys include `system` (a 3-block list
  carrying `cache_control` markers), `tools` (12 schemas in `harness` / 3 in `--bare`), `messages`
  (containing both `user` and injected `system` reminder roles), `thinking`, `context_management`,
  `output_config`. `internal/capture` uses this exact structure to classify `segments_json` (golden
  fixture in `testdata/fixtures/context/`).

If another CLI runner ignores `ANTHROPIC_BASE_URL` for a given auth mode, the run records
`system_prompt_hash = unknown`, `context_capture_status = partial | unknown`, and surfaces it in
the Context Inspector and fingerprint.

### 5.4 Slots and the working folder

Paths appear in the harness system prompt (`cwd`, env info) unless they are excluded. The hr-skill-lite
runs used random temp folders, so A and B saw different paths. Design: the engine keeps N slots
(N = concurrency). Slot `k` always uses `<data>/runs/slot-k/home` and `<data>/runs/slot-k/work`,
emptied and recreated before each run, outside any git repository. The A and B runs of the same
case and repeat use the same slot, one after the other, so their paths are identical. After a run
the slot's contents are moved to `<data>/runs/<run id>/` and collected (F-10); a `private` folder
is deleted without being read.

### 5.5 Direct API runners: Claude API, Local Loopback Ollama, OpenAI / ChatGPT (F-35, F-48, D-16)

- **Claude API runner (Phase 1)**: Calls the Messages API directly through `internal/egress`
  (`controlled` mode), records full per-turn `run_context_turn` directly (`F-47`), no tools unless
  the case declares them, fixed `max_tokens`, and verifies answering `model`.
- **Local Loopback / Ollama provider (Phase 4, `F-48`, `D-10a`, `D-10d`, `D-16`)**: Calls a local
  Ollama / OpenAI-compatible endpoint verified at dial time to resolve strictly to loopback
  (`127.0.0.0/8`, `::1`) with redirects refused (`D-10d`). Required to execute Phase 4 `local-only`
  analyses and suggestions locally, and also usable as a local runner.
- **OpenAI / ChatGPT API runner (Phase 7, `F-48`, `D-16`)**: Calls OpenAI Responses/Chat API
  through `internal/egress` (`controlled` mode) with full `run_context_turn` capture and answering
  model verification.

### 5.6 Codex and Antigravity (F-36)

| Check | Codex CLI *(docs; binary not installed on spike host)* | Antigravity CLI `agy` 1.6.3 *(empirically verified 2026-12-23)* |
|---|---|---|
| Non-interactive mode | `codex exec`; JSONL events with `--json` | `agy -p --no-server --output-format stream-json`; multi-turn via `--input-format stream-json`; also an `acp` stdio server |
| Model, effort | `-m`; effort through `-c model_reasoning_effort=...` (exec support not confirmed) | `--model`, `--effort none\|low\|medium\|high\|xhigh\|max` |
| No persistence | `--ephemeral` | `--no-server` avoids attaching to a shared local server; conversations persist inside `$HOME` (`agy conversations clean`) |
| Isolate user state | `CODEX_HOME=<temp>` relocates config, auth, logs, sessions; `--ignore-user-config` | `HOME=<temp>` isolates `$HOME/.gemini/config/plugins/<name>` (verified via `agy plugin install`); empty `HOME` prompts OAuth login, so headless isolated runs require auth seeding; `--settings` applies session-only settings |
| Replace system prompt | `model_instructions_file` replaces the built-in instructions | no flag seen |
| Project instructions | `AGENTS.md` from the git root down to cwd, and from `CODEX_HOME`; no flag to disable, so a temp `CODEX_HOME` and a workdir outside git are needed | not checked under authenticated run |
| Skill format | folder with `SKILL.md` (`name`, `description`), found in `.agents/skills` from cwd up to the repo root and in `$HOME/.agents/skills` | `.antigravity-plugin/plugin.json` (or root / `.gemini-plugin/plugin.json`) with `"skills": "./skills/"` string field; **`agy plugin validate --strict --json`** and **`agy plugin install/list/uninstall`** verified on `agy` 1.6.3 (0 errors, 0 warnings) |
| Trace | `thread.*`, `turn.*`, `item.*` (agent message, reasoning, command execution, file change, MCP tool call); `turn.completed` has token usage | stream-json payload schema pending authenticated live run |
| Model that answered | not in the documented events | pending authenticated live run (`unverified` fallback) |
| Cost | not in the stream; tokens x price table | pending authenticated live run |
| Sandbox | `--sandbox read-only / workspace-write / danger-full-access` | `--sandbox`, `--mode accept-edits\|auto\|plan` |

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

## 7. Traces, visual decision timeline, behaviour events and divergence debugging (F-12, F-40)

Each runner's raw trace is stored as a blob and normalised into three outputs:

1. **Cleaned trace (`cleaned_trace` blob)**: Model and tool turns with `system/init`, `stderr`,
   and local absolute paths removed. Only `cleaned_trace` is exposed to LLM judges (`D-10a`),
   grader/lens plugins, or `event/run.completed` (`04-plugin-api.md` §4.2).
2. **Decision timeline steps (`trace_step`, 6 kinds — beginner-friendly visual debugger, `F-40`)**:
   - `context_loaded` (what instructions, skills, and files entered the model this turn — linked to `run_context_turn`),
   - `llm_decision` (plain-language summary of what the model decided next + collapsible plan/reasoning summary),
   - `skill_invoked` (which skill/prompt instruction activated),
   - `tool_action` (which tool/command ran and its plain-language intent),
   - `observation` (tool output, written file, or error/denial returned),
   - `final_answer` (final output + pass/fail badge).
   In the UI, these render as an intuitive chronological node-and-arrow diagram understandable at a
   glance, with click-to-inspect technical details and linked prompt/Change-Unit highlights.
3. **Behaviour events (`behaviour_event`, 9 normalized kinds — grading & cross-arm diff, `F-12`)**:

| Event | From (Claude Code) |
|---|---|
| `tool_call` (tool, input digest) | `assistant` content `tool_use` |
| `tool_result` (ok or error, output digest) | `user` content `tool_result` |
| `command` (argv digest) | `Bash` tool calls |
| `file_read` (path) | `Read` calls |
| `file_write` (path) | `Write`, `Edit` calls |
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
- Cache key: `(project_id, version_id, guide_set_id, model, effort, lens_version)` (scoped per project so cross-project metadata cannot leak across data classes).

## 10. Analysis and claims (F-20 to F-24)

- A lens is a versioned record: name, question, input selector (which change units, which runs,
  which traces), output schema. The first lenses: sentence added, removed, modified; word replaced;
  reorder; format; behaviour difference; environment failures.
- An analysis stores lens version, analyser model, effort, inputs (hashes), output, and cost.
- A claim stores its text, the analysis it came from, the runs it cites, and a status
  (`hypothesis`, `verified`, `refuted`). Linking a follow-up experiment makes its verdict move the
  status by a rule set at link time.
- A suggestion is a new prompt version whose parent is version B and whose origin is the claim or
  review finding it came from. Every AI-generated `suggestedEdit` or `candidateFix` passes a static
  security check (flagging suspicious shell commands, exfiltration URLs, credential reads, or
  permission escalation, `N-11`) before author preview. It is never adopted automatically; "start
  experiment" fills A and B.

## 11. Data model (R9, D-18)

**39 strictly append-only tables** (`D-01`–`D-18`: 32 tables from `D-01`–`D-15` + `run_context_turn`,
`trace_step`, `plugin_review` + 4 pure append-only lineage & state-event tables `version_lineage`,
`experiment_event`, `claim_event`, `plugin_event` approved under `D-18`). **Zero core rows are ever
`UPDATE`d (`N-04`)** — current lifecycle states and per-project version labels/lineage derive from
the latest append-only event row, eliminating revert PK collisions and Phase 6 Postgres sync
conflicts (`D-07`).

IDs are SHA-256 content hashes for content and ULIDs for events. SQL migrations double-quote
reserved identifiers (`"case"`, `"order"`) for SQLite/Postgres compatibility, and
`verdict.grader_id` stores `""` (empty string, never `NULL`) for case-level verdicts so composite
primary keys work identically on Postgres (`D-07`). `audit` is machine-local and excluded from
cloud sync (38 synced tables).

Data classes (`D-10f`): a project has a class. Prompt versions, cases, and scenarios keep global
content-hash IDs (`F-01`) and belong to projects through membership tables; their class is the
strictest class of all projects they belong to (`shareable < redacted < local-only`), so the same
bytes never have two classes. Importing content that raises the class of objects in other projects
asks first. No class is stored on a prompt version, case, or scenario: it is derived, so raising it
never edits a row (`N-04`). A prompt version produced by a suggestion (`F-23`) also gets a
`version_floor` row with the class of its source claim or review; its class is the strictest of its
projects and its floor rows. Experiments, runs, analyses, and claims take the strictest class of
their project, prompt versions A and B, and cases/scenarios; a review takes the strictest of
project and prompt version; a suggestion takes at least the class of its source claim or review.

| Table | Key columns |
|---|---|
| `project` | `id` (ULID PK), `name`, `data_class`, `created_at` |
| `project_prompt` | `(project_id, version_id)` PK, `added_at` |
| `project_case` | `(project_id, case_id)` PK, `added_at` |
| `project_scenario` | `(project_id, scenario_id)` PK, `added_at` |
| `prompt_version` | `id` (manifest sha256 PK — pure content), `kind` (file, skill, plugin), `manifest_blob`, `created_at` |
| `version_lineage` | `id` (ULID PK, `D-18`), `project_id`, `version_id`, `parent_version_id`, `label`, `origin_kind` (import, edit, suggestion, fix, tutorial), `origin_id`, `created_at` |
| `version_floor` | `(version_id, source_kind, source_id)` PK, `data_class`, `added_at` |
| `change` | `id`, `a_version`, `b_version`, `created_at` |
| `change_unit` | `(change_id, seq)` PK, `kind`, `scope`, `file`, `a_range`, `b_range`, `a_text_hash`, `b_text_hash` |
| `sentence` | `text_hash` PK, `text_blob`, `lang` (for history search) |
| `case` | `id` (hash of message or `scenario_id`, inputs, graders), `suite`, `message_blob`, `scenario_id` (nullable), `inputs_manifest`, `graders_blob` |
| `scenario` | `id` (hash of turns, inputs, mocked tools), `name`, `turns_blob`, `inputs_manifest`, `mock_tools_blob`, `created_at` (F-39) |
| `environment` | `id` (fingerprint hash), `runner`, `runner_version`, `mode`, `auth_mode`, `model`, `effort`, `tools`, `settings_hash`, `allow_list_hash`, `os` |
| `experiment` | `id` (ULID PK), `project_id`, `change_id`, `environment_id`, `criteria_blob`, `runs_per_case`, `cost_cap`, `created_at` |
| `experiment_event` | `id` (ULID PK, `D-18`), `experiment_id`, `status` (draft, ready, running, paused_cost_cap, completed, cancelled), `cost_cap` (nullable — raised cap on resume, effective cap = `COALESCE(latest non-null event.cost_cap, experiment.cost_cap)`), `reason`, `at` |
| `experiment_case` | `(experiment_id, case_id)` PK, `is_target` |
| `run` | `id` (ULID PK), `run_kind` (experiment, exploratory, tutorial), `experiment_id`, `project_id`, `version_id`, `environment_id`, `case_id`, `scenario_id`, `arm`, `repeat`, `slot`, `order`, `status` (passed, failed, env_failed, cancelled), `env_failure_reason`, `context_capture_status` (full, partial, unknown), `system_prompt_hash`, `tools_hash`, `answered_models`, `cost_usd`, `cost_source`, `tokens_in`, `tokens_out`, `duration_ms`, `started_at` |
| `run_artifact` | `(run_id, kind, path)` PK, `blob` (`kind`: trace, cleaned_trace, reply, stderr, file, system_prompt, tools_schema, context_payload, loaded_list) |
| `run_context_turn` | `(run_id, turn_seq)` PK, `system_prompt_hash`, `tools_hash`, `messages_blob`, `segments_json`, `tokens_in`, `tokens_cached`, `tokens_out`, `recorded_at` (F-47) |
| `trace_step` | `(run_id, step_seq)` PK, `turn_seq`, `kind` (6 kinds, §7), `title`, `summary`, `detail_blob`, `prompt_ref`, `duration_ms`, `tokens`, `is_error` (F-40) |
| `grader_result` | `(run_id, grader_id)` PK, `result`, `reason`, `judge_model`, `judge_effort` |
| `behaviour_event` | `(run_id, seq)` PK, `kind` (9 kinds, §7), `subject`, `detail_hash`, `is_error` |
| `verdict` | `(experiment_id, case_id, grader_id)` PK (`grader_id = ""` for the case), `k_a`, `n_a`, `k_b`, `n_b`, `env_failures`, `result`, `fisher_p` (appended once on terminal `completed`/`cancelled` event; in-flight and `paused_cost_cap` counts compute dynamically from immutable `run` + `grader_result` rows so zero `UPDATE`s ever occur) |
| `vote` | `id` (ULID PK), `experiment_id`, `case_id`, `pair`, `shown_first`, `choice`, `voter`, `at` |
| `guide_entry` | `hash` PK, `layer`, `source_url`, `fetched_at`, `quote`, `text_blob` |
| `guide_set` | `id` PK, `target_model`, `entry_hashes` |
| `review` | `id` (ULID PK), `project_id`, `version_id`, `guide_set_id`, `model`, `effort`, `lens_version`, `output_blob`, `cost_usd`, `created_at` |
| `review_finding` | `(review_id, seq)` PK, `range`, `severity`, `entry_hash` or `uncited`, `message`, `fix_version_id` |
| `lens` | `(name, version)` PK, `definition_blob` |
| `analysis` | `id` (ULID PK), `experiment_id`, `lens`, `lens_version`, `model`, `effort`, `inputs_hash`, `output_blob`, `cost_usd`, `created_at` |
| `claim` | `id` (ULID PK), `analysis_id`, `text`, `cited_runs`, `created_at` |
| `claim_event` | `id` (ULID PK, `D-18`), `claim_id`, `status` (hypothesis, verified, refuted), `followup_experiment_id`, `rule_blob`, `at` |
| `plugin` | `install_id` (ULID PK, `D-18`), `plugin_id`, `source`, `commit`, `tree_sha256`, `manifest_blob`, `installed_at` |
| `plugin_event` | `id` (ULID PK, `D-18`), `install_id`, `plugin_id`, `action` (approved, upgraded, disabled, quarantined, reenabled, revoked), `granted_permissions`, `trust_tier`, `reason`, `at` |
| `plugin_review` | `id` (ULID PK, `F-49`, `D-17`), `plugin_id`, `commit`, `tree_sha256`, `scan_report_blob`, `checklist_blob`, `reviewer`, `verdict` (pass, warn, block), `trust_tier`, `signature`, `reviewed_at` |
| `release` | `id` (ULID PK), `project_id`, `version_id`, `target_format`, `repo_url`, `git_ref`, `commit_sha`, `provenance_blob`, `published_at` |
| `deployment_smoke_test` | `id` (ULID PK), `release_id`, `client_name`, `client_version`, `prior_state`, `undo_command`, `status`, `log_blob`, `tested_at` |
| `tutorial_progress` | `id` (ULID PK, append-only per attempt), `workshop_id`, `step_id`, `version_id`, `run_id`, `status` (in_progress, passed, failed), `recorded_at` |
| `audit` | `id` (ULID PK, machine-local), `seq`, `at`, `actor`, `action`, `target`, `destination`, `data_class`, `outcome` |

A `CHECK` constraint ties `run` columns to `run_kind` (D-13): an `experiment` run has
`experiment_id` and takes its project, version, and environment from the experiment; an
`exploratory` or `tutorial` run has `experiment_id = null` and must set `project_id`, `version_id`,
and `environment_id` itself, so its class (D-10f) and fingerprint (F-08) can be computed. Its class
is the strictest of its project, prompt version, and case or scenario. A scenario gets its class
through `project_scenario`, as a case does through `project_case`.

A `case` has exactly one of `message_blob` and `scenario_id`, enforced by a `CHECK` constraint. A
case that wraps a scenario takes its input files from the scenario, and its class is the strictest
of its own projects and the scenario's class, so wrapping never lowers a class.

Blobs live in `blobs/<first 2 hex>/<sha256>` (`F-25`), written to a temp file and renamed.
Because `run.status` holds terminal states only (`passed`, `failed`, `env_failed`, `cancelled`) and
`D-18` forbids `UPDATE`s, per-turn blobs (`run_context_turn`, `trace_step`, `run_artifact`) are
persisted to `blobs/` immediately as turns stream, while the terminal `run` row and all its child
rows (`run_artifact`, `run_context_turn`, `trace_step`, `behaviour_event`, `grader_result`) commit
in one atomic SQL transaction at run end (preserving strict SQL `FOREIGN KEY (run_id)` integrity
with zero `UPDATE`s). The same schema runs on SQLite and Postgres (D-07); migrations are plain SQL
kept per dialect and tested on both.

## 12. Plugins, security guard, and events (F-28 to F-34, F-41, F-49, D-17)

- The host starts each plugin as a child process with a minimal environment and talks JSON-RPC 2.0
  over stdio. Diagnostics use the LSP `Diagnostic` shape. Full API in `04-plugin-api.md`.
- **3-layer Plugin Security Guard & Review (`F-49`, `D-17`)**:
  1. **Install Guard**: runs static manifest invariant checks, canonical entrypoint/symlink/`sh -c`
     containment, and suspicious API/secret/obfuscation scans → produces Risk Report & `tree_sha256`.
  2. **Trust Tiers & Review**: `core`, `verified` (reserved signed registry, `D-06`),
     `reviewed-local` (author checklist saved in `plugin_review`), `unverified` (blocked by
     default), plus immediate revocation blocking.
  3. **Runtime Guard**: verifies `tree_sha256` before every spawn (`-32008` + quarantine on
     tampering), enforces `rlimit` + reverse-RPC rate limits (`-32009`), best-effort macOS
     `sandbox-exec` (`R-03`), and Data-Class process restart (`D-10e`).
- Events and what they carry: `prompt.changed` (text, deterministic linters only, no network/LLM
  allowed), `prompt.saved` (version ID; redacted before networked/synced plugins under `D-12`),
  `experiment.before` (read-only), `run.completed` (**cleaned artifacts only**: `replyBlob`,
  `cleanedTraceBlob`, `writtenFiles` — never raw `trace`, `stderr`, or `loaded_list`),
  `experiment.completed`, `analysis.completed`, `backup.scheduled`. No event is sent while a run is
  in progress (`F-32`).
- Fixes from formatters, linters, and reviewers pass a static security check (`N-11`) and become
  candidate prompt versions, never edits in place (`F-33`).
- `storage` plugins never declare plaintext `local-only` in `dataClasses`; they handle only locally
  `age`-encrypted archive files and enforce the `D-10b` consent + confirmed recovery code gate when
  a full snapshot includes `local-only` projects.
- Invariants (`D-10e`): a plugin never declares the data class or purpose of its own model calls;
  the host derives both from the active request and refuses calls outside one. One process per
  plugin; when a request's data class differs from the process's, the host restarts it, and its
  state folder is split by data class. A plugin that may receive `local-only` data has no network
  grant and no write scope under a synced folder. Host allow-lists for network are not offered
  until a host-side proxy enforces them. A `redactor` extension point joins `F-30` in phase 4
  (`D-10c`, `D-12`).

## 13. Data classes and egress (N-01, N-02)

All network access the Go process makes — including Capture Proxy upstream forwarding (§5.3),
direct LLM calls, `host/requestLlmCall`, Google Drive API backup, GitHub release publish (§15.1),
and Cloud Sync including the pre-sync Postgres RLS check (§15) — goes through
`egress.Send(dest, payload, classes)`. A CLI runner's child process connects on its own, so the
engine calls `egress.Authorize` before it spawns the process; both write an `audit` row. `dest` is
one of `model_provider:<name>`, `cloud`, `backup:<target>`, `github:<owner/repo>`, `plugin:<id>`.
The rule table is in one file and has a test per row.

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

### 13.1 CISO threat defense matrix (`N-10`–`N-12`)

| Threat vector | Defense |
|---|---|
| Local token / session theft | `127.0.0.1` random port, single-use `#code` exchange (`D-18`), `HttpOnly; SameSite=Strict` cookie, `Host`/`Origin`/`Sec-Fetch-Site` checks, no CORS, strict CSP (`N-03`, `N-10`) |
| Stored XSS via LLM output / artifacts | Strict CSP (`default-src 'self'; object-src 'none'; frame-ancestors 'none'`), sanitized text/Markdown rendering, opaque `<iframe sandbox>` (no `allow-same-origin`/`allow-scripts`), `nosniff` (`N-10`) |
| API key theft inside CLI run | Empty clean env, Capture Proxy outbound key injection (`D-18`), Keychain storage (`N-08`), `network_attempt` tracking |
| Capture Proxy SSRF / header leak | Constant-time 256-bit per-run secret path, fixed verified upstream host, redirects refused, auth headers never stored, routed via `internal/egress` |
| Prompt injection on judge / review / analyse / fixes | Nonce-delimited data blocks, zero-tool inference, JSON-schema validation, candidate-only fixes (`F-23`, `F-33`), static security scan on AI-proposed edits (`N-11`) |
| Malicious plugin / TOCTOU / raw trace leak | 40-hex commit pinning (`D-06`), Install Guard static scanner, Trust Tiers & `plugin_review`, pre-spawn `tree_sha256` (`-32008`), `rlimit`/`sandbox-exec`, Data-Class restart, `cleanedTraceBlob`-only `run.completed`, zero-secret `host/requestLlmCall` (`F-49`) |
| Path traversal / Tar-Slip / symlink escape | Canonical `EvalSymlinks` containment on imports, workshops, plugin scopes, and backup restore; `private/` refusal/deletion unread (`N-12`) |
| Cloud RLS misconfiguration | Pre-sync `pg_class.relrowsecurity` check routed via `internal/egress` before any byte leaves (§15) |

## 14. Backup (F-26)

1. Snapshot with SQLite's `VACUUM INTO` to a temp file (consistent while the app runs).
2. Pack the snapshot and the blob folder into a tar stream, compress with zstd, encrypt with age
   (X25519 recipient; the identity lives in the keychain and is printed once as a recovery code).
3. Copy to a target: the iCloud Drive folder (`~/Library/Mobile Documents/com~apple~CloudDocs/zoorompt/`),
   the Google Drive desktop folder, or the Drive API with the `drive.file` scope. Blobs already in
   the previous backup are skipped by hash (incremental after the first).
4. Restore test: restore into a temp folder with canonical path containment rejecting Tar-Slip
   (`../`) and symlink escapes (`N-12`), compare record counts per table and blob hashes, and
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

Records sync by ID: push sends rows the cloud lacks, pull fetches rows the machine lacks. Because
all 38 synced tables (`audit` is machine-local) are strictly append-only (`D-18`, zero `UPDATE`s),
sync is conflict-free.
Blobs go to object storage under their hash. Supabase is configured with a Postgres URL and S3
keys from the keychain (`internal/secrets`, `N-08`). Row Level Security is required on every synced
table (38 tables; machine-local `audit` is excluded); the pre-sync check connects strictly through
`internal/egress` and refuses to run if `pg_class.relrowsecurity` is false for any table. Redacted
copies have their own content hashes, so how `redacted` data syncs (for example, publish-only
snapshots) is defined before phase 6 (D-12).

### 15.1 Publishing, release & live agent client integration (`internal/publish`, F-42 to F-44, D-14)

Once an author adopts a verified prompt/skill version (section 8), `internal/publish`
bridges the lab to production agent clients without ever mixing live client state with `slot-k`:

1. **Cross-vendor packaging (F-42)**: Builds deterministic target layouts from the immutable
   `prompt_version` manifest (Claude Code `.claude-plugin/plugin.json` + `marketplace.json` +
   `skills/<name>/SKILL.md`, Codex `.agents/skills/<name>/SKILL.md`, Antigravity
   `.antigravity-plugin/plugin.json` with `"skills": "./skills/"` + `skills/<name>/SKILL.md`).
   Export to a local folder is the default; a synced folder follows D-10b and D-12. **Spike F
   (2026-12-23)**: both `claude plugin validate --strict --json` (Claude Code 2.1.357) and
   `agy plugin validate --strict --json` (Antigravity 1.6.3) are empirically verified and wired
   into `ExecCLIValidator` (`builtin+claude-cli` / `builtin+agy-cli`). The Codex CLI validator
   remains `unverified` (falls back to built-in schema checks per D-14).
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
  `config.yml` (id, name, level, `common`/`vendor`/`model` tags matching `F-16`, ordered `steps[]`) and per-step folders with `README.md`,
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
| R-02 | The capture proxy may not work with subscription auth | **Verified working in Spike B (2026-12-22, Claude Code 2.1.354)**; fallback `context_capture_status = unknown` remains for future CLIs (§5.3) |
| R-03 | `sandbox-exec` is deprecated | Host-side enforcement + Install Guard + integrity locks are primary controls; OS layer tested per macOS update |
| R-04 | The 9-4 rule and Fisher's test on 3 to 5 runs per case have little power | Show counts and p-values together; never a single "significant" badge |
| R-05 | Bundled harness skills affect results in `harness` mode | **Verified in Spike A (2026-12-22, 2.1.354)**: `--bare` cuts tools 25→3, payload 55.6KB→4.3KB, `memory_paths=null`, while 18 built-in skills remain in `system/init`; allow-list records CLI built-in baseline |
| R-06 | Indirect prompt injection targets LLM judges, reviewers, or candidate fixes | Nonce-delimited data blocks, zero-tool sessions, candidate-only flow, static security scan (`N-11`) |
| R-07 | Untrusted LLM HTML/SVG artifacts cause XSS in local UI | Strict CSP + opaque `<iframe sandbox>` without `allow-same-origin` (`N-10`) |
| R-08 | Capture proxy dummy-key injection may not work under OAuth or specific CLI modes | **Verified in Spike C (2026-12-22, 2.1.354)**: `--bare` API-key runs send `x-api-key: <dummy>` through proxy (outbound Keychain swap works); OAuth `harness` mode sends `Authorization` forwarded untouched without storing headers |

## 17. Open questions

| ID | Question | Why it matters |
|---|---|---|
| Q-01 | Authentication for `controlled` mode: `--bare` needs an API key | Closed by D-09 |
| Q-02 | Which destinations `local-only` data may reach | Closed by D-10a to D-10f |
| Q-03 | Does `controlled` mode (`--bare` with an API key) honour `ANTHROPIC_BASE_URL`? If it does, controlled runs also go through the capture proxy | **Closed by Spike C (2026-12-22, 2.1.354)**: yes; controlled runs route through `internal/capture` with dummy-key outbound injection (`D-18`) |
| Q-04 | Where F-34 evidence links between a lint rule and experiments are stored, and how "reproduced across models" is counted. Candidate (agreed for review): an append-only `rule_evidence` table with `plugin_version_ref` (git commit, or manifest or folder hash for folder installs), `rule_id`, `experiment_id`, `supported_arm`, and direction `supports`, `contradicts`, or `withdrawn`; only the author links; a link counts when the supported arm meets the section 8 adoption line with at least one strict win (all ties do not count); `reproduced` needs two or more verified `run.answered_models`; contradicting links warn but do not lower the level; old plugin versions show as stale; a row's class is the strictest of its experiment and claim. The host computes the level; a level sent by a plugin is never trusted above `guide-only` | Re-checked against phase 1 traces, decided before phase 4; without it a rule's evidence level cannot rise above its manifest default |
| Q-05 | Does redaction apply to `run` and `judge` calls, or only to destinations `local-only` may not reach? | Closed by D-12 |
| Q-06 | Exploratory playground runs vs formal A/B experiments (`run_kind = exploratory` in append-only store vs ephemeral) and multi-turn scenarios (F-38, F-39) | Closed by D-13 |
| Q-07 | Scope of cross-vendor release packaging, `shareable`-only GitHub publish (narrowing D-12) and opt-in live agent client install/smoke test (F-42 to F-44) | Closed by D-14 |
| Q-08 | Tutorial engine placement (`internal/tutorial` core + `tutorialPack` plugin vs plugin-only) and workshop schema (F-45, F-46) | Closed by D-15 |

---

## 18. UI/UX Architecture, Information Architecture & Visual Debugger (`D-03`, `D-11`, `F-03`, `F-13`, `F-14`, `F-15`, `F-40`, `F-41`, `F-47`, `N-10`)

The React local web UI (`web/`) communicates strictly over `127.0.0.1` HTTP + WebSocket
([`05-api-contract.md`](05-api-contract.md)) with zero desktop-shell bindings (`D-03`). Stack
fixed by `D-11`: **Vite + React + CodeMirror 6 (`@codemirror/merge`) + discriminated-union typed
reducers + Zod (single OpenAPI/JSON-Schema source) + pnpm**.

### 18.1 4-Zone Workbench Wireframe & Information Architecture

```text
+---------------------------------------------------------------------------------------------------+
| Top Bar: [Project: hr-skill-lite] [Badge: local-only] [Mode: harness|controlled] [Cost: $0.14/$2] |
+----+---------------------+--------------------------------------------+---------------------------+
| A  | Left Panel (240px)  | Main Studio (Flexible Tabbed Workspace)    | Right Inspector (340px)   |
| c  |                     |                                            |                           |
| t  | - Prompt/Skill Tree | [Tab 1] Editor (CodeMirror 6 + LSP Hover)  | - Context Ledger (F-47)   |
| i  |   SKILL.md          | [Tab 2] Synced v1 <-> v2 Diff Studio (F-14)|   Turn 1..T token stack   |
| v  |   resources/        |         Top: Prompt MergeView + ChangeUnits|   segments_json breakdown |
| i  | - Version Lineage   |         Bottom: Reply/JSON/File Diff +     |   private/ excluded badge |
| t  |   v1 -> v2 -> v3    |                 Verdict & Metric Delta     | - Step Detail Drawer      |
| y  | - Cases & Scenarios | [Tab 3] Visual Decision Timeline (F-40)    |   Clicked node inputs,    |
|    | - Experiments       |         Beginner-friendly node flowchart   |   outputs, prompt link    |
| B  | - Tutorials (F-45)  |         + Arm A vs Arm B first divergence  | - Layered Guide Review    |
| a  | - Plugins (F-49)    | [Tab 4] Playground Quick-Run (F-38)        | - Declarative uiCards[]   |
| r  | - Publish (F-42..44)| [Tab 5] Blind Pairwise Vote (F-13, modal)  |   (no scripts/remote URLs)|
+----+---------------------+--------------------------------------------+---------------------------+
| Bottom Status & Live Stream Bar: [WS: Connected] [Active Run: Slot-1 Arm B Turn 2] [Cancel] [Audit]
+---------------------------------------------------------------------------------------------------+
```

### 18.2 Deterministic UI Boot & Typed Reducer State (`D-11`, `D-18`)

- **Boot State Machine** (discriminated union reducer):
  `boot_extract_code` → `exchanging_cookie` (`POST /api/auth/exchange`, clears `#code` before mount)
  → `ws_authenticating` (2 s ticket handshake) → `ready` (or `auth_error` / `reconnecting` with
  sequence replay `{ type: "resume", lastSeq }`).
- Zero API requests execute before `ready`; every REST/WS response passes Zod parsing before
  entering reducer state.

### 18.3 Visual Time-Series Decision Flow Debugger ("5-Year-Old-Friendly" UI, `F-40`)

Each completed or streaming run renders its `trace_step[]` rows as a clean chronological flowchart
understandable without reading raw JSON:

| `trace_step.kind` | Visual Node Shape & Semantic Color | Deterministic Plain-Language Label Template (0 extra LLM cost) | Click Drawer Contents |
|---|---|---|---|
| `context_loaded` | Rounded card (Slate) | `"1. 뇌에 입력됨: 지침 {sysTokens}t + 스킬 {skillCount}개 + 파일 {fileCount}개"` | Linked `run_context_turn` segment bar, `private/` exclusion confirmation |
| `llm_decision` | Diamond / Pill (Indigo) | `"2. 모델 판단: {nextActionIntent}"` (e.g. `"파일을 읽고 차트를 만들기로 결정"`) | Assistant text/plan snippet, answering model badge, latency & tokens |
| `skill_invoked` | Hexagon (Violet) | `"3. 스킬 활성화: {skillName}"` | Skill manifest hash, linked `SKILL.md` line span |
| `tool_action` | Gear Box (Amber) | `"4. 도구 실행: {toolName} ({shortTarget})"` | Sanitized tool args / argv digest, duration |
| `observation` | Result Box (Emerald / Rose if error) | `"5. 결과 확인: 성공 ({summary})"` / `"5. 오류/차단: {errorReason}"` | Tool output excerpt, written file preview button (sandboxed iframe), `behaviour_event` badge |
| `final_answer` | Flag Card (Green Pass / Red Fail / Gray EnvFail) | `"6. 최종 답변 완료 (통과 {pass}/{total})"` | Final reply, grader checklist, total cost & duration |

- **Side-by-Side Arm A vs Arm B Divergence Mode**: Displays Arm A (top lane) and Arm B (bottom
  lane) aligned by `turn_seq`. Matching prefix steps appear muted; the **First Divergence Node**
  (earliest step where tool choice, command digest, skill load, or error status splits) glows with a
  `"여기서 달라짐"` badge and a 1-click button jumping directly to the corresponding `change_unit` in
  CodeMirror 6 `MergeView`.

### 18.4 Synchronized v1↔v2 Diff Studio & Session Context Inspector (`F-14`, `F-47`)

- **Top Pane (Prompt/Skill Diff)**: CodeMirror 6 `MergeView` / `unifiedMergeView` with `change_unit`
  gutter badges (`add`, `remove`, `modify:word`, `modify:sentence`, `reorder`, `format`) and inline
  LSP/Review hover citations (`F-17`, `F-34`). Clicking any sentence opens cross-experiment history
  (`F-24`).
- **Bottom Pane (Synchronized Result & Context Diff)**: Tabs stay locked to the selected case/repeat:
  1. **Output Diff**: line/JSON structural diff of Arm A vs Arm B replies and written files.
  2. **Context Diff (`F-47`)**: compares `run_context_turn` canonical 9-segment stacks between v1
     and v2 (`harness_system`, `author_prompt`, `skill_body`, `tool_definitions`,
     `harness_reminder`, `user_input`, `assistant_history`, `tool_results`, `excluded_private`),
     showing exact token delta and cache hit rate change per turn.
  3. **Decision Timeline Diff (`F-40`)**: dual-lane visual flowchart highlighting divergence.
  4. **Metrics & Verdicts**: 9-4 verdict, Fisher `p`, separated `env_failed` count, `D-09`
     cross-`auth_mode` confound warning banner.

### 18.5 Security-Critical UI Views (`F-13`, `F-33`, `F-41`, `N-10`, `N-11`)

- **Blind Pairwise Vote (`F-13`)**: Renders strictly `Option Left` vs `Option Right` using
  server-masked payload; DOM and network inspector contain zero `A`/`B` or version identifiers.
- **Candidate-Only Fix Preview (`F-33`, `N-11`)**: Displays security scan status banner (warning
  in red if static scanner flagged shell/URL/credential patterns) + read-only `MergeView`;
  `"Accept as New Version"` creates a new `prompt_version` + `version_lineage` edge and offers
  1-click `"Start A/B Experiment"`.
- **Sandboxed Artifact Preview (`N-10`)**: Written HTML/SVG files open exclusively inside
  `<iframe sandbox srcDoc={...}>` (zero `allow-same-origin`, zero `allow-scripts`).
- **Declarative Plugin `uiCards[]` (`F-41`)**: Renders only allow-listed React primitives
  (`callout`, `metric-table`, `key-value`, `markdown-sanitized`) under `CSP: default-src 'self'`.

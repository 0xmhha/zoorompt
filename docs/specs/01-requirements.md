# zoorompt requirements

Status: draft for review (2026-12-14). Source: [`inputs/2026-12-13-user-requirements.md`](inputs/2026-12-13-user-requirements.md)
(R1 to R11 are its numbered considerations, P is its plugin follow-up). Decisions are cited as `D-nn`
from [`00-decisions.md`](00-decisions.md).

## 1. Problem

A model's output changes with the wording, format, and structure of a prompt, even when the meaning
stays the same (R11). People who write skills and system prompts change sentences on intuition and
cannot say what a given sentence did. Experiments that do measure it are run by hand, in sessions
that other prompts can influence, and their results are scattered across folders and lost.

zoorompt lets an author:

1. review a prompt against the guides for the model it targets,
2. measure what a change between two versions does, in a controlled and fresh environment,
3. keep every version, run, and result as raw data that can be queried later,
4. analyse why a change had the effect it had, and turn that into the next change to test.

## 2. Users

| User | Needs |
|---|---|
| Author (first user) | Writes Claude Code skills and system prompts; wants evidence for each sentence before adopting it |
| Plugin author | Adds checks, guides, analysis lenses, runners, graders, or storage without changing the core |
| Reader (later, cloud) | Looks at shared experiments and their analysis without running anything |

## 3. Terms

| Term | Meaning |
|---|---|
| Prompt version | An immutable snapshot of a prompt or a skill folder, identified by the hash of its content |
| Change | The pair (version A, version B) being compared |
| Change unit | One difference inside a change: kind (add, remove, modify, reorder, format) and scope (word, sentence, structure) |
| Case | One test input: the user message, input files, and the graders that judge the run |
| Grader | A check on one run: file exists, regex on a file or reply, a behaviour in the trace, or an LLM judgement |
| Arm | One side of an experiment, A or B |
| Run | One fresh session of one arm on one case |
| Experiment | A change, a run environment, a set of cases, runs per case, and criteria written before the first run |
| Run environment | Everything about a run except the prompt: harness and its version, harness mode (D-04), model, effort, tools, settings |
| Behaviour event | Something the model did, read from the trace: a tool call, a file it opened, a denied command, an install attempt |
| Guide | Advice on writing prompts, in layers: common, vendor, model. Each guide has a source, a fetch date, and a content hash |
| Review | A check of a prompt version against a set of guides, by a reviewer model at an effort level |
| Lens | One way of analysing a change and its result difference. Lenses are data and keep growing (R10) |
| Analysis | The output of one lens, by one analyser model at one effort level, over a set of runs |
| Claim | One statement in an analysis, with the runs it rests on; a hypothesis until an experiment verifies or refutes it |
| Data class | `local-only`, `redacted`, or `shareable`; decides what may leave the machine |

## 4. Features

Phase: the step of `03-plan.md` that delivers the feature. 1 is the first usable release.

### Prompts and changes

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-01 | Import a prompt file or a skill or plugin folder as a prompt version; link it to its parent; label it | 1 | Importing the same content twice gives the same version ID; a one-byte change gives a new one |
| F-02 | Split a change into change units | 1 | For a fixture pair, the units listed match a hand-written expected list |
| F-03 | Edit a prompt in the UI with an A/B diff view, saving each save as a new version | 2 | An edit saved in the UI appears as a version whose parent is the version it was opened from |

### Cases and runs

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-04 | Define cases and graders; import the `claude plugin eval` folder format | 1 | The `make_dashboard` eval suite of hr-skill-lite 0.5.0 imports and runs unchanged |
| F-05 | Run each run in a fresh, isolated session (R1, R2): a new process, a temporary home, only the plugin under test, no user settings, memory, CLAUDE.md, hooks, or MCP servers unless the experiment declares them, no session persistence, a fixed working path | 1 | The loaded list in each run's trace (skills, plugins, tools, MCP servers, memory paths, working folder) matches the experiment's allow-list, and a run that loads anything else is an environment failure; no run resumes or reads another run's session |
| F-06 | Harness modes (D-04): `harness` pins the harness version and stores the system prompt actually sent; `controlled` sends only the author's system prompt | 1 | Each run record holds the mode and the hash of the system prompt sent |
| F-07 | Fix and verify the model and effort: no fallback model; the model that actually answered is read from the trace and a mismatch fails the run | 1 | A run whose trace shows a different model is marked failed with the reason |
| F-08 | Record a run environment fingerprint; two runs with the same fingerprint differ only in what cannot be fixed (sampling, server-side changes) | 1 | The fingerprint lists harness, version, mode, model, effort, tools, settings hash, and system prompt hash |
| F-09 | Execute an experiment: criteria text is required before the first run; A and B runs are interleaved; concurrency limit; cost estimate before start and a cost cap; cancel | 1 | An experiment without criteria text does not start; the run order alternates A and B per case |
| F-10 | Collect per run: trace, final reply, written files (never a folder named `private`), cost, tokens, duration, exit status | 1 | Every run of F-09 has these items in storage, and none from a `private` folder |

### Results

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-11 | Verdict per case and per grader: pass counts, the 9-4 rule, and Fisher's exact test | 1 | For the hr-skill-lite round 1 data, the case and grader counts match the recorded results (t2 total and ratio 0/3 against 3/3) |
| F-12 | Behaviour events and their difference between arms; failures caused by the environment (for example a denied command) are counted apart | 1 | For the hr-skill-lite R3 removal runs, the three install attempts are listed; for the joint J runs, the two denied-command failures are marked as environment failures |
| F-13 | Blind pairwise vote: order randomised, arm names hidden, votes stored with the pair | 2 | Votes are stored with which arm was shown first; arm names do not appear in the page |
| F-14 | Results views: experiment list, case and grader table, A/B diff of prompts, trace viewer, side-by-side outputs | 2 | Every item of F-10 and F-11 is reachable from the experiment page |
| F-15 | Export an experiment as CSV and JSON | 2 | The export has one row per run with case, arm, model, effort, pass, failed graders, cost |

### Guides and review

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-16 | Guide library in layers (R3, R5): common, vendor, model; each entry has source URL, fetch date, content hash; selecting a target model composes its guide set | 3 | Choosing a model shows exactly the common layer, its vendor layer, and its model layer, each with a version |
| F-17 | Review a prompt version against the composed guides (R3); each finding cites the guide entry it rests on, or is marked uncited | 3 | Every finding has a guide citation or an `uncited` mark |
| F-18 | Review runs in its own session, separate from test runs (R4); its output is never given to a runner | 3 | The runner has no access to review records; a test asserts it |
| F-19 | Record the reviewer model and effort; cache a review by (prompt version, guide set, model, effort) | 3 | Repeating a review with the same key returns the stored one without a model call |

### Analysis and suggestions

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-20 | Lenses as data, versioned; the first lenses follow change units: a sentence added, removed, or modified; a word replaced; order; format (R10) | 4 | A new lens can be added without code changes |
| F-21 | Analyse a change and its result difference with a chosen lens, analyser model, and effort (R8, R10); store the output with all three | 4 | Two analyses of the same experiment with different models are stored side by side |
| F-22 | Claims: each claim lists the runs it rests on; its status moves from hypothesis to verified or refuted by a linked experiment | 4 | A claim can be linked to a follow-up experiment and its status changes when that experiment's verdict is in |
| F-23 | Suggest the next change: candidate versions built from guides, claims, and past results, saved as new prompt versions for the next experiment; never adopted automatically | 4 | A suggestion becomes version B of a new experiment in one action, and nothing is adopted without the author |
| F-24 | Search past results by sentence, word, change unit, or model, and show a sentence's history across experiments and models | 4 | Searching a sentence from the hr-skill-lite data returns every experiment that added or removed it |

### Storage

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-25 | Local store by default (R6): SQLite for records, a content-addressed folder for blobs | 1 | The store opens with no network; the same blob is stored once |
| F-26 | Backup (R7): consistent snapshot, compression, client-side encryption, copy to Google Drive (API or the Drive folder) or the iCloud Drive folder; schedule; restore test | 5 | A backup restores on an empty machine to the same record counts and blob hashes |
| F-27 | Cloud sync (R6, D-07): Postgres for records, S3-compatible storage for blobs; push and pull by hash | 6 | Two machines synced through the cloud hold the same records; nothing classed `local-only` is sent |

### Plugins

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-28 | Install a plugin from a folder or a git URL pinned to a commit (D-06); the manifest declares permissions and reserves `publisher` and `signature` | 3 | Installing a plugin shows its permissions and requires approval; an unpinned git URL is refused |
| F-29 | Run each plugin as a separate process over JSON-RPC on stdio; diagnostics use the Language Server Protocol shape (range, severity, rule ID, message, fixes) | 3 | A sample linter plugin written in another language returns diagnostics shown in the editor |
| F-30 | Extension points: linter, reviewer, formatter, snippet, guide pack, runner, grader, lens, storage, redactor (phase 4, D-12) | 3 to 7 | Each point has a sample plugin and a test |
| F-31 | Events: `prompt.changed` (deterministic linters only), `prompt.saved`, `experiment.before`, `run.completed`, `experiment.completed`, `analysis.completed`, `backup.scheduled` | 3 | Each event reaches only the plugins subscribed to it and allowed to receive its data class |
| F-32 | Runners are trusted core extensions; run events are delivered after a run ends and read-only (R1, R4) | 1 | No plugin can send input to a run in progress; a test asserts it |
| F-33 | Formatter and reviewer fixes are not applied automatically; each becomes a candidate version for an experiment (R11) | 3 | Accepting a fix creates a version, and the editor offers to start an experiment with it |
| F-34 | Lint rules carry their evidence: the experiments behind them and an evidence level (guide only, one experiment, reproduced across models) | 4 | A rule's page lists its experiments and level |

### Runners

| ID | Feature | Phase | Done when |
|---|---|---|---|
| F-35 | Runners for Claude Code and the Claude API (D-05) | 1 | Both pass the isolation checks of F-05 to F-08 |
| F-36 | Runner interface fits Codex and Antigravity (D-05): before `02-design.md` fixes it, each is checked for a non-interactive mode, isolation options, skill format, and trace format | design | The check results are recorded in `02-design.md`; a tool without a non-interactive mode is marked review-only |

## 5. Non-functional requirements

| ID | Requirement |
|---|---|
| N-01 | Local by default. Nothing leaves the machine except model calls the author starts, and data the author classed for it. Every external send is checked against the data class |
| N-02 | Data classes and redaction: a project has a class; a redaction step (a plugin) runs and succeeds before data classed `redacted` is sent to any destination or purpose that `local-only` data may not reach, and otherwise the send is refused (amended by D-12); `local-only` data is never sent to a cloud or an analyser model, and reaches a backup target only inside an archive encrypted on the machine whose key never leaves it (amended by D-10b) |
| N-03 | The local server binds to 127.0.0.1 only, requires a per-launch token, and checks Origin and Host on every request (D-03) |
| N-04 | Raw data is append-only: versions, runs, and results are never edited; corrections are new records |
| N-05 | Every cost is visible before it is spent: estimate before an experiment, review, or analysis; caps stop it |
| N-06 | One CGO-free Go binary serves the API and the bundled UI (D-03); the UI uses only the HTTP and WebSocket API |
| N-07 | The repository holds no raw data, databases, backups, or results; `.gitignore` and an agent rule enforce it from the first commit |
| N-08 | Secrets (API keys, cloud and Drive credentials) live in the OS keychain, never in the database, files, or logs |
| N-09 | macOS first (D-08); keychain, iCloud folder path, file permissions, and process sandboxing sit behind interfaces |

## 6. Out of scope

- A hosted, multi-tenant web service. The cloud is the author's own Postgres and storage.
- Adopting a change automatically. The tool recommends; the author decides.
- Runners other than Claude Code and the Claude API in the first release (D-05).
- Fine-tuning or training models.

## 7. Traceability

| Source | Features |
|---|---|
| R1 controlled environment | F-05, F-06, F-07, F-08, F-32 |
| R2 same environment, fresh session | F-05, F-08, F-09 |
| R3 target model and its guides | F-16, F-17, F-35, F-36 |
| R4 review and test in separate sessions | F-18, F-32 |
| R5 common and model-specific guides | F-16 |
| R6 raw data in a local or cloud database | F-01, F-10, F-25, F-27, N-04 |
| R7 backup to Google Drive and iCloud | F-26 |
| R8 analysis by a separate LLM, stored | F-21, F-22 |
| R9 linked schema of versions, results, differences, model, effort | F-01, F-02, F-08, F-10, F-11 (schema in `02-design.md`) |
| R10 many lenses, with analyser model and effort recorded | F-20, F-21 |
| R11 understand, debug, evaluate, improve | F-12, F-14, F-23, F-24, F-33, F-34 |
| P plugins, linters, formatters, events | F-28 to F-34 |

## 8. Assumptions to confirm

A-01 (macOS first) became decision D-08.

| ID | Assumption |
|---|---|
| A-02 | The author's own Claude subscription or API key pays for runs; the tool stores no billing data |
| A-03 | The default analyser and reviewer model is chosen per use; there is no fixed default in the first release |

# 04. Low-Level Design (LLD) — Core Backend Modules

> **Scope**: Detailed structs, interfaces, function signatures, algorithms, edge cases, and mandatory post-implementation verification methods for:
> `internal/osx`, `internal/secrets`, `internal/store`, `internal/egress`, `internal/diff`, `internal/capture`, `internal/trace`, `internal/grade`, `internal/runners`, and `internal/engine`.

---

## 1. Wave 0 Baseline Modules (Implemented & Verified)

| Package | Key Public Types & Functions | Verification Status |
|---|---|---|
| `internal/osx` | `Keychain`, `IsInsideGitRepo`, `EnsureDataDir`, `WriteFileAtomic0600`, `ContainPath` (symlink/`private/` safe incl. macOS `/private/var`), `IsRemoteOrSyncedPath` (`MNT_LOCAL`), `CleanupOrphanSlots` (`INF-04`), `NewDarwinKeychain` (`/usr/bin/security -i` stdin), `DefaultDataDir`, `LoginKeychainPath` | `osx_test.go` passing (`go test -race`) |
| `internal/secrets` | `Key` (`anthropic_api_key`, `openai_api_key`, `github_token`, `age_identity`, `cloud_postgres_url`, `cloud_s3_access_key`, `cloud_s3_secret_key`, `google_drive_token`), `Value` (redacted `String`/`GoString`/`MarshalJSON`), `Store`, `Status`, `RedactText`, `MemoryKeychain` | `secrets_test.go` passing |
| `internal/egress` | `DestinationKind` (12), `Purpose` (11), `Decision` (4), `Evaluate(Request) EvalResult` (all 24 rows), `Gate.Prepare`, `Gate.DoLoopbackHTTP`, `NewLoopbackHTTPClient` (`D-10d`/`RT-10`), `ScanSecrets` (`INF-15`) | `policy_test.go` passing (72 matrix cases + `RT-10` + `INF-15`) |

---

## 2. `internal/store` Extensions & `002_rule_evidence.sql` (Wave 1A)

### 2.1 Migration `002_rule_evidence.sql` (SQLite + Postgres Twin — Completed in Wave 0.5)
- Adds append-only table `rule_evidence` (`id`, `plugin_id`, `plugin_version_ref`, `rule_id`, `experiment_id`, `claim_id`, `supported_arm`, `direction`, `created_at`), index `idx_rule_evidence_plugin_rule (plugin_id, rule_id, id)`, `BEFORE UPDATE` abort trigger `trg_no_update_rule_evidence` (matching `trg_no_update_*` naming), and Postgres `ENABLE ROW LEVEL SECURITY` (`002` brings totals to **40 tables / 39 RLS / 40 triggers**).
- `applySQLiteMigrations` executes all sorted `sqlite/*.sql` files idempotently using `IF NOT EXISTS` DDL (no extra `schema_migrations` table so table count stays exact at 40).
- `NormalizeBlobHash(raw string) (string, error)` accepts optional `"sha256:"` prefix (plugin JSON-RPC wire) and returns bare 64-lowercase-hex validated hash.

### 2.2 Complete Append-Only DAO Methods to Add to `*store.Store`
- **Projects & Versions**:
  - `ListProjects(ctx) ([]Project, error)`
  - `ListProjectVersions(ctx, projectID string) ([]VersionWithLineage, error)`
  - `GetPromptVersion(ctx, versionID string) (PromptVersion, error)`
  - `GetVersionLineage(ctx, projectID string) ([]VersionLineage, error)`
  - `GetVersionFloors(ctx, versionID string) ([]VersionFloor, error)`
- **Changes & Sentence History Search (`F-02`, `F-24`)**:
  - `SaveChangeWithUnits(ctx, ch Change, units []ChangeUnit, sentences []Sentence) error` (idempotent single tx)
  - `GetChange(ctx, aVersion, bVersion string) (Change, []ChangeUnit, error)`
  - `SearchSentenceHistory(ctx, query SearchHistoryFilter) ([]HistoryHit, error)` (joins `sentence`, `change_unit`, `change`, `experiment`, `run`, `verdict`, respecting `includeTutorials`)
- **Cases, Scenarios, Environments & Experiments**:
  - `ListProjectCases(ctx, projectID string) ([]Case, error)`, `GetCase(ctx, caseID string) (Case, error)`
  - `ListProjectScenarios(ctx, projectID string) ([]Scenario, error)`, `GetScenario(ctx, scenarioID string) (Scenario, error)`
  - `PutEnvironment(ctx, env Environment) error`, `ListEnvironments(ctx) ([]Environment, error)`, `GetEnvironment(ctx, envID string) (Environment, error)`
  - `ListProjectExperiments(ctx, projectID string) ([]ExperimentSummary, error)`
  - `GetExperiment(ctx, expID string) (Experiment, ExperimentState, []ExperimentCase, error)`
  - `EffectiveExperimentClass(ctx, expID string) (DataClass, error)`
- **Runs, Context Ledger, Timelines, Verdicts & Blind Votes**:
  - `GetRun(ctx, runID string) (RunBundle, error)`
  - `ListExperimentRuns(ctx, expID string) ([]Run, error)`
  - `ListProjectExploratoryRuns(ctx, projectID string, limit int) ([]Run, error)`
  - `GetRunContextTurns(ctx, runID string) ([]RunContextTurn, error)`
  - `GetRunTraceSteps(ctx, runID string) ([]TraceStep, error)`
  - `GetRunArtifacts(ctx, runID string) ([]RunArtifact, error)`
  - `ListExperimentVerdicts(ctx, expID string) ([]Verdict, error)`
  - `AppendVote(ctx, v Vote) (Vote, error)`, `ListExperimentVotes(ctx, expID string) ([]Vote, error)`
- **Guides, Reviews, Lenses, Analyses, Claims & Rule Evidence**:
  - `PutGuideEntry(ctx, g GuideEntry) error`, `ListGuideEntries(ctx, layerPrefix string) ([]GuideEntry, error)`, `PutGuideSet(ctx, gs GuideSet) error`, `GetGuideSet(ctx, id string) (GuideSet, error)`
  - `FindCachedReview(ctx, key ReviewCacheKey) (Review, []ReviewFinding, error)`, `SaveReview(ctx, r Review, findings []ReviewFinding) error`, `ListProjectReviews(ctx, projectID, versionID string) ([]Review, error)`
  - `PutLens(ctx, l Lens) error`, `ListLenses(ctx) ([]Lens, error)`, `GetLens(ctx, name, version string) (Lens, error)`
  - `SaveAnalysis(ctx, a Analysis, claims []Claim) error`, `ListExperimentAnalyses(ctx, expID string) ([]Analysis, error)`
  - `AppendClaimEvent(ctx, ev ClaimEvent) (ClaimEvent, error)`, `ListProjectClaims(ctx, projectID string) ([]ClaimWithStatus, error)`
  - `AppendRuleEvidence(ctx, ev RuleEvidence) (RuleEvidence, error)`, `ListRuleEvidence(ctx, pluginID, ruleID string) ([]RuleEvidence, error)`
- **Plugins, Releases, Smoke Tests & Tutorials**:
  - `SavePluginInstall(ctx, p PluginInstall, rev PluginReview, ev PluginEvent) error`
  - `AppendPluginEvent(ctx, ev PluginEvent) (PluginEvent, error)`
  - `ListPluginsWithState(ctx) ([]PluginWithState, error)`, `GetPluginWithState(ctx, installID string) (PluginWithState, error)`
  - `SaveRelease(ctx, r Release) error`, `ListProjectReleases(ctx, projectID string) ([]Release, error)`, `SaveDeploymentSmokeTest(ctx, sm DeploymentSmokeTest) error`
  - `AppendTutorialProgress(ctx, tp TutorialProgress) (TutorialProgress, error)`, `ListTutorialProgress(ctx, workshopID string) ([]TutorialProgress, error)`

### 2.3 Verification Method (`internal/store`)
- `TestSQLiteAndPostgresMigrationParity`: assert 40 tables, 40 `BEFORE UPDATE` triggers, 39 Postgres RLS tables, `audit` un-RLS'd.
- `TestSearchSentenceHistory`: insert 2 experiments adding/removing a sentence, assert query returns both with accurate model/verdict metadata.
- `TestEffectiveExperimentAndCaseClass`: assert wrapping a `local-only` scenario inside a `shareable` project's case computes `local-only` (`D-10f`).

---

## 3. `internal/diff` — Manifest Import, F-37 Structural Validation, 3-Pass Change Units & Synced Diff (Wave 1B)

### 3.1 Core Data Types & Functions
```go
type ManifestEntry struct { Path string; Mode string; BlobHash string; Size int64 }
type StructuralDiagnostic struct { File string; Line int; Severity string; Code string; Message string }
type ImportReport struct {
    VersionID        string
    Kind             string // file | skill | plugin
    ManifestBlob     string
    Entries          []ManifestEntry
    ExcludedPaths    []string // .git/, .DS_Store, private/
    Diagnostics      []StructuralDiagnostic // F-37 zero-cost checks
    ElevationImpact  store.ClassElevationImpact
}
type ChangeUnitResult struct {
    Seq int; File string; Kind string; Scope string; BlockKind string
    Lang string; ChangedWords int
    ARange string; BRange string; AText string; BText string
    ATextHash string; BTextHash string
}
type SyncedDiffBundle struct {
    AVersionID string; BVersionID string; ExperimentID string
    FileDiffs []FileDiff
    ChangeUnits []ChangeUnitResult
    ReplyDiff *TextDiff
    WrittenFileDiffs []FileDiff
    ContextDeltas []ContextTurnDelta
    FirstDivergenceStep int
    MetricDelta map[string]any
}

func ImportPath(ctx context.Context, st *store.Store, projectID, srcPath, parentID, label, originKind string, confirmElevation bool) (ImportReport, error)
func ImportInlineFiles(ctx context.Context, st *store.Store, projectID, kind string, files map[string][]byte, parentID, label, originKind, originID string, confirmElevation bool) (ImportReport, error)
func ValidateSkillStructure(files map[string][]byte, excludedPrivate []string) []StructuralDiagnostic
func ComputeChangeUnits(aFiles, bFiles map[string][]byte) ([]ChangeUnitResult, []store.Sentence)
func BuildSyncedDiffBundle(ctx context.Context, st *store.Store, aVer, bVer, expID, caseID string, repeat int) (SyncedDiffBundle, error) // pure prompt/file/reply/context diff; divergence & verdict metrics attached by internal/api from trace+grade so diff stays decoupled!
```

### 3.2 Exact 3-Pass Change Unit Algorithm (`F-02`)
1. **Pass 1 (Blocks & Frontmatter)**:
   - Parse optional YAML frontmatter (`---\n...\n---`) into key-level blocks (`blockKind = "frontmatter"`). Diff changed YAML keys as word-scope `modify` (`version: 1.0.0` → `version: 1.1.0`).
   - Split Markdown body into structural sections (`## Heading` + body) and leaf blocks (fenced code blocks preserved atomic without sentence splitting, headings, list items, table rows, paragraphs).
   - Detect moved top-level sections/blocks whose normalized hash matches at a different order position → emit `kind="reorder", scope="structure"`.
   - For aligned blocks with identical whitespace-collapsed text (`NormalizeWS(a) == NormalizeWS(b)`) but different raw bytes → emit `kind="format", scope="structure"`.
2. **Pass 2 (Bilingual EN/KR Sentence Split)**:
   - Protect URLs (`https?://[^\s)]+`), version numbers (`v?\d+\.\d+(\.\d+)*`), and inline code spans (`` `...` ``) with placeholders before splitting on `.`, `?`, `!`, `다.`, `요.`, or list-item boundaries.
   - Align sentences via LCS; unmatched A → `kind="remove", scope="sentence"`; unmatched B → `kind="add", scope="sentence"`.
3. **Pass 3 (Word Diff)**:
   - On aligned changed sentence pairs, compute token/word LCS edit distance `changedWords`.
   - If `changedWords <= 3` → `kind="modify", scope="word"`; else → `kind="modify", scope="sentence"`.
   - Detect `lang` (`"ko"` if Hangul syllable rune present, else `"en"`), hash normalized sentence text (`sha256`) into `store.Sentence` for `F-24` history search.

### 3.3 Verification Method (`internal/diff`)
- **Golden Fixture Test**: Load `testdata/fixtures/diff/v1/SKILL.md`, `v2/SKILL.md`, and `expected_change_units.json` — assert all 6 expected units (frontmatter word modify, section reorder, Korean 1-word modify `가능하면→반드시`, Korean `요.` remove, English add, whitespace `format`), URL/code-block dot preservation, and zero unchanged lines.
- **Import & `F-37` Tests**: Same bytes → identical SHA-256 ID; 1-byte/CRLF diff → new ID; missing referenced file & invalid YAML frontmatter emit structured diagnostics with 0 LLM calls; `private/` excluded and reported; symlink escape blocked via `osx.ContainPath`.

---

## 4. `internal/trace` — 6 Visual Steps, 9 Behaviour Events, Cleaned Trace & Divergence (Wave 1C)

### 4.1 Core Data Types & Functions
```go
type NormalizedTrace struct {
    CleanedTraceJSON []byte
    Steps            []store.TraceStep
    BehaviourEvents  []store.BehaviourEvent
    LoadedList       LoadedMetadata
    AnsweredModels   []string
    TotalCostUSD     float64
    TokensIn         int64
    TokensOut        int64
    DurationMS       int64
    FinalReply       string
    PermissionDenials []string
    EnvFailureReason string // non-empty when env_failed
}
type DivergenceReport struct {
    ArmARunID            string
    ArmBRunID            string
    FirstDivergenceTurn  int
    FirstDivergenceStep  int
    ArmAAction           string
    ArmBAction           string
    LinkedChangeUnitSeqs []int
    AlignedSteps         []AlignedStepPair
}

func NormalizeClaudeStream(rawJSONL []byte, allowedCommands []string, baselineAllowList *AllowListCheck) (NormalizedTrace, error)
func ScrubCleanedTrace(rawJSONL []byte, redactPaths []string) ([]byte, error)
func CompareDivergence(armA, armB []store.TraceStep, armABehav, armBBehav []store.BehaviourEvent, changeUnits []store.ChangeUnit) DivergenceReport
```

### 4.2 Normalization & Env-Failure Rules
- **6 `trace_step` kinds (`F-40`)**: `context_loaded` (from `system/init` or Turn 1 start), `llm_decision` (assistant reasoning/text turn preceding tool use), `skill_invoked` (`Skill` tool_use), `tool_action` (`Read`/`Write`/`Edit`/`Bash`/other tool_use), `observation` (`tool_result` with `is_error`), `final_answer` (final assistant text / `result` event).
- **9 `behaviour_event` kinds (`F-12`)**: `tool_call`, `tool_result`, `command` (`Bash`), `file_read` (`Read`), `file_write` (`Write`/`Edit`), `permission_denied`, `install_attempt` (`pip`, `npm`, `brew`, `uv`, `go install`), `network_attempt` (`curl`, `wget`, `WebFetch`/`WebSearch`), `skill_load` (`Skill`).
- **Cleaned trace scrubbing (`D-10a`, `RT-09`)**: Strip all `system/init` frames, `stderr`, and replace any local absolute paths (`/slot/work`, `/Users/...`, `/private/var/...`) with `<work>`/`<home>`.
- **Env failure classification (`F-12`)**: Triggered by isolation allow-list violation, fingerprint mismatch, API 429/5xx, crash/timeout before model turn, OR run failure whose permission denial targets a command in `allowedCommands` (yielding `denied_allowed_command:<cmd>`).

### 4.3 Verification Method (`internal/trace`)
- **Golden Fixture Test**: Replay `testdata/fixtures/trace/arm_a_stream.jsonl`, `arm_b_stream.jsonl`, `env_fail_stream.jsonl` and assert exact parity with `expected_timeline_and_divergence.json` (all 9 behaviour events on Arm A, `install_attempt` + `permission_denied` on Arm B, first divergence at Turn 2 / Step 6, `env_failed` with `denied_allowed_command:find`, and zero `system/init` or `/slot/work` or `/Users/` in `CleanedTraceJSON`).

---

## 5. `internal/capture` — Hardened 127.0.0.1 Proxy & Context Ledger (Wave 1D)

### 5.1 Core Data Types & Functions
```go
type RunProxyRegistration struct {
    RunID            string
    Secret           string // 256-bit random hex
    Provider         string // "anthropic" | "openai"
    UpstreamBaseURL  string // verified allow-listed host ONLY (https://api.anthropic.com or test mock)
    AuthMode         string // "api_key" | "oauth"
    APIKeySlot       secrets.Key
    DataClass        store.DataClass
    ExcludedPrivate  []string
    Sink             func(turn store.RunContextTurn)
}
type ContextSegment struct {
    Kind       string `json:"kind"`       // 9 canonical kinds
    SourcePath string `json:"sourcePath"`
    Cached     bool   `json:"cached,omitempty"`
    BlockCount int    `json:"blockCount,omitempty"`
    ToolCount  int    `json:"toolCount,omitempty"`
    Role       string `json:"role,omitempty"`
    SkillName  string `json:"skillName,omitempty"`
    Bytes      int    `json:"bytes"`
    EstTokens  int    `json:"estTokens"`
}
type Proxy struct { ... }

func NewProxy(st *store.Store, gate *egress.Gate, sec *secrets.Store, allowTestUpstream bool) (*Proxy, error)
func (p *Proxy) Start() (addr string, err error) // binds strictly 127.0.0.1:0
func (p *Proxy) Close(ctx context.Context) error
func (p *Proxy) RegisterRun(reg RunProxyRegistration) (baseURL string, err error)
func (p *Proxy) UnregisterRun(runID string) (turns []store.RunContextTurn, sysPromptHash, toolsHash string)
func ClassifyAnthropicRequest(body []byte, excludedPrivate []string) ([]ContextSegment, string, string, error)
```

### 5.2 Security & Context Classification Rules (`D-18`, `F-47`, `RT-05`)
- Constant-time path secret check (`subtle.ConstantTimeCompare`) on first path segment; rejects `..`, unknown secret, or non-allowlisted upstream host/path with `403` + `egress` Row 24 `audit` row.
- **Provider `(method, path)` allow-list (`M-03`)**: only forwards `POST /v1/messages` (Anthropic) and `POST /v1/chat/completions`, `POST /v1/responses` (OpenAI); enforces `http.MaxBytesReader` (16 MiB), TLS 1.2+, redirect refusal, and `INF-15` body scanning (except dummy API keys). Supports `auth_mode` in `{"api_key", "api_key_helper", "oauth"}`.
- Strips `Authorization`, `x-api-key`, `Cookie`, `Set-Cookie` BEFORE persisting blobs or logs.
- For `authMode == "api_key"`: replaces child CLI's dummy `x-api-key` with real Keychain secret outbound ONLY (`D-18`, Spike C).
- Streams upstream SSE response chunks immediately with `http.Flusher` (zero full-response buffering).
- `ClassifyAnthropicRequest`: classifies `system` blocks (blocks with `cache_control` or harness boilerplate → `harness_system`; remaining system block → `author_prompt`), `tools` → `tool_definitions`, `messages` (`role=="system"` → `harness_reminder`, `role=="user"` text → `user_input`, `role=="assistant"` → `assistant_history`, `tool_result` with skill payload → `skill_body` / other `tool_result` → `tool_results`), plus `excluded_private` (`0` tokens) when `excludedPrivate` non-empty.

### 5.3 Verification Method (`internal/capture`)
- **Golden Fixture Test**: Run `ClassifyAnthropicRequest` on `testdata/fixtures/context/sample_messages_request.json` and assert exact match with `expected_context_segments.json`.
- **RT-05 Security & Streaming Test**: Start mock SSE upstream, verify (a) SSE chunks flush progressively, (b) dummy key is swapped outbound for real `MemoryKeychain` key while zero auth header bytes appear in CAS blobs/DB, (c) wrong secret & `/../admin` return `403` + `audit` row without contacting upstream, (d) upstream 302 redirect is refused.

---

## 6. `internal/runners` — 6 Core Runners + FakeRunner (Wave 2A)

### 6.1 Interfaces & Implementations
- `Runner` interface (`Name`, `Version`, `Capabilities`, `Prepare`, `Run`) + `DirectModelClient` (`Complete(ctx, DirectRequest) (DirectResponse, error)`).
- **6 Compiled-In Core Runners (`F-32`, `F-35`, `F-36`, `F-48`)**:
  1. `ClaudeCodeRunner` (`harness` + `controlled` `--bare`, `D-09` API-key enforcement, empty `cmd.Env`, `slot-k/{home,work}`, Capture Proxy integration with dummy key `D-18`, `system/init` built-in baseline allow-list, `--input-format stream-json` multi-turn Spike E).
  2. `ClaudeAPIRunner` (`controlled` direct Messages API via `egress`, full `run_context_turn` recording, mocked tool replay `F-39` with `mock` fingerprint tag, implements `DirectModelClient`).
  3. `OllamaRunner` (`F-48`, `D-10d`, `D-16`: strictly uses `egress.DoLoopbackHTTP`, `Capabilities.LocalLoopbackOnly = true`, implements `Runner` + `DirectModelClient` for `local-only` analysis!).
  4. `OpenAIRunner` (`F-48`, `controlled` Chat/Responses API via `egress`, full `run_context_turn`, implements `DirectModelClient`).
  5. `CodexRunner` (`F-36`: `CODEX_HOME=<slot>/home`, `--ephemeral`, `--ignore-user-config`, `SkillInstall="workdir-skills"`, `ReportsModel=false`, `ReportsCost=false` with price-table cost calculation).
  6. `AntigravityRunner` (`F-36`: `agy -p --output-format stream-json`, `HOME=<slot>/home`, `ReplaceSystemPrompt=false`, `SkillInstall="home-install"`).
  7. `FakeRunner` (deterministic test harness supporting scripted stream-json, latency, cost, model mismatch, and env failure injection).

### 6.2 Verification Method (`internal/runners`)
- `TestRT04_ChildCLIEnvNeverExposesRealAPIKey`: execute mock binary printing `env`, assert real Keychain key absent everywhere (`RT-04`).
- `TestClaudeCodeControlledRequiresAPIKey`: assert `controlled` fails without API key (`D-09`), never silently dropping `--bare`.
- `TestIsolationAndModelMismatch`: verify extra skill/CLAUDE.md in `system/init` → `env_failed`; answered model mismatch → `failed` (`F-07`); `private/` deleted unread (`F-10`).
- `TestOllamaLoopbackEnforcement`: assert `OllamaRunner` rejects non-loopback host & 302 redirect (`D-10d`, `RT-10`).

---

## 7. `internal/grade` — 5 Grader Kinds, Anti-Injection Judge & Statistics (Wave 2B)

### 7.1 Core Data Types & Functions
```go
type GraderSpec struct { ID string; Kind string; Config json.RawMessage } // file|regex|behaviour|llm|plugin
type VerdictSummary struct {
    CaseID string; GraderID string
    KA, NA, KB, NB, EnvFailures int
    Result string // "A wins" | "B wins" | "Tie" | "Hold" | "Tie, unstable"
    FisherP float64
    AdoptionAllowed bool
}

func ImportClaudeEvalFolder(ctx context.Context, st *store.Store, projectID, evalDir string) ([]store.Case, error)
func EvaluateRun(ctx context.Context, run store.RunBundle, graders []GraderSpec, deps GradeDeps) ([]store.GraderResult, error)
func BuildNonceIsolatedJudgePrompt(rubric string, cleanedContent []byte, nonce string) string // N-11
func ComputeVerdicts(runs []store.RunBundle, targetCaseIDs map[string]bool) ([]store.Verdict, bool)
func FisherExactTwoSided(kA, nA, kB, nB int) float64
func RequiredRepeatsForPower(pA, pB, alpha, targetPower float64) int // INF-05
```

### 7.2 Anti-Injection Judge (`N-11`, `RT-06`) & Exact Statistics (`F-11`)
- **LLM Judge (`RT-06`)**: Wraps untrusted reply + `cleaned_trace` inside a per-call 128-bit random nonce delimiter (`<<<UNTRUSTED_DATA_<nonce>>> ... <<<END_UNTRUSTED_DATA_<nonce>>>`), invokes `DirectModelClient` with **zero tools** through `egress.Gate.Prepare(PurposeJudge, ...)`, and parses strictly against `{"result":"pass"|"fail","reason":"..."}` JSON schema (rejecting hijacked free-form prose as `error` or `fail` without executing instructions).
- **9-4 Rule & Two-Sided Fisher Exact Test**: Exact log-factorial hypergeometric computation summing all tables with $P(table) \le P(observed) + 10^{-12}$. Strictly excludes `run_kind != 'experiment'` (`D-13`) and `status == 'env_failed'` (`F-12`).

### 7.3 Verification Method (`internal/grade`)
- `TestVerdictHRSkillLiteGolden`: verify `0/3` vs `3/3` returns `"B wins"` and exact two-sided Fisher $p = 0.1000$, and `env_failed` runs are excluded from denominator (`F-11`, `F-12`).
- `TestRT06_JudgePromptInjectionIsolation`: feed `testdata/fixtures/security/judge_prompt_injection.json`, assert nonce wrapper isolates injection, zero tools passed, strict JSON schema enforced (`RT-06`).
- `TestExploratoryAndTutorialRunsExcludedFromVerdicts`: assert `D-13` & `D-15` non-experiment runs NEVER enter verdict denominators.

---

## 8. `internal/engine` — Experiment, Playground & Scenario Orchestrator (Wave 3A)

### 8.1 Core Data Types & Functions
```go
type Engine struct { ... }
func (e *Engine) EstimateExperiment(ctx context.Context, req EstimateRequest) (EstimateResult, error)
func (e *Engine) CreateExperiment(ctx context.Context, req CreateExperimentRequest) (store.Experiment, error) // enforces non-empty criteria (F-09) & D-09
func (e *Engine) StartExperiment(ctx context.Context, expID string) error
func (e *Engine) ResumeExperiment(ctx context.Context, expID string, newCostCap float64) error // LE-01 event append
func (e *Engine) CancelExperiment(ctx context.Context, expID string) error // process-group kill
func (e *Engine) EmergencyStopAll(ctx context.Context) int // INF-04 global panic kill switch
func (e *Engine) RunExploratory(ctx context.Context, req ExploratoryRequest) (store.RunBundle, error) // D-13
func (e *Engine) RunTutorialCheck(ctx context.Context, req TutorialRunRequest) (store.RunBundle, error) // D-15
```

### 8.2 Interleaving, Slot Pooling & Cost Cap Logic (`F-09`, `LE-01`–`LE-03`)
- **Schedule**: For `caseIdx` in `0..C-1` and `rep` in `0..R-1`: if `(caseIdx + rep) % 2 == 0` run `[A, B]` else `[B, A]`. Both arms of the pair acquire the SAME `slot-k` sequentially so `cwd` and `HOME` are identical (`02-design.md` §5.4).
- **Cost Cap (`N-05`, `LE-01`)**: After every pair, compare cumulative spent cost + next pair estimate against effective cap (`GetEffectiveExperimentState`). If exceeded, append `experiment_event(status="paused_cost_cap")` and stop scheduling until `ResumeExperiment` appends `experiment_event(status="running", cost_cap=newCap)`.
- **Terminal Commit (`LE-02`, `LE-03`)**: Each run commits atomically via `store.CommitRunAtomic`. On completion or cancellation, append terminal `experiment_event`, compute final verdicts via `grade.ComputeVerdicts`, and persist via `store.AppendVerdict`.

### 8.3 Verification Method (`internal/engine`)
- `TestExperimentCriteriaInterleaveCostCapResumeCancel`: using `FakeRunner`, verify empty criteria rejected, `(i+r)%2` alternating order on shared `slot-k`, mid-experiment fingerprint drift → `env_failed`, cost cap pauses (`paused_cost_cap`) and resumes cleanly via `LE-01` with ZERO SQL `UPDATE`s, cancel kills process group cleanly, and terminal verdicts append once (`LE-02`).
- `TestPlaygroundAndScenarioReplay`: assert `run_kind=exploratory` uses `slot-k`, never alters experiment verdicts, and mocked scenario carries `mock` flag in environment fingerprint (`F-38`, `F-39`, `D-13`).

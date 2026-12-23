# 021. Wave 2.2 Track 2B (`internal/grade`) Handoff Record

- **Actor**: `Graders & Statistics Builder (2B)` + Coordinator surgical recovery after transient DNS disconnect
- **Date**: 2026-12-23
- **Status**: **DONE & VERIFIED**

## Files Created
- `/Users/wm-it-25_0220/Work/github/lab/zoorompt/internal/grade/types.go`: `GraderSpec`, `EncodeGraderSpecs`/`DecodeGraderSpecs`/`ValidateGraderSpecs`, `FileGraderConfig`, `RegexGraderConfig`, `BehaviourGraderConfig`, `LLMGraderConfig`, `PluginGraderConfig`, consumer-owned zero-tool `LLMCompleter` (`LLMMessage`, `LLMRequest`, `LLMResponse`), `GradeDeps`, `VerdictSummary`, `ToVerdictSummaries`.
- `/Users/wm-it-25_0220/Work/github/lab/zoorompt/internal/grade/graders.go`: `GenerateNonce`, `BuildNonceIsolatedJudgePrompt` (`N-11`, `RT-06`), `ParseStrictJudgeJSON`, `EvaluateRun` implementing all 5 grader kinds (`file`, `regex`, `behaviour`, `llm` via `egress.Gate` Rows 3–6, `plugin` via `plugins.PluginInvoker` with `cleanedTraceBlob`-only artifacts).
- `/Users/wm-it-25_0220/Work/github/lab/zoorompt/internal/grade/eval_import.go`: `ImportClaudeEvalFolder` (`F-04`, supports `evals.json` and per-case folders, enforces `osx.ContainPath` refusing `private/` and path traversal per `N-12`).
- `/Users/wm-it-25_0220/Work/github/lab/zoorompt/internal/grade/verdict.go`: `ClassifyNineFour` (9-4 rule), `FisherExactTwoSided` (exact log-factorial two-sided Fisher test), `ComputeVerdicts` (strictly filters `run_kind == "experiment"`, excludes `env_failed`/`cancelled` from denominators, emits `GraderID: ""` case verdicts + per-grader verdicts, computes `adoptionAllowed`), `ExactFisherPower`, `RequiredRepeatsForPower` (`INF-05` with downward sawtooth refinement).
- `/Users/wm-it-25_0220/Work/github/lab/zoorompt/internal/grade/grade_test.go` & `verdict_test.go`.

## Verification Results
- `go vet ./internal/grade` — **PASS**
- `go test -race -count=1 -v ./internal/grade` — **100% PASS** (`TestRT06_JudgePromptInjectionIsolation`, `TestAllFiveGraderKindsAndEvalImport`, `TestPackageImportBoundary`, `TestVerdictHRSkillLiteGolden`, `TestExploratoryAndTutorialRunsExcludedFromVerdicts`, `TestNineFourAllOutcomesAndAdoptionRules`, `TestFisherExactTwoSidedAccuracy`, `TestRequiredRepeatsForPower`).
- `CGO_ENABLED=0 go test -count=1 ./internal/grade` — **PASS**
- Strict import boundary verified: imports ONLY stdlib + `internal/{osx,store,egress,trace,plugins}` (zero import of `runners`/`review`/`api`).

# 023. Wave 2.2 Track 2D-rev — Layered Guide Library & Isolated Zero-Tool Prompt Reviewer (`internal/review`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 2.2 / Track 2D-rev
- **Owned Paths**: `internal/review/`, `docs/history/023-wave2d-review.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/review` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/review` covering:
1. 3-Layer Guide Library & Composer (`F-16`, `F-30`): `RegisterGuideEntry`, `InferVendorForModel`, `ComposeGuideSet`, `ImportFromGuidePack`.
2. Isolated Zero-Tool Prompt Reviewer, Strict Citation/Span Verifier with `"uncited"` fallback, Per-Project Review Cache, Egress Gate Authorization (Row 7 & Row 8 `D-10a`, `D-10f`), and Candidate-Fix Security Scanner Integration (`F-17`–`F-19`, `N-11`, `RT-07`).
3. Compile-Time & AST Isolation Verification (`F-18`) proving zero imports of `internal/review` and zero SQL/DAO references to `review`/`review_finding` inside `internal/runners` (and `internal/engine` once added), plus zero imports of `internal/runners`/`internal/engine`/`internal/api` and zero SQL `UPDATE`s inside `internal/review`.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/review/guides.go` | `RegisterGuideInput`, `GuideEntryContent`, `ValidateGuideLayer`, `RegisterGuideEntry`, `InferVendorForModel`, `ComposeGuideSet`, `LoadGuideSetEntries`, `LoadGuideEntryContents`, `ImportFromGuidePack`, `ImportFromGuidePackSince` (`F-16`, `F-30`). |
| `internal/review/review.go` | Narrow zero-tool `LLMCompleter` (`LLMRequest`/`LLMResponse`), `ReviewRequest`, `CitationVerification`, `VerifiedFinding`, `ReviewResult`, `VerifyCitation`, `RunReview` with 128-bit `crypto/rand` nonce-delimited prompts (`N-11`), `egress.Gate.Prepare` Row 7/8 enforcement (`D-10a`, `INF-15`), `D-10f` effective class derivation, per-project review caching (`F-19`), strict `F-17` citation/span verification (`"uncited"` fallback), `plugins.ScanCandidateFixes` (`N-11`/`RT-07`), optional `reviewer` plugin delegation (`F-30`), and append-only CAS + SQLite persistence (`N-04`, `D-18`). |
| `internal/review/isolation_test.go` | `TestReviewIsolationAST` (`F-18`): Go AST verification of `../runners/` (and `../engine/` when present) for zero `internal/review` imports, zero SQL references to `review`/`review_finding`, and zero review DAO calls; plus self-check on `internal/review` for zero `runners`/`engine`/`api` imports and zero SQL `UPDATE` statements. |
| `internal/review/review_test.go` | Comprehensive unit & integration test suite covering 3-layer exact guide composition, `guidePack` plugin import, strict citation/`uncited` fallback, per-project cache hit (0 LLM calls) & cross-project cache isolation, Row 8 event-triggered denial across all 3 data classes (provider & loopback), `RT-07` `malicious_candidate_fix.json` security scan, `D-10f` `version_floor` elevation, `N-11` non-JSON hijack rejection, `INF-15` live secret blocking, pre-composed `GuideSetID` + LSP range parsing, and optional reviewer plugin delegation. |

---

## 3. Key Types & Interfaces Implemented

### 3.1 Layered Guide Library (`guides.go`)
- `RegisterGuideInput{Layer, Title, SourceURL, FetchedAt, Quote, Text}`
- `GuideEntryContent{Entry store.GuideEntry, Text string}`
- `ValidateGuideLayer(layer string) error` — strictly accepts `"common"`, `"vendor/<vendor>"`, or `"model/<model>"`.
- `RegisterGuideEntry(ctx, st *store.Store, in RegisterGuideInput) (store.GuideEntry, error)` — persists text blob to CAS, computes deterministic SHA-256 content hash (excluding `fetchedAt` for idempotency), writes `guide_entry`.
- `InferVendorForModel(targetModel string) string` — maps `claude-*` → `"anthropic"`, `gpt-*`/`o1*`/`o3*`/`o4*`/`codex*` → `"openai"`, `gemini-*`/`agy*` → `"google"`, `llama*`/`qwen*`/`mistral*`/`deepseek*` → `"ollama"`.
- `ComposeGuideSet(ctx, st *store.Store, targetModel, vendor string) (store.GuideSet, []store.GuideEntry, error)` — collects exact 3 layers, sorts hashes deterministically, computes `guide_set.id = sha256(targetModel + "\n" + json(sortedHashes))`, persists via `st.PutGuideSet`.
- `LoadGuideSetEntries(ctx, st *store.Store, guideSetID string) (store.GuideSet, []store.GuideEntry, error)` & `LoadGuideEntryContents(st *store.Store, entries []store.GuideEntry) ([]GuideEntryContent, error)`.
- `ImportFromGuidePack(ctx, st *store.Store, invoker plugins.PluginInvoker, installID string) ([]store.GuideEntry, error)` & `ImportFromGuidePackSince(...)`.

### 3.2 Isolated Reviewer, Citation Verifier & Cache (`review.go`)
- Narrow LLM boundary (`F-18`, zero `internal/runners` import):
  - `LLMCompleter { Complete(ctx context.Context, req LLMRequest) (LLMResponse, error) }`
- Constants & sentinels:
  - `UncitedEntryHash = "uncited"`, `DefaultLensVersion = "review-v1"`
  - `ErrInvalidGuideLayer`, `ErrEmptyGuideText`, `ErrInvalidTargetModel`, `ErrGuideSetNotFound`, `ErrInvalidReviewRequest`, `ErrEgressGateRequired`, `ErrLLMUnavailable`, `ErrInvalidReviewOutput`
- Core entrypoints:
  - `VerifyCitation(entryHash, quotedSpan string, guideIndex map[string]GuideEntryContent) CitationVerification`
  - `RunReview(ctx, st *store.Store, gate *egress.Gate, llm LLMCompleter, req ReviewRequest) (ReviewResult, error)`

---

## 4. Tests Run & Results

- `go vet ./internal/review` — **PASS**
- `go test -race -count=1 -v ./internal/review` — **PASS (9/9 test suites, 100% of subtests)**:
  - `TestReviewIsolationAST` (3 subtests: `runners`, `engine` placeholder, `review` self-check) — **PASS**
  - `TestGuideComposeThreeLayersExact` — **PASS**
  - `TestImportFromGuidePack` — **PASS**
  - `TestReviewCitationVerificationUncitedFallback` — **PASS**
  - `TestReviewPerProjectCacheHitZeroLLMCalls` — **PASS**
  - `TestReviewEventTriggeredDenied` (6 subtests: all 3 data classes × provider/loopback, including with pre-populated cache) — **PASS**
  - `TestReviewCandidateFixSecurityScannerIntegration` (`testdata/fixtures/security/malicious_candidate_fix.json`, `RT-07`) — **PASS**
  - `TestReviewEffectiveDataClassAndInjectionGuard` (`D-10f` `version_floor`, `N-11` non-JSON hijack rejection) — **PASS**
  - `TestReviewPluginDelegationAndCaching` (`F-30` reviewer plugin + citation check + fix scan + `uiCards` XSS strip + cache) — **PASS**
  - `TestReviewPrecomposedGuideSetAndSecretBlocking` (pre-composed `GuideSetID`, LSP range object parsing, `INF-15` secret detection) — **PASS**
- `CGO_ENABLED=0 go test -count=1 ./internal/review` — **PASS**

---

## 5. Handoff Notes for Downstream Waves (2.3 – 4)

1. **Wave 2.3 (`internal/analyse`, `internal/engine`)**:
   - `internal/engine` MUST NEVER import `internal/review` or read `review`/`review_finding` tables; once `internal/engine/` exists, `TestReviewIsolationAST` automatically activates AST enforcement on `../engine/` as well (`F-18`).
   - When `internal/analyse` implements `CreateSuggestionVersion` from a review finding (`F-23`), read `reviewResult.EffectiveClass` (or `st.EffectiveReviewClass(ctx, reviewID)`) and write `version_floor(version_id, 'review', reviewID, effClass)` (`D-10f`).
2. **Wave 3.2 & Wave 4 (`internal/api`, `cmd/zoorompt`)**:
   - Wire `GET/POST /api/guides`, `GET /api/guides/compose?targetModel=...`, and `GET/POST /api/reviews` directly to `review.RegisterGuideEntry`, `review.ComposeGuideSet`, and `review.RunReview`.
   - Adapt `runners.DirectModelClient` (`ClaudeAPIRunner`, `OllamaRunner`, `OpenAIRunner`) to `review.LLMCompleter` inside `internal/api` or `cmd/zoorompt` (never inside `internal/review`).
   - Surface `ReviewResult.SecurityFindings` prominently in Candidate Diff preview and never auto-apply `CandidateFixes` (`F-33`, `N-11`).

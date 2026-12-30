package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// ============================================================================
// One-Click AI Prompt/Skill Optimization, Quick A/B Compare & Catalog Scan
// ============================================================================

// OptimizeVersionRequestDTO configures POST /api/projects/{id}/versions/{ver}/optimize.
type OptimizeVersionRequestDTO struct {
	Goal            string `json:"goal"`
	TargetFile      string `json:"targetFile,omitempty"`
	Runner          string `json:"runner,omitempty"`
	Model           string `json:"model"`
	Effort          string `json:"effort,omitempty"`
	RunID           string `json:"runId,omitempty"`
	ExperimentID    string `json:"experimentId,omitempty"`
	IncludeGuides   bool   `json:"includeGuides,omitempty"`
	ConfirmProvider bool   `json:"confirmProvider,omitempty"`
}

// OptimizeVersionResponseDTO returns a candidate diff preview without mutating any stored version (N-04, N-11).
type OptimizeVersionResponseDTO struct {
	Summary              string                  `json:"summary"`
	Rationale            string                  `json:"rationale"`
	TargetFile           string                  `json:"targetFile"`
	OriginalContent      string                  `json:"originalContent"`
	ProposedContent      string                  `json:"proposedContent"`
	ExpectedImprovements []string                `json:"expectedImprovements"`
	EvidenceUsed         []string                `json:"evidenceUsed"`
	DiffLines            []DiffLineDTO           `json:"diffLines"`
	SecurityFindings     []FixSecurityFindingDTO `json:"securityFindings"`
	Runner               string                  `json:"runner"`
	Model                string                  `json:"model"`
	LatencyMS            int64                   `json:"latencyMs"`
}

// QuickCompareRequestDTO configures streamlined 1-click A/B version comparison.
type QuickCompareRequestDTO struct {
	Name            string  `json:"name,omitempty"`
	AVersionID      string  `json:"aVersionId"`
	BVersionID      string  `json:"bVersionId"`
	PromptMessage   string  `json:"promptMessage"`
	Criteria        string  `json:"criteria"`
	Goal            string  `json:"goal,omitempty"`
	Runner          string  `json:"runner"`
	Model           string  `json:"model"`
	Mode            string  `json:"mode,omitempty"`
	Effort          string  `json:"effort,omitempty"`
	AuthMode        string  `json:"authMode,omitempty"`
	Repeats         int     `json:"repeats,omitempty"`
	CostCap         float64 `json:"costCap,omitempty"`
	ConfirmProvider bool    `json:"confirmProvider"`
}

// QuickCompareResponseDTO reports the newly created case and launched experiment.
type QuickCompareResponseDTO struct {
	CaseID       string `json:"caseId"`
	ExperimentID string `json:"experimentId"`
	Status       string `json:"status"`
	Repeats      int    `json:"repeats"`
	Runner       string `json:"runner"`
	Model        string `json:"model"`
}

func pathParam(r *http.Request, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(r.PathValue(n)); v != "" {
			return v
		}
	}
	return ""
}

// POST /api/projects/{id}/versions/{ver}/optimize
func (s *Server) handleOptimizeVersion(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and egress gate are required", nil)
		return
	}
	ctx := r.Context()
	projectID := pathParam(r, "projectId", "id")
	versionID := pathParam(r, "versionId", "ver")
	if projectID == "" || versionID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "project id and version id are required", nil)
		return
	}

	proj, err := s.deps.Store.GetProject(ctx, projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	pv, err := s.deps.Store.GetPromptVersion(ctx, versionID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req OptimizeVersionRequestDTO
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid optimize payload: "+err.Error(), nil)
		return
	}
	req.Goal = strings.TrimSpace(req.Goal)
	req.TargetFile = strings.TrimSpace(req.TargetFile)
	req.Runner = strings.TrimSpace(req.Runner)
	req.Model = strings.TrimSpace(req.Model)
	req.Effort = strings.TrimSpace(req.Effort)
	req.RunID = strings.TrimSpace(req.RunID)
	req.ExperimentID = strings.TrimSpace(req.ExperimentID)

	if req.Goal == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "optimization goal is required", nil)
		return
	}
	if req.Model == "" {
		if req.Runner != "" && s.agentManager != nil {
			if p, ok := s.agentManager.ResolveProvider(req.Runner); ok {
				cfg := s.agentManager.GetConfig()
				if ps, has := cfg.Providers[p.ID()]; has && strings.TrimSpace(ps.DefaultModel) != "" {
					req.Model = strings.TrimSpace(ps.DefaultModel)
				} else if dm := strings.TrimSpace(p.Metadata().DefaultModel); dm != "" {
					req.Model = dm
				}
			}
		}
		if req.Model == "" {
			if req.Runner != "" {
				req.Model = defaultModelForRunner(req.Runner)
			} else if s.agentManager != nil {
				req.Model = s.agentManager.ResolveDefaultTarget(ctx).Model
			}
			if req.Model == "" {
				req.Model = s.loadRunnerConfig().DefaultModel
			}
		}
	}
	if req.Model == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "model is required", nil)
		return
	}

	filesMap, _, err := diff.ReadVersionFiles(s.deps.Store, pv.ManifestBlob)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	if len(filesMap) == 0 {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "prompt version has no files to optimize", nil)
		return
	}

	targetFile, err := selectTargetOptimizeFile(filesMap, req.TargetFile)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
		return
	}
	originalContent := string(filesMap[targetFile])

	// Derive effective data class across project, version, and attached evidence (D-10f).
	classes := []store.DataClass{proj.DataClass}
	if vc, vErr := s.deps.Store.EffectiveVersionClass(ctx, versionID); vErr == nil {
		classes = append(classes, vc)
	}
	if req.RunID != "" {
		if rc, rErr := s.deps.Store.EffectiveRunClass(ctx, req.RunID); rErr == nil {
			classes = append(classes, rc)
		}
	}
	if req.ExperimentID != "" {
		if ec, eErr := s.deps.Store.EffectiveExperimentClass(ctx, req.ExperimentID); eErr == nil {
			classes = append(classes, ec)
		}
	}
	effClass := store.MaxClass(classes...)

	// Gather real execution & guide evidence so the optimizer debugs from observed data.
	evidenceUsed := []string{}
	var evidenceBuilder strings.Builder

	if req.RunID != "" {
		runEv, label, rErr := s.collectRunEvidence(ctx, req.RunID)
		if rErr != nil {
			mapDomainError(w, r, rErr)
			return
		}
		evidenceBuilder.WriteString(runEv)
		evidenceUsed = append(evidenceUsed, label)
	}

	if req.ExperimentID != "" {
		expEv, label, eErr := s.collectExperimentEvidence(ctx, req.ExperimentID)
		if eErr != nil {
			mapDomainError(w, r, eErr)
			return
		}
		evidenceBuilder.WriteString(expEv)
		evidenceUsed = append(evidenceUsed, label)
	}

	if req.IncludeGuides {
		guideEv, guideCount := s.collectGuideEvidence(ctx, req.Model)
		if guideCount > 0 {
			evidenceBuilder.WriteString(guideEv)
			evidenceUsed = append(evidenceUsed, fmt.Sprintf("guides:%d", guideCount))
		}
	}

	systemPrompt := buildOptimizeSystemPrompt()
	userPrompt := buildOptimizeUserPrompt(targetFile, originalContent, filesMap, req.Goal, evidenceBuilder.String())

	// Determine loopback status and enforce egress.Gate.Prepare (D-10a, D-12, INF-15).
	isLoopback := req.Runner == runners.RunnerOllama
	if req.Runner != "" && s.agentManager != nil {
		if p, ok := s.agentManager.ResolveProvider(req.Runner); ok {
			if ap, isAPI := p.(contracts.ModelAPIProvider); isAPI {
				cfg := s.agentManager.GetConfig()
				if ap.IsLoopbackOnly(cfg.Providers[p.ID()].BaseURL) {
					isLoopback = true
				}
			} else if p.Capabilities().LoopbackOnly {
				isLoopback = true
			}
		}
	}
	if !isLoopback && req.Runner != "" && s.deps.Runners != nil {
		if rnr, ok := s.deps.Runners.Get(req.Runner); ok && rnr.Capabilities().LocalLoopbackOnly {
			isLoopback = true
		}
	}
	destKind := egress.DestModelProvider
	if isLoopback {
		destKind = egress.DestLoopbackModel
	}
	purpose := egress.PurposeReview
	if req.RunID != "" || req.ExperimentID != "" {
		purpose = egress.PurposeAnalyse
	}
	destLabel := req.Runner
	if destLabel == "" {
		destLabel = "review_llm"
	}

	prep, gateErr := s.deps.Gate.Prepare(ctx, egress.Request{
		Actor:                  "author",
		Target:                 fmt.Sprintf("optimize:%s:%s", projectID, versionID),
		Destination:            destLabel + ":" + req.Model,
		DestKind:               destKind,
		Purpose:                purpose,
		DataClass:              effClass,
		TriggeredByEvent:       false,
		AuthorConfirmedConsent: req.ConfirmProvider,
		ContentType:            "text/plain",
	}, []byte(userPrompt))
	if gateErr != nil {
		mapDomainError(w, r, gateErr)
		return
	}
	if prep.Redacted && len(prep.Payload) > 0 {
		userPrompt = string(prep.Payload)
	}

	start := time.Now()
	rawText, usedRunner, answeredModel, callErr := s.invokeOptimizeModel(ctx, req.Runner, req.Model, req.Effort, effClass, systemPrompt, userPrompt, req.ConfirmProvider)
	latencyMS := time.Since(start).Milliseconds()
	if callErr != nil {
		mapDomainError(w, r, callErr)
		return
	}

	parsed, parseErr := parseOptimizationJSON(rawText, originalContent)
	if parseErr != nil {
		writeError(w, r, http.StatusBadGateway, CodeInternalError, "failed to parse model optimization response: "+parseErr.Error(), nil)
		return
	}

	// N-11 / RT-07: statically scan proposed candidate content before returning diff preview.
	rawFindings := plugins.ScanCandidateFixes([]plugins.TextEdit{
		{
			File: targetFile,
			Range: plugins.LSPRange{
				Start: plugins.LSPPosition{Line: 1, Character: 0},
				End:   plugins.LSPPosition{Line: 1, Character: 0},
			},
			NewText: parsed.ProposedContent,
		},
	})
	secFindings := toFixSecurityFindingDTOs(rawFindings)
	if len(rawFindings) > 0 {
		var auditSeq int64
		if row, aErr := s.deps.Store.AppendAudit(ctx, store.AuditEntry{
			Actor:       "author",
			Action:      "security.optimize_candidate_scan",
			Target:      projectID + ":" + versionID,
			Destination: "local",
			DataClass:   string(effClass),
			Outcome:     "warn:SUSPICIOUS_CANDIDATE_FIX",
		}); aErr == nil {
			auditSeq = row.Seq
		}
		s.PublishSecurityAlert(
			"SUSPICIOUS_CANDIDATE_FIX",
			"",
			fmt.Sprintf("AI optimization preview for %s triggered %d static security finding(s) (N-11).", targetFile, len(rawFindings)),
			auditSeq,
		)
	}

	// Compute unified line diff preview between current targetFile and proposedContent.
	hunks := diff.ComputeLineDiffHunks(originalContent, parsed.ProposedContent, 3)
	diffLines := flattenDiffLines(toDiffHunkDTOs(hunks))

	if answeredModel == "" {
		answeredModel = req.Model
	}
	if parsed.ExpectedImprovements == nil {
		parsed.ExpectedImprovements = []string{}
	}

	writeJSON(w, http.StatusOK, OptimizeVersionResponseDTO{
		Summary:              parsed.Summary,
		Rationale:            parsed.Rationale,
		TargetFile:           targetFile,
		OriginalContent:      originalContent,
		ProposedContent:      parsed.ProposedContent,
		ExpectedImprovements: parsed.ExpectedImprovements,
		EvidenceUsed:         evidenceUsed,
		DiffLines:            diffLines,
		SecurityFindings:     secFindings,
		Runner:               usedRunner,
		Model:                answeredModel,
		LatencyMS:            latencyMS,
	})
}

func selectTargetOptimizeFile(files map[string][]byte, requested string) (string, error) {
	if requested != "" {
		if _, ok := files[requested]; ok {
			return requested, nil
		}
		return "", fmt.Errorf("targetFile %q not found in version", requested)
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if strings.EqualFold(filepath.Base(p), "SKILL.md") {
			return p, nil
		}
	}
	for _, p := range paths {
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".md" || ext == ".txt" || ext == ".prompt" {
			return p, nil
		}
	}
	return paths[0], nil
}

func (s *Server) collectRunEvidence(ctx context.Context, runID string) (string, string, error) {
	bundle, err := s.deps.Store.GetRun(ctx, runID)
	if err != nil {
		return "", "", err
	}
	var sb strings.Builder
	sb.WriteString("\n### Execution Run Evidence\n")
	sb.WriteString(fmt.Sprintf("- Run ID: %s\n- Status: %s\n- Tokens: in=%d out=%d\n- Duration: %dms\n",
		bundle.Run.ID, bundle.Run.Status, bundle.Run.TokensIn, bundle.Run.TokensOut, bundle.Run.DurationMS))
	if bundle.Run.EnvFailureReason != "" {
		sb.WriteString(fmt.Sprintf("- Env Failure Reason: %s\n", bundle.Run.EnvFailureReason))
	}

	var replyText, stderrText string
	for _, art := range bundle.Artifacts {
		if art.Blob == "" {
			continue
		}
		if art.Kind == "reply" && replyText == "" {
			if raw, rErr := s.deps.Store.Blobs().Get(art.Blob); rErr == nil {
				replyText = truncateTextChars(string(raw), 4000)
			}
		}
		if art.Kind == "stderr" && stderrText == "" {
			if raw, rErr := s.deps.Store.Blobs().Get(art.Blob); rErr == nil {
				stderrText = truncateTextChars(string(raw), 2000)
			}
		}
	}
	if replyText != "" {
		sb.WriteString("#### Model Reply Excerpt\n```\n" + replyText + "\n```\n")
	}
	if stderrText != "" {
		sb.WriteString("#### Stderr Excerpt\n```\n" + stderrText + "\n```\n")
	}
	if len(bundle.GraderResults) > 0 {
		sb.WriteString("#### Grader Results\n")
		for _, gr := range bundle.GraderResults {
			sb.WriteString(fmt.Sprintf("- [%s] grader=%s: %s\n", gr.Result, gr.GraderID, truncateTextChars(gr.Reason, 400)))
		}
	}
	if len(bundle.TraceSteps) > 0 {
		sb.WriteString("#### Trace Steps\n")
		limit := len(bundle.TraceSteps)
		if limit > 20 {
			limit = 20
		}
		for i := 0; i < limit; i++ {
			st := bundle.TraceSteps[i]
			errTag := ""
			if st.IsError {
				errTag = " [ERROR]"
			}
			sb.WriteString(fmt.Sprintf("- #%d (%s)%s %s: %s\n", st.StepSeq, st.Kind, errTag, st.Title, truncateTextChars(st.Summary, 240)))
		}
	}
	return sb.String(), fmt.Sprintf("run:%s(%s)", bundle.Run.ID, bundle.Run.Status), nil
}

func (s *Server) collectExperimentEvidence(ctx context.Context, expID string) (string, string, error) {
	exp, state, _, err := s.deps.Store.GetExperiment(ctx, expID)
	if err != nil {
		return "", "", err
	}
	runs, _ := s.deps.Store.ListExperimentRuns(ctx, expID)
	verdicts, _ := s.deps.Store.ListExperimentVerdicts(ctx, expID)

	var aPass, aTotal, bPass, bTotal int
	var firstRunA, firstRunB string
	for _, run := range runs {
		switch run.Arm {
		case "A":
			if firstRunA == "" {
				firstRunA = run.ID
			}
			if run.Status == "passed" || run.Status == "failed" {
				aTotal++
				if run.Status == "passed" {
					aPass++
				}
			}
		case "B":
			if firstRunB == "" {
				firstRunB = run.ID
			}
			if run.Status == "passed" || run.Status == "failed" {
				bTotal++
				if run.Status == "passed" {
					bPass++
				}
			}
		}
	}

	var sb strings.Builder
	sb.WriteString("\n### A/B Experiment Evidence\n")
	sb.WriteString(fmt.Sprintf("- Experiment ID: %s (status=%s)\n", exp.ID, state.Status))
	sb.WriteString(fmt.Sprintf("- Arm A: %d/%d passed | Arm B: %d/%d passed\n", aPass, aTotal, bPass, bTotal))
	if len(verdicts) > 0 {
		sb.WriteString("#### Verdicts\n")
		for _, v := range verdicts {
			sb.WriteString(fmt.Sprintf("- case=%s grader=%s result=%s (A=%d/%d, B=%d/%d, p=%.4f)\n",
				v.CaseID, v.GraderID, v.Result, v.KA, v.NA, v.KB, v.NB, v.FisherP))
		}
	}
	if firstRunA != "" && firstRunB != "" {
		stepsA, errA := s.deps.Store.GetRunTraceSteps(ctx, firstRunA)
		stepsB, errB := s.deps.Store.GetRunTraceSteps(ctx, firstRunB)
		if errA == nil && errB == nil && (len(stepsA) > 0 || len(stepsB) > 0) {
			behavA, _ := s.deps.Store.GetRunBehaviourEvents(ctx, firstRunA)
			behavB, _ := s.deps.Store.GetRunBehaviourEvents(ctx, firstRunB)
			div := trace.CompareDivergenceWithTexts(firstRunA, firstRunB, stepsA, stepsB, behavA, behavB, nil, nil)
			if div.HasDivergence && div.FirstDivergenceStep > 0 {
				sb.WriteString(fmt.Sprintf("- First Divergence Step: #%d (Arm A: %s vs Arm B: %s)\n", div.FirstDivergenceStep, div.ArmAAction, div.ArmBAction))
			}
		}
	}

	return sb.String(), fmt.Sprintf("experiment:%s(A=%d/%d,B=%d/%d)", exp.ID, aPass, aTotal, bPass, bTotal), nil
}

func (s *Server) collectGuideEvidence(ctx context.Context, targetModel string) (string, int) {
	var entries []store.GuideEntry
	if targetModel != "" {
		if _, composed, err := review.ComposeGuideSet(ctx, s.deps.Store, targetModel, ""); err == nil && len(composed) > 0 {
			entries = composed
		}
	}
	if len(entries) == 0 {
		if all, err := s.deps.Store.ListGuideEntries(ctx, ""); err == nil {
			entries = all
		}
	}
	if len(entries) == 0 {
		return "", 0
	}
	limit := len(entries)
	if limit > 10 {
		limit = 10
	}
	var sb strings.Builder
	sb.WriteString("\n### Active Prompt Engineering Guides\n")
	used := 0
	for i := 0; i < limit; i++ {
		g := entries[i]
		txt := ""
		if g.TextBlob != "" {
			if raw, err := s.deps.Store.Blobs().Get(g.TextBlob); err == nil {
				txt = truncateTextChars(string(raw), 500)
			}
		}
		if txt == "" {
			continue
		}
		used++
		sb.WriteString(fmt.Sprintf("- [%s] (%s): %s\n", g.Layer, g.SourceURL, txt))
	}
	return sb.String(), used
}

func buildOptimizeSystemPrompt() string {
	return `You are an expert prompt & AI skill engineer.
Analyze the target prompt/skill file, the author's optimization goal, and any real execution/experiment/guide evidence.
Return ONLY valid JSON matching this exact schema (no prose outside JSON):
{
  "summary": "Concise 1-2 sentence summary of the optimization",
  "rationale": "Specific explanation connecting the edits to the goal and observed evidence",
  "proposedContent": "The COMPLETE revised content of the target file (never a partial patch)",
  "expectedImprovements": ["concrete measurable improvement 1", "concrete measurable improvement 2"]
}
Rules:
- Preserve YAML frontmatter structure if present.
- Never inject shell downloads, credential paths, destructive commands, or exfiltration URLs.
- Keep edits surgical, clear, and testable via A/B experiments.`
}

func buildOptimizeUserPrompt(targetFile, originalContent string, allFiles map[string][]byte, goal, evidence string) string {
	var sb strings.Builder
	sb.WriteString("### Optimization Goal\n")
	sb.WriteString(goal)
	sb.WriteString("\n\n### Target File: " + targetFile + "\n```\n")
	sb.WriteString(originalContent)
	sb.WriteString("\n```\n")

	if len(allFiles) > 1 {
		otherPaths := make([]string, 0, len(allFiles)-1)
		for p := range allFiles {
			if p != targetFile {
				otherPaths = append(otherPaths, p)
			}
		}
		sort.Strings(otherPaths)
		sb.WriteString("\n### Other Files in Version\n")
		for _, p := range otherPaths {
			sb.WriteString(fmt.Sprintf("- %s (%d bytes)\n", p, len(allFiles[p])))
		}
	}

	if strings.TrimSpace(evidence) != "" {
		sb.WriteString(evidence)
	}
	sb.WriteString("\nReturn ONLY the JSON object specified in your instructions.")
	return sb.String()
}

func (s *Server) invokeOptimizeModel(
	ctx context.Context,
	runnerID, model, effort string,
	dataClass store.DataClass,
	systemPrompt, userPrompt string,
	confirmProvider bool,
) (text, usedRunner, answeredModel string, err error) {
	// 1. Route through unified AgentManager FIRST when available and either:
	//    - runnerID resolves in AgentManager, OR
	//    - runnerID is empty and no test ReviewLLM mock is injected.
	if s.agentManager != nil {
		normalizedID := strings.TrimSpace(runnerID)
		_, resolvesInManager := s.agentManager.ResolveProvider(normalizedID)
		if resolvesInManager || (normalizedID == "" && s.deps.ReviewLLM == nil) {
			targetLabel := normalizedID
			if targetLabel == "" {
				targetLabel = "default"
			}
			resp, cErr := s.agentManager.Complete(ctx, contracts.CompleteRequest{
				ProviderID:             normalizedID,
				Model:                  model,
				Effort:                 effort,
				SystemPrompt:           systemPrompt,
				UserPrompt:             userPrompt,
				MaxTokens:              4096,
				JSONMode:               true,
				Purpose:                egress.PurposeReview,
				DataClass:              dataClass,
				Actor:                  "author",
				Target:                 "optimize:" + targetLabel,
				AuthorConfirmedConsent: confirmProvider,
				PreAuthorized:          true,
			})
			if cErr == nil {
				used := strings.TrimSpace(resp.ProviderID)
				if used == "" {
					used = normalizedID
				}
				return resp.Text, used, resp.AnsweredModel, nil
			}
			if resolvesInManager {
				if s.deps.ReviewLLM == nil || !errors.Is(cErr, runners.ErrRunnerNotFound) {
					return "", normalizedID, "", cErr
				}
			}
		}
	}

	// 2. Fallback to selected runner's DirectModelClient (e.g., RunnerFake in unit tests).
	if runnerID != "" && s.deps.Runners != nil {
		if rnr, ok := s.deps.Runners.Get(runnerID); ok {
			if dmc, ok := rnr.(runners.DirectModelClient); ok {
				resp, cErr := dmc.Complete(ctx, runners.DirectRequest{
					Model:                  model,
					Effort:                 effort,
					SystemPrompt:           systemPrompt,
					UserPrompt:             userPrompt,
					MaxTokens:              4096,
					JSONMode:               true,
					Purpose:                egress.PurposeReview,
					DataClass:              dataClass,
					Actor:                  "author",
					Target:                 "optimize:" + runnerID,
					AuthorConfirmedConsent: confirmProvider,
					PreAuthorized:          true,
				})
				if cErr != nil {
					return "", runnerID, "", cErr
				}
				return resp.Text, runnerID, resp.AnsweredModel, nil
			}
		}
	}

	// 3. Fallback to configured ReviewLLM completer.
	if s.deps.ReviewLLM != nil {
		provider := runnerID
		if provider == "" {
			provider = "review_llm"
		}
		resp, cErr := s.deps.ReviewLLM.Complete(ctx, review.LLMRequest{
			Provider:     provider,
			Model:        model,
			Effort:       effort,
			SystemPrompt: systemPrompt,
			UserPrompt:   userPrompt,
			MaxTokens:    4096,
			JSONMode:     true,
			DataClass:    dataClass,
		})
		if cErr != nil {
			return "", provider, "", cErr
		}
		return resp.Text, provider, resp.AnsweredModel, nil
	}

	// 4. Last resort: if runnerID was empty, try any registered DirectModelClient (claudeapi -> ollama -> openai -> fake).
	if s.deps.Runners != nil {
		for _, candidate := range []string{runners.RunnerClaudeAPI, runners.RunnerOllama, runners.RunnerOpenAI, runners.RunnerFake} {
			if rnr, ok := s.deps.Runners.Get(candidate); ok {
				if dmc, ok := rnr.(runners.DirectModelClient); ok {
					resp, cErr := dmc.Complete(ctx, runners.DirectRequest{
						Model:                  model,
						Effort:                 effort,
						SystemPrompt:           systemPrompt,
						UserPrompt:             userPrompt,
						MaxTokens:              4096,
						JSONMode:               true,
						Purpose:                egress.PurposeReview,
						DataClass:              dataClass,
						Actor:                  "author",
						Target:                 "optimize:" + candidate,
						AuthorConfirmedConsent: confirmProvider,
						PreAuthorized:          true,
					})
					if cErr != nil {
						return "", candidate, "", cErr
					}
					return resp.Text, candidate, resp.AnsweredModel, nil
				}
			}
		}
	}

	return "", runnerID, "", fmt.Errorf("no direct model client available for runner %q", runnerID)
}

type parsedOptimizationPayload struct {
	Summary              string   `json:"summary"`
	Rationale            string   `json:"rationale"`
	ProposedContent      string   `json:"proposedContent"`
	ExpectedImprovements []string `json:"expectedImprovements"`
}

// parseOptimizationJSON resiliently parses LLM JSON replies (direct JSON, ```json fenced blocks,
// embedded {...} extraction, and code-block fallback) so Claude/Gemini outputs parse reliably.
func parseOptimizationJSON(raw, originalContent string) (parsedOptimizationPayload, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return parsedOptimizationPayload{}, errors.New("model returned empty response")
	}

	tryUnmarshal := func(candidate string) (parsedOptimizationPayload, bool) {
		var out parsedOptimizationPayload
		if err := json.Unmarshal([]byte(candidate), &out); err != nil {
			return parsedOptimizationPayload{}, false
		}
		if strings.TrimSpace(out.ProposedContent) == "" && strings.TrimSpace(out.Summary) == "" {
			return parsedOptimizationPayload{}, false
		}
		return out, true
	}

	// 1. Direct JSON.
	if out, ok := tryUnmarshal(trimmed); ok {
		return finalizeParsedOptimization(out, originalContent), nil
	}

	// 2. Strip markdown code fences (```json ... ``` or ``` ... ```).
	if unfenced := stripMarkdownCodeFence(trimmed); unfenced != "" {
		if out, ok := tryUnmarshal(unfenced); ok {
			return finalizeParsedOptimization(out, originalContent), nil
		}
	}

	// 3. Extract outermost JSON object {...}.
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start {
		if out, ok := tryUnmarshal(trimmed[start : end+1]); ok {
			return finalizeParsedOptimization(out, originalContent), nil
		}
	}

	// 4. Graceful fallback: if model replied with a non-JSON markdown fenced prompt, use it as proposedContent.
	if block := stripMarkdownCodeFence(trimmed); block != "" && block != trimmed {
		return parsedOptimizationPayload{
			Summary:              "Proposed prompt optimization extracted from model response.",
			Rationale:            "Model returned a fenced markdown block instead of JSON; content extracted safely for diff review.",
			ProposedContent:      block,
			ExpectedImprovements: []string{"Review the diff preview before saving as a new version."},
		}, nil
	}

	return parsedOptimizationPayload{}, errors.New("response did not contain a valid JSON optimization object")
}

func finalizeParsedOptimization(out parsedOptimizationPayload, originalContent string) parsedOptimizationPayload {
	if strings.TrimSpace(out.ProposedContent) == "" {
		out.ProposedContent = originalContent
	}
	if strings.TrimSpace(out.Summary) == "" {
		out.Summary = "Generated candidate optimization."
	}
	if strings.TrimSpace(out.Rationale) == "" {
		out.Rationale = out.Summary
	}
	if out.ExpectedImprovements == nil {
		out.ExpectedImprovements = []string{}
	}
	return out
}

func stripMarkdownCodeFence(s string) string {
	idx := strings.Index(s, "```")
	if idx < 0 {
		return ""
	}
	rest := s[idx+3:]
	nl := strings.IndexByte(rest, '\n')
	if nl < 0 {
		return ""
	}
	body := rest[nl+1:]
	closeIdx := strings.LastIndex(body, "```")
	if closeIdx < 0 {
		return strings.TrimSpace(body)
	}
	return strings.TrimSpace(body[:closeIdx])
}

func flattenDiffLines(hunks []DiffHunkDTO) []DiffLineDTO {
	out := make([]DiffLineDTO, 0)
	for _, h := range hunks {
		out = append(out, h.Lines...)
	}
	return out
}

func truncateTextChars(s string, maxChars int) string {
	if maxChars <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars]) + "...(truncated)"
}

// ============================================================================
// POST /api/projects/{id}/quick-compare (1-Click A/B Comparison)
// ============================================================================

func (s *Server) handleQuickCompare(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Engine == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and execution engine are required", nil)
		return
	}
	ctx := r.Context()
	projectID := pathParam(r, "projectId", "id")
	if projectID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "project id is required", nil)
		return
	}
	if _, err := s.deps.Store.GetProject(ctx, projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req QuickCompareRequestDTO
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid quick-compare payload: "+err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.AVersionID = strings.TrimSpace(req.AVersionID)
	req.BVersionID = strings.TrimSpace(req.BVersionID)
	req.PromptMessage = strings.TrimSpace(req.PromptMessage)
	req.Criteria = strings.TrimSpace(req.Criteria)
	req.Goal = strings.TrimSpace(req.Goal)
	req.Runner = strings.TrimSpace(req.Runner)
	req.Model = strings.TrimSpace(req.Model)
	req.Mode = strings.TrimSpace(req.Mode)
	req.Effort = strings.TrimSpace(req.Effort)
	req.AuthMode = strings.TrimSpace(req.AuthMode)

	if !req.ConfirmProvider {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "confirmProvider=true is required before launching a quick compare (N-05)", nil)
		return
	}
	if req.AVersionID == "" || req.BVersionID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "aVersionId and bVersionId are required", nil)
		return
	}
	if req.AVersionID == req.BVersionID {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "aVersionId and bVersionId must be distinct versions", nil)
		return
	}
	if req.PromptMessage == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "promptMessage is required", nil)
		return
	}
	if req.Criteria == "" && req.Goal != "" {
		req.Criteria = "Compare Arm A vs Arm B on: " + req.Goal
	}
	if req.Criteria == "" {
		writeError(w, r, http.StatusBadRequest, CodeCriteriaRequired, "criteria (or goal) is required for A/B comparison", nil)
		return
	}
	if req.Runner == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "runner is required", nil)
		return
	}
	if req.Model == "" {
		req.Model = defaultModelForRunner(req.Runner)
	}

	repeats := req.Repeats
	if repeats < 1 {
		repeats = 1
	}
	if repeats > 10 {
		repeats = 10
	}
	costCap := req.CostCap
	if costCap <= 0 {
		costCap = 1.00
	}

	mode := req.Mode
	if mode == "" {
		switch req.Runner {
		case runners.RunnerClaudeCode, runners.RunnerAntigravity, runners.RunnerCodex:
			mode = runners.ModeHarness
		default:
			mode = runners.ModeControlled
		}
	}
	authMode := req.AuthMode
	if authMode == "" {
		switch {
		case req.Runner == runners.RunnerOllama:
			authMode = runners.AuthModeLocal
		case mode == runners.ModeHarness && (req.Runner == runners.RunnerClaudeCode || req.Runner == runners.RunnerAntigravity || req.Runner == runners.RunnerCodex):
			authMode = runners.AuthModeOAuth
		default:
			authMode = runners.AuthModeAPIKey
		}
	}

	// 1. Append-only deterministic case creation.
	suite := req.Name
	if suite == "" {
		suite = "quick-compare"
	}
	msgBlob, _, err := s.deps.Store.Blobs().Put([]byte(req.PromptMessage))
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	gradersJSON, err := grade.EncodeGraderSpecs(nil)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	gradersBlob, _, err := s.deps.Store.Blobs().Put(gradersJSON)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	inputsManifestBlob, _, err := s.deps.Store.Blobs().Put(nil)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	h := sha256.Sum256([]byte(suite + "\x00" + msgBlob + "\x00\x00" + inputsManifestBlob + "\x00" + gradersBlob))
	caseID := hex.EncodeToString(h[:])

	c := store.Case{
		ID:             caseID,
		Suite:          suite,
		MessageBlob:    msgBlob,
		InputsManifest: inputsManifestBlob,
		GradersBlob:    gradersBlob,
	}
	if err := s.deps.Store.PutCase(ctx, c, projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	// 2. Create formal experiment.
	question := req.Name
	if question == "" {
		question = req.Criteria
	}
	exp, err := s.deps.Engine.CreateExperiment(ctx, engine.CreateExperimentRequest{
		ProjectID:  projectID,
		AVersionID: req.AVersionID,
		BVersionID: req.BVersionID,
		CaseIDs:    []string{caseID},
		Criteria: engine.Criteria{
			Question:     question,
			PassLine:     req.Criteria,
			DecisionRule: "9-4",
		},
		RunsPerCase: repeats,
		CostCap:     costCap,
		Environment: engine.EnvironmentSpec{
			Runner:   req.Runner,
			Model:    req.Model,
			Mode:     mode,
			Effort:   req.Effort,
			AuthMode: authMode,
		},
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// 3. Start execution immediately.
	if err := s.deps.Engine.StartExperiment(ctx, exp.ID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	s.hub.Publish("experiment.status", WSExperimentStatusPayload{
		ExperimentID:  exp.ID,
		Status:        "running",
		Reason:        "quick_compare_started",
		CompletedRuns: 0,
		TotalRuns:     repeats * 2,
		SpentUSD:      0,
		CostCap:       costCap,
	})

	writeJSON(w, http.StatusCreated, QuickCompareResponseDTO{
		CaseID:       caseID,
		ExperimentID: exp.ID,
		Status:       "running",
		Repeats:      repeats,
		Runner:       req.Runner,
		Model:        req.Model,
	})
}

// ============================================================================
// POST /api/plugins/catalog/scan (1-Click Catalog Plugin Install Guard Scan)
// ============================================================================

func (s *Server) handleScanCatalogPlugin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PluginID string `json:"pluginId"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid catalog scan payload: "+err.Error(), nil)
		return
	}
	req.PluginID = strings.TrimSpace(req.PluginID)
	if req.PluginID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "pluginId is required", nil)
		return
	}
	if strings.TrimSpace(s.deps.CatalogPath) == "" {
		writeError(w, r, http.StatusNotFound, CodeNotFound, "plugin catalog path is not configured", nil)
		return
	}

	entries, err := s.loadCatalogEntries()
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	var matched *plugins.CatalogEntry
	for i := range entries {
		if entries[i].ID == req.PluginID {
			matched = &entries[i]
			break
		}
	}
	if matched == nil {
		writeError(w, r, http.StatusNotFound, CodeNotFound, fmt.Sprintf("catalog plugin %q not found", req.PluginID), map[string]any{
			"pluginId": req.PluginID,
		})
		return
	}

	resolvedDir := resolveCatalogLocalPath(matched.LocalPath, s.deps.CatalogPath, s.deps.DataDir)
	gitURL := ""
	if resolvedDir == "" && strings.TrimSpace(matched.RepoURL) != "" && strings.TrimSpace(matched.CommitSHA) != "" {
		gitURL = strings.TrimSuffix(strings.TrimSpace(matched.RepoURL), "/") + "#" + strings.TrimSpace(matched.CommitSHA)
	}
	if resolvedDir == "" && gitURL == "" {
		writeError(w, r, http.StatusNotFound, CodeNotFound, fmt.Sprintf("unable to locate local path for catalog plugin %q", req.PluginID), map[string]any{
			"pluginId":  req.PluginID,
			"localPath": matched.LocalPath,
		})
		return
	}

	var report plugins.ScanReport
	if s.deps.Plugins != nil {
		report, err = s.deps.Plugins.ScanSource(r.Context(), resolvedDir, gitURL)
	} else {
		report, err = plugins.ScanPluginSource(resolvedDir, gitURL, "")
	}
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Cache scanned source by treeSha256 so 1-click POST /api/plugins/install works without re-typing paths.
	if report.TreeSHA256 != "" {
		s.scanMu.Lock()
		s.scannedPlugins[report.TreeSHA256] = scannedPluginRecord{
			SourceDir: resolvedDir,
			GitURL:    gitURL,
			Report:    report,
			ScannedAt: s.clock().UTC(),
		}
		s.scanMu.Unlock()
	}

	writeJSON(w, http.StatusOK, toPluginScanReportDTO(report))
}

func (s *Server) loadCatalogEntries() ([]plugins.CatalogEntry, error) {
	if s.deps.Plugins != nil {
		return s.deps.Plugins.ListCatalog(s.deps.CatalogPath)
	}
	raw, err := os.ReadFile(s.deps.CatalogPath)
	if err != nil {
		return nil, err
	}
	var entries []plugins.CatalogEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		var wrapped struct {
			Plugins []plugins.CatalogEntry `json:"plugins"`
		}
		if wErr := json.Unmarshal(raw, &wrapped); wErr != nil {
			return nil, fmt.Errorf("parse plugin catalog: %w", wErr)
		}
		entries = wrapped.Plugins
	}
	return entries, nil
}

func resolveCatalogLocalPath(localPath, catalogPath, dataDir string) string {
	lp := strings.TrimSpace(localPath)
	if lp == "" {
		return ""
	}
	candidates := make([]string, 0, 5)
	candidates = append(candidates, lp)
	if cwd, err := os.Getwd(); err == nil && !filepath.IsAbs(lp) {
		candidates = append(candidates, filepath.Join(cwd, lp))
	}
	if strings.TrimSpace(catalogPath) != "" {
		catDir := filepath.Dir(catalogPath)
		candidates = append(candidates,
			filepath.Join(catDir, filepath.Base(lp)),
			filepath.Join(catDir, lp),
			filepath.Join(catDir, "..", "..", lp),
		)
	}
	if strings.TrimSpace(dataDir) != "" {
		candidates = append(candidates, filepath.Join(dataDir, "plugins-bundled", filepath.Base(lp)))
	}

	for _, c := range candidates {
		cleaned := filepath.Clean(c)
		if fi, err := os.Stat(cleaned); err == nil && fi.IsDir() {
			if abs, aErr := filepath.Abs(cleaned); aErr == nil {
				return abs
			}
			return cleaned
		}
	}
	return ""
}

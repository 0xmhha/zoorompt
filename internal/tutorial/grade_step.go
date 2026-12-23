package tutorial

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/store"
)

// CheckStepRequest configures an isolated learner grading attempt on one workshop step (F-45, D-15, N-05).
type CheckStepRequest struct {
	WorkshopID          string                 `json:"workshopId"`
	StepID              string                 `json:"stepId"`
	ProjectID           string                 `json:"projectId,omitempty"` // optional; defaults to workshop's isolated tutorial project
	LearnerFiles        map[string][]byte      `json:"learnerFiles"`
	PromptKind          string                 `json:"promptKind,omitempty"` // optional; inferred by diff.ImportInlineFiles
	Environment         engine.EnvironmentSpec `json:"environment"`
	Judge               engine.JudgeOptions    `json:"judge,omitempty"`
	CostCapUSD          float64                `json:"costCapUsd"`          // MUST be > 0 (N-05)
	ApproveAllowedTools bool                   `json:"approveAllowedTools"` // MUST be true when step requests tools (D-15)
	IncludeAnswerDiff   bool                   `json:"includeAnswerDiff"`   // compute ChangeUnits + FileDiffs vs verified answer
	ConfirmElevation    bool                   `json:"confirmElevation,omitempty"`
}

// CaseCheckResult summarizes one isolated run_kind="tutorial" grading execution for a step case.
type CaseCheckResult struct {
	CaseID        string               `json:"caseId"`
	RunID         string               `json:"runId"`
	RunKind       string               `json:"runKind"`
	Status        string               `json:"status"`
	Passed        bool                 `json:"passed"`
	FinalReply    string               `json:"finalReply"`
	GraderResults []store.GraderResult `json:"graderResults"`
	CostUSD       float64              `json:"costUsd"`
	Feedback      []string             `json:"feedback"`
}

// AnswerDiff compares the learner's edited files against the workshop step's verified reference answer
// alongside any empirical A/B evidence explaining why the answer outperforms the starter (F-45).
type AnswerDiff struct {
	ChangeUnits     []diff.ChangeUnitResult `json:"changeUnits"`
	FileDiffs       []diff.FileDiff         `json:"fileDiffs"`
	AnswerFiles     map[string][]byte       `json:"answerFiles"`
	EvidenceSummary string                  `json:"evidenceSummary,omitempty"`
}

// StepCheckResult captures the full grading outcome, F-37 structural diagnostics, immutable tutorial_progress
// record, actionable feedback, and optional verified answer diff for a single learner check attempt.
type StepCheckResult struct {
	WorkshopID   string                      `json:"workshopId"`
	StepID       string                      `json:"stepId"`
	VersionID    string                      `json:"versionId"`
	Status       string                      `json:"status"` // "passed" | "failed"
	Passed       bool                        `json:"passed"`
	Progress     store.TutorialProgress      `json:"progress"`
	Diagnostics  []diff.StructuralDiagnostic `json:"diagnostics"`
	CaseResults  []CaseCheckResult           `json:"caseResults"`
	Feedback     []string                    `json:"feedback"`
	TotalCostUSD float64                     `json:"totalCostUsd"`
	AnswerDiff   *AnswerDiff                 `json:"answerDiff,omitempty"`
}

// CheckStep grades a learner's edited files against a workshop step inside an isolated slot-k run
// (`run_kind="tutorial"`, `experiment_id=NULL`) without ever affecting formal experiment verdicts (F-45, D-15, N-05).
func (m *Manager) CheckStep(ctx context.Context, req CheckStepRequest) (StepCheckResult, error) {
	if m.Store == nil {
		return StepCheckResult{}, errors.New("tutorial manager store is required")
	}
	if m.Engine == nil {
		return StepCheckResult{}, errors.New("tutorial manager engine is required")
	}

	// N-05: enforce strictly positive cost cap before doing any work.
	if req.CostCapUSD <= 0 {
		return StepCheckResult{}, fmt.Errorf("%w: got %.4f", ErrInvalidCostCap, req.CostCapUSD)
	}

	// D-15: tutorials may never declare MCP servers.
	if len(req.Environment.DeclaredMCPs) > 0 || len(req.Environment.MCPConfigJSON) > 0 {
		return StepCheckResult{}, fmt.Errorf("%w: tutorial check environment cannot declare mcp_servers", ErrMCPServersForbidden)
	}

	workshop, err := m.GetWorkshop(req.WorkshopID)
	if err != nil {
		return StepCheckResult{}, err
	}
	step, ok := findWorkshopStep(workshop, req.StepID)
	if !ok {
		return StepCheckResult{}, fmt.Errorf("%w: %s/%s", ErrStepNotFound, workshop.ID, req.StepID)
	}

	// D-15: explicit learner approval is mandatory before running any step that requests allowedTools.
	effectiveTools := dedupeNonEmptyStrings(append(append([]string(nil), step.Config.AllowedTools...), req.Environment.AllowedTools...))
	if len(effectiveTools) > 0 && !req.ApproveAllowedTools {
		return StepCheckResult{}, fmt.Errorf("%w: step %q requests tools %v",
			ErrAllowedToolsApprovalRequired, step.Config.ID, effectiveTools)
	}

	if len(req.LearnerFiles) == 0 {
		return StepCheckResult{}, fmt.Errorf("%w: learnerFiles is empty", diff.ErrEmptyImport)
	}

	// Resolve isolated tutorial project (defaults to the workshop's dedicated shareable project).
	projectID := strings.TrimSpace(req.ProjectID)
	if projectID == "" {
		projectID = workshop.ProjectID
	}
	if projectID == "" {
		projectID, err = m.resolveOrCreateTutorialProject(ctx, workshop.ID, "")
		if err != nil {
			return StepCheckResult{}, err
		}
	}

	parentID := ""
	if step.StarterVersionID != "" {
		if _, err := m.Store.GetPromptVersion(ctx, step.StarterVersionID); err == nil {
			parentID = step.StarterVersionID
		}
	}

	// Persist learner's edited files as an immutable prompt_version with origin_kind="tutorial"
	// and collect Phase 1 zero-cost F-37 structural diagnostics.
	originID := fmt.Sprintf("%s/%s", workshop.ID, step.Config.ID)
	importReport, err := diff.ImportInlineFiles(
		ctx,
		m.Store,
		projectID,
		req.PromptKind,
		req.LearnerFiles,
		parentID,
		"tutorial:"+originID,
		diff.OriginTutorial,
		originID,
		req.ConfirmElevation,
	)
	if err != nil {
		return StepCheckResult{}, fmt.Errorf("import learner edit: %w", err)
	}

	// Build isolated tutorial environment spec (zero MCPs, approved allowedTools, step model default).
	env := req.Environment
	env.AllowedTools = effectiveTools
	env.DeclaredMCPs = nil
	env.MCPConfigJSON = nil
	if strings.TrimSpace(env.Model) == "" && step.Config.TargetModel != "" {
		env.Model = step.Config.TargetModel
	}

	// Execute isolated tutorial check for every step case via engine.RunTutorialCheck (run_kind="tutorial", experiment_id=NULL).
	caseResults := make([]CaseCheckResult, 0, len(step.Cases))
	var feedback []string
	var totalCostUSD float64
	allPassed := len(step.Cases) > 0
	var firstFailingRunID string
	var lastRunID string

	for _, diag := range importReport.Diagnostics {
		feedback = append(feedback, fmt.Sprintf("[STRUCTURAL:%s] %s (%s:%d): %s",
			strings.ToUpper(diag.Severity), diag.Code, diag.File, diag.Line, diag.Message))
	}

	for _, sc := range step.Cases {
		remainingCap := req.CostCapUSD - totalCostUSD
		if remainingCap <= 0 {
			return StepCheckResult{}, fmt.Errorf("%w: spent $%.4f of $%.4f cap before case %q",
				engine.ErrCostCapExceeded, totalCostUSD, req.CostCapUSD, sc.ID)
		}

		bundle, err := m.Engine.RunTutorialCheck(ctx, engine.TutorialRunRequest{
			ProjectID:           projectID,
			VersionID:           importReport.VersionID,
			WorkshopID:          workshop.ID,
			StepID:              step.Config.ID,
			Message:             sc.Message,
			InputFiles:          cloneFilesMap(sc.InputFiles),
			Environment:         env,
			Graders:             sc.Graders,
			Judge:               req.Judge,
			CostCap:             remainingCap,
			EnforceZeroCostCap:  true,
			ApproveAllowedTools: req.ApproveAllowedTools,
		})
		if err != nil {
			return StepCheckResult{}, fmt.Errorf("run tutorial check case %q: %w", sc.ID, err)
		}

		reply := extractRunReply(m.Store, bundle)
		casePassed := evaluateCaseOutcome(bundle, sc.Graders)
		caseFeedback := buildCaseFeedback(sc.ID, bundle, casePassed)

		caseResults = append(caseResults, CaseCheckResult{
			CaseID:        sc.ID,
			RunID:         bundle.Run.ID,
			RunKind:       bundle.Run.RunKind,
			Status:        bundle.Run.Status,
			Passed:        casePassed,
			FinalReply:    reply,
			GraderResults: bundle.GraderResults,
			CostUSD:       bundle.Run.CostUSD,
			Feedback:      caseFeedback,
		})
		feedback = append(feedback, caseFeedback...)
		totalCostUSD += bundle.Run.CostUSD
		lastRunID = bundle.Run.ID

		if !casePassed {
			allPassed = false
			if firstFailingRunID == "" {
				firstFailingRunID = bundle.Run.ID
			}
		}
	}

	status := "failed"
	progressRunID := firstFailingRunID
	if allPassed {
		status = "passed"
		progressRunID = lastRunID
	}
	if progressRunID == "" {
		progressRunID = lastRunID
	}

	// Append immutable tutorial_progress row (N-04, D-18).
	progress, err := m.Store.AppendTutorialProgress(ctx, store.TutorialProgress{
		WorkshopID: workshop.ID,
		StepID:     step.Config.ID,
		VersionID:  importReport.VersionID,
		RunID:      progressRunID,
		Status:     status,
	})
	if err != nil {
		return StepCheckResult{}, fmt.Errorf("append tutorial progress: %w", err)
	}

	res := StepCheckResult{
		WorkshopID:   workshop.ID,
		StepID:       step.Config.ID,
		VersionID:    importReport.VersionID,
		Status:       status,
		Passed:       allPassed,
		Progress:     progress,
		Diagnostics:  importReport.Diagnostics,
		CaseResults:  caseResults,
		Feedback:     feedback,
		TotalCostUSD: totalCostUSD,
	}

	if res.Diagnostics == nil {
		res.Diagnostics = []diff.StructuralDiagnostic{}
	}
	if res.Feedback == nil {
		res.Feedback = []string{}
	}

	// Optional verified answer diff via diff.ComputeChangeUnits + diff.ComputeFileDiff (F-45).
	if req.IncludeAnswerDiff {
		persistedLearnerFiles, _, readErr := diff.ReadVersionFiles(m.Store, importReport.ManifestBlob)
		if readErr != nil {
			persistedLearnerFiles = cloneFilesMap(req.LearnerFiles)
		}
		res.AnswerDiff = buildAnswerDiff(persistedLearnerFiles, step.AnswerFiles, step.EvidenceSummary)
	}

	return res, nil
}

// GetWorkshopProgress returns all append-only tutorial_progress attempts for workshopID
// along with each step's latest derived status ("not_started" | "in_progress" | "passed" | "failed").
func (m *Manager) GetWorkshopProgress(ctx context.Context, workshopID string) ([]store.TutorialProgress, map[string]string, error) {
	if m.Store == nil {
		return nil, nil, errors.New("tutorial manager store is required")
	}
	attempts, err := m.Store.ListTutorialProgress(ctx, workshopID)
	if err != nil {
		return nil, nil, err
	}
	latest := make(map[string]string)
	if w, err := m.GetWorkshop(workshopID); err == nil {
		for _, s := range w.Steps {
			latest[s.Config.ID] = "not_started"
		}
	}
	for _, a := range attempts {
		latest[a.StepID] = a.Status
	}
	return attempts, latest, nil
}

func findWorkshopStep(w Workshop, stepID string) (WorkshopStep, bool) {
	id := strings.TrimSpace(stepID)
	for _, s := range w.Steps {
		if s.Config.ID == id {
			return s, true
		}
	}
	return WorkshopStep{}, false
}

func evaluateCaseOutcome(bundle store.RunBundle, graders []grade.GraderSpec) bool {
	if bundle.Run.Status != "passed" {
		return false
	}
	if len(graders) > 0 && len(bundle.GraderResults) < len(graders) {
		return false
	}
	for _, gr := range bundle.GraderResults {
		if gr.Result != grade.ResultPass {
			return false
		}
	}
	return true
}

func buildCaseFeedback(caseID string, bundle store.RunBundle, passed bool) []string {
	var out []string
	if bundle.Run.Status == "env_failed" {
		out = append(out, fmt.Sprintf("[ENV_FAILED] case %s: %s", caseID, bundle.Run.EnvFailureReason))
	}
	for _, gr := range bundle.GraderResults {
		tag := strings.ToUpper(gr.Result)
		reason := strings.TrimSpace(gr.Reason)
		if reason == "" {
			reason = gr.Result
		}
		out = append(out, fmt.Sprintf("[%s] case %s / grader %s: %s", tag, caseID, gr.GraderID, reason))
	}
	if len(out) == 0 {
		if passed {
			out = append(out, fmt.Sprintf("[PASS] case %s passed", caseID))
		} else {
			out = append(out, fmt.Sprintf("[FAIL] case %s failed (run status: %s)", caseID, bundle.Run.Status))
		}
	}
	return out
}

func extractRunReply(st *store.Store, bundle store.RunBundle) string {
	for _, art := range bundle.Artifacts {
		if art.Kind == "reply" && art.Blob != "" {
			if raw, err := st.Blobs().Get(art.Blob); err == nil {
				return string(raw)
			}
		}
	}
	return ""
}

func buildAnswerDiff(learnerFiles, answerFiles map[string][]byte, evidenceSummary string) *AnswerDiff {
	changeUnits, _ := diff.ComputeChangeUnits(learnerFiles, answerFiles)
	if changeUnits == nil {
		changeUnits = []diff.ChangeUnitResult{}
	}

	pathSet := make(map[string]struct{}, len(learnerFiles)+len(answerFiles))
	for p := range learnerFiles {
		pathSet[p] = struct{}{}
	}
	for p := range answerFiles {
		pathSet[p] = struct{}{}
	}
	paths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	fileDiffs := make([]diff.FileDiff, 0, len(paths))
	for _, p := range paths {
		aBytes, hasA := learnerFiles[p]
		bBytes, hasB := answerFiles[p]
		var aArg, bArg []byte
		var aHash, bHash string
		if hasA {
			aArg = aBytes
			aHash = store.HashBytes(aBytes)
		}
		if hasB {
			bArg = bBytes
			bHash = store.HashBytes(bBytes)
		}
		fileDiffs = append(fileDiffs, diff.ComputeFileDiff(p, aHash, bHash, aArg, bArg))
	}

	return &AnswerDiff{
		ChangeUnits:     changeUnits,
		FileDiffs:       fileDiffs,
		AnswerFiles:     cloneFilesMap(answerFiles),
		EvidenceSummary: evidenceSummary,
	}
}

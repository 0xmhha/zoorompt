package tutorial

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

// ExportStepRequest configures exporting a verified shareable A/B experiment (and optional claim)
// into a self-contained, re-importable workshop folder (F-46, D-15).
type ExportStepRequest struct {
	ExperimentID string   `json:"experimentId"`
	ClaimID      string   `json:"claimId,omitempty"`
	WorkshopID   string   `json:"workshopId,omitempty"`   // defaults to "playbook-" + sanitized expID
	WorkshopName string   `json:"workshopName,omitempty"` // defaults to title / experiment question
	Description  string   `json:"description,omitempty"`
	StepID       string   `json:"stepId,omitempty"`    // defaults to "step-01"
	StepTitle    string   `json:"stepTitle,omitempty"` // defaults to experiment criteria question
	Level        string   `json:"level,omitempty"`     // beginner | intermediate | advanced (default: intermediate)
	Tags         []string `json:"tags,omitempty"`      // F-16 tags (common, vendor/*, model/*); derived from env.Model if omitted
	Hints        []string `json:"hints,omitempty"`     // optional hints; auto-derived from change units if omitted
	OutDir       string   `json:"outDir"`              // destination directory for workshop folder
	Actor        string   `json:"actor,omitempty"`
}

// ExportedStep summarizes a completed shareable-only F-46 workshop step export.
type ExportedStep struct {
	WorkshopID      string          `json:"workshopId"`
	StepID          string          `json:"stepId"`
	OutDir          string          `json:"outDir"`
	DataClass       store.DataClass `json:"dataClass"`
	AuditID         string          `json:"auditId"`
	ExperimentID    string          `json:"experimentId"`
	ClaimID         string          `json:"claimId,omitempty"`
	StarterVersion  string          `json:"starterVersion"`
	AnswerVersion   string          `json:"answerVersion"`
	FilesWritten    []string        `json:"filesWritten"`
	EvidenceSummary string          `json:"evidenceSummary"`
}

type exportedCaseInputRef struct {
	Src  string `json:"src"`
	Dest string `json:"dest"`
}

type exportedCaseRecord struct {
	ID      string                 `json:"id"`
	Suite   string                 `json:"suite"`
	Message string                 `json:"message"`
	Inputs  []exportedCaseInputRef `json:"inputs,omitempty"`
	Graders []grade.GraderSpec     `json:"graders"`
}

type exportedCaseSuite struct {
	Suite string               `json:"suite"`
	Cases []exportedCaseRecord `json:"cases"`
}

// ExportExperimentAsStep exports an author's verified A/B experiment (and optional claim) into a
// clean, importable workshop step directory (`config.yml`, `steps/<stepID>/README.md`, `starter/`,
// `answer/`, `cases/`) ONLY when every cited object has effective class `shareable` (F-46, D-15, D-10f).
//
// Security invariants enforced:
//   - Computes maxClass across experiment, project, change versions A & B (+ floors), all cases/scenarios,
//     and optional claim (+ follow-up experiments) per D-10f.
//   - Authorizes via egress.Gate.Prepare(DestExportTutorial, PurposeExport, maxClass) (Row 20):
//     refuses `redacted` and `local-only` with egress.ErrShareableOnlyRequired + mandatory audit row
//     before writing a single byte to disk, and runs INF-15 secret scanning over exported bytes.
//   - Writes every file strictly through osx.ContainPath, refusing private/ and traversal (N-12).
//   - Emits zero mcp_servers and guarantees clean round-trip via ImportWorkshop.
func (m *Manager) ExportExperimentAsStep(ctx context.Context, req ExportStepRequest) (ExportedStep, error) {
	if m.Store == nil {
		return ExportedStep{}, errors.New("tutorial manager store is required")
	}
	expID := strings.TrimSpace(req.ExperimentID)
	if expID == "" {
		return ExportedStep{}, fmt.Errorf("%w: experimentId is required", ErrInvalidWorkshop)
	}
	outDirRaw := strings.TrimSpace(req.OutDir)
	if outDirRaw == "" {
		return ExportedStep{}, fmt.Errorf("%w: outDir is required", ErrInvalidWorkshop)
	}
	absOutDir, err := filepath.Abs(outDirRaw)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("resolve outDir: %w", err)
	}
	if hasPrivateSegment(absOutDir) {
		return ExportedStep{}, fmt.Errorf("%w: outDir %s", ErrPrivatePathRefused, outDirRaw)
	}

	workshopID := strings.TrimSpace(req.WorkshopID)
	if workshopID == "" {
		workshopID = "playbook-" + strings.ToLower(expID)
	}
	if !isSafeIdentifier(workshopID) {
		return ExportedStep{}, fmt.Errorf("%w: invalid workshopId %q", ErrInvalidWorkshop, workshopID)
	}

	stepID := strings.TrimSpace(req.StepID)
	if stepID == "" {
		stepID = "step-01"
	}
	if !isSafeIdentifier(stepID) {
		return ExportedStep{}, fmt.Errorf("%w: invalid stepId %q", ErrInvalidWorkshop, stepID)
	}

	level := strings.ToLower(strings.TrimSpace(req.Level))
	if level == "" {
		level = "intermediate"
	}
	if !validLevels[level] {
		return ExportedStep{}, fmt.Errorf("%w: invalid workshop level %q", ErrInvalidWorkshop, level)
	}

	// 1. Load experiment, change, versions A & B, environment, cases, verdicts, and optional claim.
	exp, _, expCases, err := m.Store.GetExperiment(ctx, expID)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("load experiment %s: %w", expID, err)
	}
	ch, _, err := m.Store.GetChangeByID(ctx, exp.ChangeID)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("load change %s: %w", exp.ChangeID, err)
	}
	verA, err := m.Store.GetPromptVersion(ctx, ch.AVersion)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("load version A %s: %w", ch.AVersion, err)
	}
	verB, err := m.Store.GetPromptVersion(ctx, ch.BVersion)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("load version B %s: %w", ch.BVersion, err)
	}
	env, err := m.Store.GetEnvironment(ctx, exp.EnvironmentID)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("load environment %s: %w", exp.EnvironmentID, err)
	}
	verdicts, err := m.Store.ListExperimentVerdicts(ctx, exp.ID)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("list experiment verdicts: %w", err)
	}

	var claim *store.ClaimWithStatus
	claimID := strings.TrimSpace(req.ClaimID)
	if claimID != "" {
		cws, err := m.Store.GetClaim(ctx, claimID)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("load claim %s: %w", claimID, err)
		}
		claim = &cws
	}

	// 2. Compute D-10f effective class across experiment, change versions A & B, every case, and optional claim.
	expClass, err := m.Store.EffectiveExperimentClass(ctx, exp.ID)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("derive effective experiment class: %w", err)
	}
	classes := []store.DataClass{expClass}
	if clsA, err := m.Store.EffectiveVersionClass(ctx, verA.ID); err != nil {
		return ExportedStep{}, fmt.Errorf("derive effective version A class: %w", err)
	} else {
		classes = append(classes, clsA)
	}
	if clsB, err := m.Store.EffectiveVersionClass(ctx, verB.ID); err != nil {
		return ExportedStep{}, fmt.Errorf("derive effective version B class: %w", err)
	} else {
		classes = append(classes, clsB)
	}
	for _, ec := range expCases {
		cCls, err := m.Store.EffectiveCaseClass(ctx, ec.CaseID)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("derive effective case class %s: %w", ec.CaseID, err)
		}
		classes = append(classes, cCls)
	}
	if claimID != "" {
		claimCls, err := m.Store.EffectiveClaimClass(ctx, claimID)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("derive effective claim class %s: %w", claimID, err)
		}
		classes = append(classes, claimCls)
	}
	maxClass := store.MaxClass(classes...)

	// 3. Read immutable version A (starter) and version B (answer) files plus cases in memory first.
	starterFiles, _, err := diff.ReadVersionFiles(m.Store, verA.ManifestBlob)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("read starter version A files: %w", err)
	}
	answerFiles, _, err := diff.ReadVersionFiles(m.Store, verB.ManifestBlob)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("read answer version B files: %w", err)
	}
	if len(starterFiles) == 0 || len(answerFiles) == 0 {
		return ExportedStep{}, fmt.Errorf("%w: experiment versions must contain files", ErrInvalidWorkshop)
	}
	if len(expCases) == 0 {
		return ExportedStep{}, fmt.Errorf("%w: experiment has no cases to export", ErrInvalidWorkshop)
	}

	// Build complete virtual filesystem for the exported workshop BEFORE authorizing egress so
	// egress.Gate.Prepare scans the exact exported plaintext (Row 20 + INF-15) with 0 disk writes on deny.
	outFiles := make(map[string][]byte)
	stepRel := path.Join("steps", stepID)

	for rel, data := range starterFiles {
		cleanRel, err := sanitizeRelativePath(rel)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("starter file %s: %w", rel, err)
		}
		outFiles[path.Join(stepRel, "starter", cleanRel)] = data
	}
	for rel, data := range answerFiles {
		cleanRel, err := sanitizeRelativePath(rel)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("answer file %s: %w", rel, err)
		}
		outFiles[path.Join(stepRel, "answer", cleanRel)] = data
	}

	// Export cases & graders cleanly (preserving input files under cases/inputs/<caseIdx>/...).
	caseRecords := make([]exportedCaseRecord, 0, len(expCases))
	for i, ec := range expCases {
		c, err := m.Store.GetCase(ctx, ec.CaseID)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("load case %s: %w", ec.CaseID, err)
		}
		msg, inputFiles, err := loadExportCaseContent(ctx, m.Store, c)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("load case %s content: %w", c.ID, err)
		}
		rawGraders, err := m.Store.Blobs().Get(c.GradersBlob)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("read case %s graders blob: %w", c.ID, err)
		}
		graders, err := grade.DecodeGraderSpecs(rawGraders)
		if err != nil {
			return ExportedStep{}, fmt.Errorf("decode case %s graders: %w", c.ID, err)
		}
		if len(graders) == 0 {
			return ExportedStep{}, fmt.Errorf("%w: case %s has no graders", ErrInvalidWorkshop, c.ID)
		}

		caseSlug := fmt.Sprintf("case-%02d", i+1)
		var inputRefs []exportedCaseInputRef
		inputKeys := make([]string, 0, len(inputFiles))
		for k := range inputFiles {
			inputKeys = append(inputKeys, k)
		}
		sort.Strings(inputKeys)
		for _, k := range inputKeys {
			cleanIn, err := sanitizeRelativePath(k)
			if err != nil {
				return ExportedStep{}, fmt.Errorf("case %s input %s: %w", c.ID, k, err)
			}
			relFromCases := path.Join("inputs", caseSlug, cleanIn)
			outFiles[path.Join(stepRel, "cases", relFromCases)] = inputFiles[k]
			inputRefs = append(inputRefs, exportedCaseInputRef{
				Src:  relFromCases,
				Dest: cleanIn,
			})
		}

		suiteName := strings.TrimSpace(c.Suite)
		if suiteName == "" {
			suiteName = stepID
		}
		caseRecords = append(caseRecords, exportedCaseRecord{
			ID:      caseSlug,
			Suite:   suiteName,
			Message: msg,
			Inputs:  inputRefs,
			Graders: graders,
		})
	}

	casesJSON, err := json.MarshalIndent(exportedCaseSuite{
		Suite: stepID,
		Cases: caseRecords,
	}, "", "  ")
	if err != nil {
		return ExportedStep{}, fmt.Errorf("marshal exported cases.json: %w", err)
	}
	outFiles[path.Join(stepRel, "cases", "cases.json")] = append(casesJSON, '\n')

	// Parse experiment criteria, tags, hints, allowed tools, and empirical evidence summary.
	question, passLine := parseExperimentCriteria(m.Store, exp.CriteriaBlob)
	stepTitle := strings.TrimSpace(req.StepTitle)
	if stepTitle == "" {
		if question != "" {
			stepTitle = question
		} else {
			stepTitle = "Playbook Step: " + stepID
		}
	}
	workshopName := strings.TrimSpace(req.WorkshopName)
	if workshopName == "" {
		workshopName = stepTitle
	}
	description := strings.TrimSpace(req.Description)
	if description == "" {
		description = fmt.Sprintf("Self-authored playbook step exported from shareable experiment %s.", exp.ID)
	}

	tags := req.Tags
	if len(tags) == 0 {
		tags = deriveTagsFromModel(env.Model)
	}
	for i, t := range tags {
		t = strings.TrimSpace(t)
		if err := ValidateTag(t); err != nil {
			return ExportedStep{}, err
		}
		tags[i] = t
	}

	changeUnits, _ := diff.ComputeChangeUnits(starterFiles, answerFiles)
	hints := dedupeNonEmptyStrings(req.Hints)
	if len(hints) == 0 {
		hints = deriveHintsFromChangeUnits(changeUnits)
	}

	allowedTools := parseEnvironmentTools(env.Tools)
	costCap := exp.CostCap
	if costCap <= 0 {
		costCap = 0.50
	}

	evidenceSummary := formatEvidenceSummary(exp.ID, env, verdicts, claim, len(changeUnits))
	readme := buildExportedStepReadme(stepTitle, question, passLine, env, verdicts, claim, changeUnits, evidenceSummary)
	outFiles[path.Join(stepRel, "README.md")] = []byte(readme)

	wsCfg := WorkshopConfig{
		ID:          workshopID,
		Name:        workshopName,
		Description: description,
		Level:       level,
		Tags:        tags,
		Steps: []StepConfig{
			{
				ID:              stepID,
				Title:           stepTitle,
				Path:            stepRel,
				TargetModel:     env.Model,
				AllowedTools:    allowedTools,
				Hints:           hints,
				CostCapUSD:      costCap,
				EvidenceSummary: evidenceSummary,
			},
		},
	}
	cfgYAML, err := yaml.Marshal(&wsCfg)
	if err != nil {
		return ExportedStep{}, fmt.Errorf("marshal exported config.yml: %w", err)
	}
	outFiles["config.yml"] = cfgYAML

	// 4. Authorize via egress.Gate.Prepare (Row 20: DestExportTutorial allows shareable ONLY, plus INF-15 secret scan).
	gate := m.Gate
	if gate == nil {
		gate = egress.NewGate(m.Store, nil, nil)
	}
	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "author"
	}
	payload := buildExportScanPayload(outFiles)
	prep, err := gate.Prepare(ctx, egress.Request{
		Actor:       actor,
		Target:      fmt.Sprintf("tutorial_export:%s/%s", workshopID, stepID),
		Destination: string(egress.DestExportTutorial),
		DestKind:    egress.DestExportTutorial,
		Purpose:     egress.PurposeExport,
		DataClass:   maxClass,
		ContentType: "application/octet-stream",
	}, payload)
	if err != nil {
		// Row 20 denies redacted/local-only with egress.ErrShareableOnlyRequired + audit row; ZERO files written!
		return ExportedStep{}, err
	}

	// 5. Write all files strictly through osx.ContainPath (N-12).
	if err := os.MkdirAll(absOutDir, 0o700); err != nil {
		return ExportedStep{}, fmt.Errorf("create outDir: %w", err)
	}

	sortedPaths := make([]string, 0, len(outFiles))
	for p := range outFiles {
		sortedPaths = append(sortedPaths, p)
	}
	sort.Strings(sortedPaths)

	for _, rel := range sortedPaths {
		target, err := osx.ContainPath(absOutDir, filepath.FromSlash(rel))
		if err != nil {
			return ExportedStep{}, err
		}
		if err := osx.WriteFileAtomic0600(target, outFiles[rel]); err != nil {
			return ExportedStep{}, fmt.Errorf("write exported file %s: %w", rel, err)
		}
	}

	return ExportedStep{
		WorkshopID:      workshopID,
		StepID:          stepID,
		OutDir:          absOutDir,
		DataClass:       maxClass,
		AuditID:         prep.AuditID,
		ExperimentID:    exp.ID,
		ClaimID:         claimID,
		StarterVersion:  verA.ID,
		AnswerVersion:   verB.ID,
		FilesWritten:    sortedPaths,
		EvidenceSummary: evidenceSummary,
	}, nil
}

// --- Export Helpers ---

func loadExportCaseContent(ctx context.Context, st *store.Store, c store.Case) (string, map[string][]byte, error) {
	var msg string
	inputsManifest := c.InputsManifest

	if c.MessageBlob != "" {
		raw, err := st.Blobs().Get(c.MessageBlob)
		if err != nil {
			return "", nil, fmt.Errorf("read message blob: %w", err)
		}
		msg = string(raw)
	} else if c.ScenarioID != "" {
		sc, err := st.GetScenario(ctx, c.ScenarioID)
		if err != nil {
			return "", nil, fmt.Errorf("load scenario %s: %w", c.ScenarioID, err)
		}
		rawTurns, err := st.Blobs().Get(sc.TurnsBlob)
		if err != nil {
			return "", nil, fmt.Errorf("read scenario turns blob: %w", err)
		}
		msg = extractScenarioMessage(rawTurns)
		if inputsManifest == "" {
			inputsManifest = sc.InputsManifest
		}
	}

	if strings.TrimSpace(msg) == "" {
		return "", nil, fmt.Errorf("%w: case %s has empty message", ErrInvalidWorkshop, c.ID)
	}

	var inputs map[string][]byte
	if inputsManifest != "" {
		loaded, err := grade.LoadCaseInputs(st, inputsManifest)
		if err != nil {
			return "", nil, fmt.Errorf("load case inputs: %w", err)
		}
		inputs = loaded
	}
	return msg, inputs, nil
}

func extractScenarioMessage(raw []byte) string {
	var turnObjs []struct {
		UserMessage string `json:"userMessage"`
	}
	if err := json.Unmarshal(raw, &turnObjs); err == nil && len(turnObjs) > 0 {
		parts := make([]string, 0, len(turnObjs))
		for _, t := range turnObjs {
			if s := strings.TrimSpace(t.UserMessage); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	var plain []string
	if err := json.Unmarshal(raw, &plain); err == nil && len(plain) > 0 {
		return strings.Join(plain, "\n")
	}
	return strings.TrimSpace(string(raw))
}

func parseExperimentCriteria(st *store.Store, criteriaBlob string) (question, passLine string) {
	if criteriaBlob == "" {
		return "", ""
	}
	raw, err := st.Blobs().Get(criteriaBlob)
	if err != nil {
		return "", ""
	}
	// Form 1: engine.criteriaDocument wrapper { "criteria": { "question": "...", "passLine": "..." } }
	var doc struct {
		Criteria struct {
			Question string `json:"question"`
			PassLine string `json:"passLine"`
		} `json:"criteria"`
		Question string `json:"question"`
		PassLine string `json:"passLine"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", ""
	}
	q := strings.TrimSpace(firstNonEmpty(doc.Criteria.Question, doc.Question))
	p := strings.TrimSpace(firstNonEmpty(doc.Criteria.PassLine, doc.PassLine))
	return q, p
}

func parseEnvironmentTools(toolsJSON string) []string {
	trimmed := strings.TrimSpace(toolsJSON)
	if trimmed == "" || trimmed == "[]" || trimmed == "null" {
		return nil
	}
	var tools []string
	if err := json.Unmarshal([]byte(trimmed), &tools); err != nil {
		return nil
	}
	return dedupeNonEmptyStrings(tools)
}

func deriveTagsFromModel(model string) []string {
	tags := []string{"common"}
	m := strings.TrimSpace(model)
	if m == "" {
		return tags
	}
	vendor := inferVendorFromModel(m)
	if vendor != "" {
		tags = append(tags, "vendor/"+vendor)
	}
	if reTagSegment.MatchString(m) {
		tags = append(tags, "model/"+m)
	}
	return tags
}

func inferVendorFromModel(model string) string {
	lower := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(lower, "claude"), strings.Contains(lower, "anthropic"):
		return "anthropic"
	case strings.HasPrefix(lower, "gpt"), strings.HasPrefix(lower, "o1"), strings.HasPrefix(lower, "o3"),
		strings.HasPrefix(lower, "o4"), strings.Contains(lower, "codex"), strings.Contains(lower, "openai"):
		return "openai"
	case strings.HasPrefix(lower, "gemini"), strings.Contains(lower, "antigravity"), strings.HasPrefix(lower, "agy"):
		return "google"
	case strings.HasPrefix(lower, "llama"), strings.HasPrefix(lower, "qwen"), strings.HasPrefix(lower, "mistral"),
		strings.HasPrefix(lower, "deepseek"), strings.Contains(lower, "ollama"):
		return "local"
	default:
		return "generic"
	}
}

func deriveHintsFromChangeUnits(units []diff.ChangeUnitResult) []string {
	if len(units) == 0 {
		return []string{"Compare the starter prompt against the grading criteria and tighten ambiguous wording."}
	}
	var hints []string
	seen := make(map[string]struct{})
	for _, u := range units {
		h := fmt.Sprintf("Inspect %s (%s:%s change at %s).", u.File, u.Kind, u.Scope, firstNonEmpty(u.BRange, u.ARange, "prompt"))
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		hints = append(hints, h)
		if len(hints) >= 3 {
			break
		}
	}
	return hints
}

func formatEvidenceSummary(
	expID string,
	env store.Environment,
	verdicts []store.Verdict,
	claim *store.ClaimWithStatus,
	changeUnitCount int,
) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("Experiment %s (%s / %s)", expID, env.Model, env.Mode))

	var caseVerdicts []string
	for _, v := range verdicts {
		if v.GraderID != "" {
			continue
		}
		caseVerdicts = append(caseVerdicts, fmt.Sprintf("%s (A %d/%d vs B %d/%d, p=%.3f, env_fail=%d)",
			v.Result, v.KA, v.NA, v.KB, v.NB, v.FisherP, v.EnvFailures))
	}
	if len(caseVerdicts) > 0 {
		parts = append(parts, "Verdicts: "+strings.Join(caseVerdicts, "; "))
	}
	if claim != nil {
		parts = append(parts, fmt.Sprintf("Claim [%s]: %s", claim.Status, claim.Claim.Text))
	}
	if changeUnitCount > 0 {
		parts = append(parts, fmt.Sprintf("Prompt diff: %d change unit(s)", changeUnitCount))
	}
	return strings.Join(parts, " | ")
}

func buildExportedStepReadme(
	title, question, passLine string,
	env store.Environment,
	verdicts []store.Verdict,
	claim *store.ClaimWithStatus,
	changeUnits []diff.ChangeUnitResult,
	evidenceSummary string,
) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	if question != "" {
		fmt.Fprintf(&b, "## Objective\n\n%s\n\n", question)
	}
	if passLine != "" {
		fmt.Fprintf(&b, "**Pass criteria:** %s\n\n", passLine)
	}
	if env.Model != "" {
		fmt.Fprintf(&b, "**Target model:** `%s` (`%s`, `%s`)\n\n", env.Model, env.Runner, env.Mode)
	}
	b.WriteString("## Instructions\n\n")
	b.WriteString("Edit the files under `starter/` so all grading cases pass in an isolated tutorial run, then compare your solution against `answer/`.\n\n")

	b.WriteString("## Empirical Evidence\n\n")
	fmt.Fprintf(&b, "%s\n\n", evidenceSummary)

	if len(verdicts) > 0 {
		b.WriteString("| Case | Grader | Arm A | Arm B | Env Failures | Verdict | Fisher p |\n")
		b.WriteString("|---|---|---:|---:|---:|---|---:|\n")
		for _, v := range verdicts {
			graderLabel := v.GraderID
			if graderLabel == "" {
				graderLabel = "(case)"
			}
			shortCase := v.CaseID
			if len(shortCase) > 12 {
				shortCase = shortCase[:12]
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %d/%d | %d/%d | %d | %s | %.4f |\n",
				shortCase, graderLabel, v.KA, v.NA, v.KB, v.NB, v.EnvFailures, v.Result, v.FisherP)
		}
		b.WriteString("\n")
	}

	if claim != nil {
		b.WriteString("### Verified Claim\n\n")
		fmt.Fprintf(&b, "- **Status:** `%s`\n", claim.Status)
		fmt.Fprintf(&b, "- **Claim:** %s\n", claim.Claim.Text)
		if claim.FollowupExperimentID != "" {
			fmt.Fprintf(&b, "- **Follow-up Experiment:** `%s`\n", claim.FollowupExperimentID)
		}
		b.WriteString("\n")
	}

	if len(changeUnits) > 0 {
		b.WriteString("### Key Change Units (Starter -> Verified Answer)\n\n")
		for _, u := range changeUnits {
			fmt.Fprintf(&b, "- `%s` (`%s`/`%s` in `%s`)\n", u.Kind, u.Scope, u.BlockKind, u.File)
		}
		b.WriteString("\n")
	}

	return b.String()
}

func buildExportScanPayload(files map[string][]byte) []byte {
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	for _, k := range keys {
		buf.WriteString("--- ")
		buf.WriteString(k)
		buf.WriteString(" ---\n")
		buf.Write(files[k])
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

package analyse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// Canonical claim lifecycle statuses matching SQLite/Postgres CHECK constraints (F-22, D-18).
	ClaimStatusHypothesis = "hypothesis"
	ClaimStatusVerified   = "verified"
	ClaimStatusRefuted    = "refuted"

	// Canonical version_floor source kinds matching 001_initial.sql CHECK constraints (D-10f, F-23).
	SourceKindClaim      = "claim"
	SourceKindReview     = "review"
	SourceKindAnalysis   = "analysis"
	SourceKindSuggestion = "suggestion"
)

var (
	// ErrInvalidClaimLinkRule indicates an invalid ClaimLinkRule or missing claim/experiment ID.
	ErrInvalidClaimLinkRule = errors.New("invalid claim link rule")
	// ErrInvalidSuggestionRequest indicates missing or malformed CreateSuggestionVersion inputs.
	ErrInvalidSuggestionRequest = errors.New("invalid suggestion request")
	// ErrAuthorApprovalRequired enforces F-23 / F-33: candidate suggestions are NEVER auto-adopted.
	ErrAuthorApprovalRequired = errors.New("explicit author approval required before persisting suggestion version (F-23)")
	// ErrSecurityScanFlagged enforces N-11 / RT-07: high-severity static scan findings block persistence unless explicitly acknowledged.
	ErrSecurityScanFlagged = errors.New("candidate suggestion flagged by static security scanner (N-11, RT-07)")
	// ErrInvalidTextEdit indicates an invalid edit path, negative/inverted range, or overlapping edits.
	ErrInvalidTextEdit = errors.New("invalid candidate text edit")
)

// ClaimLinkRule defines the deterministic rule set at link time that transitions a claim's
// append-only lifecycle status based on a follow-up experiment's verdicts (F-22, D-18).
type ClaimLinkRule struct {
	ExpectedWinner   string   `json:"expectedWinner"`             // "B" (default) | "A"
	RequireAdoption  *bool    `json:"requireAdoption,omitempty"`  // default true (9-4 adoption line)
	RequireStrictWin *bool    `json:"requireStrictWin,omitempty"` // default true (all-ties alone do not verify)
	TargetCaseIDs    []string `json:"targetCaseIds,omitempty"`    // optional override; defaults to experiment_case is_target=1
	ExpectedVerdict  string   `json:"expectedVerdict,omitempty"`  // optional shorthand ("B wins" | "A wins")
	Notes            string   `json:"notes,omitempty"`
}

type experimentOutcome struct {
	HasCaseVerdicts bool `json:"hasCaseVerdicts"`
	AdoptionAllowed bool `json:"adoptionAllowed"`
	HasStrictWin    bool `json:"hasStrictWin"`
	OppositeWon     bool `json:"oppositeWon"`
	GraderRegressed bool `json:"graderRegressed"`
	AllTiesOnly     bool `json:"allTiesOnly"`
}

type persistedClaimRuleBlob struct {
	Rule    ClaimLinkRule     `json:"rule"`
	Outcome experimentOutcome `json:"outcome"`
}

// LinkClaimFollowup evaluates followupExpID's verdicts against rule and appends an immutable
// store.ClaimEvent transitioning claimID to "verified", "refuted", or "hypothesis" (F-22, D-18).
//
// Zero SQL UPDATEs are performed: current claim status and D-10f effective class derive from
// the append-only claim_event log.
func LinkClaimFollowup(
	ctx context.Context,
	st *store.Store,
	claimID, followupExpID string,
	rule ClaimLinkRule,
) (store.ClaimEvent, error) {
	if st == nil {
		return store.ClaimEvent{}, fmt.Errorf("%w: store is nil", ErrInvalidClaimLinkRule)
	}
	claimID = strings.TrimSpace(claimID)
	followupExpID = strings.TrimSpace(followupExpID)
	if claimID == "" {
		return store.ClaimEvent{}, fmt.Errorf("%w: claimId is required", ErrInvalidClaimLinkRule)
	}
	if followupExpID == "" {
		return store.ClaimEvent{}, fmt.Errorf("%w: followupExperimentId is required", ErrInvalidClaimLinkRule)
	}

	// Normalize ExpectedWinner (default "B").
	winner := strings.ToUpper(strings.TrimSpace(rule.ExpectedWinner))
	if winner == "" {
		switch strings.TrimSpace(rule.ExpectedVerdict) {
		case grade.VerdictAWins:
			winner = "A"
		case "", grade.VerdictBWins:
			winner = "B"
		default:
			return store.ClaimEvent{}, fmt.Errorf("%w: unsupported expectedVerdict %q", ErrInvalidClaimLinkRule, rule.ExpectedVerdict)
		}
	}
	if winner != "A" && winner != "B" {
		return store.ClaimEvent{}, fmt.Errorf("%w: expectedWinner must be \"A\" or \"B\" (got %q)", ErrInvalidClaimLinkRule, rule.ExpectedWinner)
	}
	rule.ExpectedWinner = winner

	// Verify claim and follow-up experiment exist.
	if _, err := st.GetClaim(ctx, claimID); err != nil {
		return store.ClaimEvent{}, fmt.Errorf("load claim %s: %w", claimID, err)
	}
	_, _, expCases, err := st.GetExperiment(ctx, followupExpID)
	if err != nil {
		return store.ClaimEvent{}, fmt.Errorf("load follow-up experiment %s: %w", followupExpID, err)
	}

	expRuns, err := st.ListExperimentRuns(ctx, followupExpID)
	if err != nil {
		return store.ClaimEvent{}, fmt.Errorf("list follow-up experiment runs: %w", err)
	}
	verdicts, err := loadOrComputeVerdicts(ctx, st, followupExpID, expCases, expRuns)
	if err != nil {
		return store.ClaimEvent{}, fmt.Errorf("load follow-up verdicts: %w", err)
	}

	targetCaseIDs := make(map[string]bool)
	if len(rule.TargetCaseIDs) > 0 {
		for _, cid := range rule.TargetCaseIDs {
			if t := strings.TrimSpace(cid); t != "" {
				targetCaseIDs[t] = true
			}
		}
	} else {
		for _, ec := range expCases {
			if ec.IsTarget {
				targetCaseIDs[ec.CaseID] = true
			}
		}
	}

	outcome := evaluateExperimentOutcome(verdicts, targetCaseIDs, winner)

	requireAdoption := true
	if rule.RequireAdoption != nil {
		requireAdoption = *rule.RequireAdoption
	}
	requireStrictWin := true
	if rule.RequireStrictWin != nil {
		requireStrictWin = *rule.RequireStrictWin
	}

	nextStatus := ClaimStatusHypothesis
	switch {
	case outcome.OppositeWon || outcome.GraderRegressed:
		nextStatus = ClaimStatusRefuted
	case outcome.HasCaseVerdicts &&
		(!requireAdoption || outcome.AdoptionAllowed) &&
		(!requireStrictWin || outcome.HasStrictWin):
		nextStatus = ClaimStatusVerified
	default:
		nextStatus = ClaimStatusHypothesis
	}

	ruleBytes, err := json.Marshal(persistedClaimRuleBlob{
		Rule:    rule,
		Outcome: outcome,
	})
	if err != nil {
		return store.ClaimEvent{}, fmt.Errorf("marshal claim link rule: %w", err)
	}
	ruleBlob, _, err := st.Blobs().Put(ruleBytes)
	if err != nil {
		return store.ClaimEvent{}, fmt.Errorf("store claim rule blob: %w", err)
	}

	return st.AppendClaimEvent(ctx, store.ClaimEvent{
		ClaimID:              claimID,
		Status:               nextStatus,
		FollowupExperimentID: followupExpID,
		RuleBlob:             ruleBlob,
	})
}

// evaluateExperimentOutcome evaluates 9-4 adoption rules and strict win / regression flags
// symmetrically for supportedArm ("B" or "A").
func evaluateExperimentOutcome(verdicts []store.Verdict, targetCaseIDs map[string]bool, supportedArm string) experimentOutcome {
	winLabel := grade.VerdictBWins
	loseLabel := grade.VerdictAWins
	if strings.EqualFold(strings.TrimSpace(supportedArm), "A") {
		winLabel = grade.VerdictAWins
		loseLabel = grade.VerdictBWins
	}

	caseVerdicts := make(map[string]store.Verdict)
	anyOppositeCase := false
	anyGraderRegressed := false
	hasStrictWin := false
	allFullPassTies := true

	for _, v := range verdicts {
		if v.GraderID == "" {
			caseVerdicts[v.CaseID] = v
			if v.Result == loseLabel {
				anyOppositeCase = true
			}
			if v.Result == winLabel {
				hasStrictWin = true
				allFullPassTies = false
			} else if !isFullPassTie(v) {
				allFullPassTies = false
			}
		} else if v.Result == loseLabel {
			anyGraderRegressed = true
		}
	}

	if len(caseVerdicts) == 0 {
		return experimentOutcome{}
	}

	adoptionAllowed := false
	if !anyOppositeCase && !anyGraderRegressed {
		var requiredTargets []string
		for cid, isTarget := range targetCaseIDs {
			if isTarget {
				requiredTargets = append(requiredTargets, cid)
			}
		}
		if len(requiredTargets) == 0 {
			adoptionAllowed = true
			for _, cv := range caseVerdicts {
				if cv.Result != winLabel && !isFullPassTie(cv) {
					adoptionAllowed = false
					break
				}
			}
		} else {
			adoptionAllowed = true
			for _, cid := range requiredTargets {
				cv, ok := caseVerdicts[cid]
				if !ok || (cv.Result != winLabel && !isFullPassTie(cv)) {
					adoptionAllowed = false
					break
				}
			}
		}
	}

	return experimentOutcome{
		HasCaseVerdicts: true,
		AdoptionAllowed: adoptionAllowed,
		HasStrictWin:    hasStrictWin,
		OppositeWon:     anyOppositeCase,
		GraderRegressed: anyGraderRegressed,
		AllTiesOnly:     allFullPassTies && !hasStrictWin,
	}
}

func isFullPassTie(v store.Verdict) bool {
	return v.Result == grade.VerdictTie && v.NA > 0 && v.NB > 0 && v.KA == v.NA && v.KB == v.NB
}

// --- Candidate Suggestion Versions with D-10f version_floor & N-11 Static Security Scan (F-23, RT-07) ---

// SuggestionRequest configures creating (or previewing) a candidate prompt_version derived
// from an analysis claim, review finding, analysis, or parent suggestion (F-23, D-10f, N-11).
type SuggestionRequest struct {
	ProjectID       string             `json:"projectId"`
	ParentVersionID string             `json:"parentVersionId"` // parent version (typically version B)
	SourceKind      string             `json:"sourceKind"`      // claim | review | analysis | suggestion
	SourceID        string             `json:"sourceId"`
	Label           string             `json:"label,omitempty"`
	OriginKind      string             `json:"originKind,omitempty"` // defaults to "suggestion" (may also be "fix")
	Edits           []plugins.TextEdit `json:"edits"`

	// Explicit safety controls (F-23, F-33, N-11, RT-07):
	DryRun                bool `json:"dryRun,omitempty"`                // preview diff + security scan with ZERO writes
	AuthorApproved        bool `json:"authorApproved,omitempty"`        // MUST be true to persist (refuses auto-adoption!)
	AllowFlaggedHighRisk  bool `json:"allowFlaggedHighRisk,omitempty"`  // explicit override required if static scan flags high severity
	ConfirmClassElevation bool `json:"confirmClassElevation,omitempty"` // passed to diff.ImportInlineFiles (D-10f)
}

// SuggestionVersionResult returns either a zero-write preview (DryRun / refused) or the newly
// persisted immutable prompt_version carrying its D-10f version_floor.
type SuggestionVersionResult struct {
	Version          *store.PromptVersion         `json:"version,omitempty"`
	ImportReport     *diff.ImportReport           `json:"importReport,omitempty"`
	ParentVersionID  string                       `json:"parentVersionId"`
	PreviewFiles     map[string][]byte            `json:"previewFiles,omitempty"`
	FileDiffs        []diff.FileDiff              `json:"fileDiffs,omitempty"`
	SecurityFindings []plugins.FixSecurityFinding `json:"securityFindings"`
	Flagged          bool                         `json:"flagged"`
	SourceDataClass  store.DataClass              `json:"sourceDataClass"`
	EffectiveClass   store.DataClass              `json:"effectiveClass"`
	VersionFloorSet  bool                         `json:"versionFloorSet"`
	DryRun           bool                         `json:"dryRun"`
}

// CreateSuggestionVersion applies AI/plugin-suggested text edits onto a copy of ParentVersionID
// without ever mutating the original prompt version (F-23, F-33, D-10f, N-11, RT-07).
//
// Invariants enforced:
//  1. Statically scans every edit via plugins.ScanCandidateFixes (N-11, RT-07).
//  2. Refuses auto-adoption: returns preview + ErrAuthorApprovalRequired unless AuthorApproved == true
//     (or returns preview with nil error when DryRun == true).
//  3. Blocks high-severity security findings with ErrSecurityScanFlagged unless AllowFlaggedHighRisk == true.
//  4. Creates an immutable new prompt_version via diff.ImportInlineFiles(originKind="suggestion", originID=SourceID).
//  5. Derives sourceDataClass dynamically from st.EffectiveClaimClass / st.EffectiveReviewClass /
//     st.EffectiveAnalysisClass / st.EffectiveVersionClass and appends version_floor (D-10f) so a
//     local-only or redacted source can NEVER launder a suggestion into shareable.
func CreateSuggestionVersion(
	ctx context.Context,
	st *store.Store,
	req SuggestionRequest,
) (SuggestionVersionResult, error) {
	if st == nil {
		return SuggestionVersionResult{}, fmt.Errorf("%w: store is nil", ErrInvalidSuggestionRequest)
	}
	req.ProjectID = strings.TrimSpace(req.ProjectID)
	req.ParentVersionID = strings.TrimSpace(req.ParentVersionID)
	req.SourceKind = strings.TrimSpace(req.SourceKind)
	req.SourceID = strings.TrimSpace(req.SourceID)
	req.Label = strings.TrimSpace(req.Label)
	req.OriginKind = strings.TrimSpace(req.OriginKind)
	if req.OriginKind == "" {
		req.OriginKind = diff.OriginSuggestion
	}

	if req.ProjectID == "" {
		return SuggestionVersionResult{}, fmt.Errorf("%w: projectId is required", ErrInvalidSuggestionRequest)
	}
	if req.ParentVersionID == "" {
		return SuggestionVersionResult{}, fmt.Errorf("%w: parentVersionId is required", ErrInvalidSuggestionRequest)
	}
	if req.SourceID == "" {
		return SuggestionVersionResult{}, fmt.Errorf("%w: sourceId is required", ErrInvalidSuggestionRequest)
	}
	if len(req.Edits) == 0 {
		return SuggestionVersionResult{}, fmt.Errorf("%w: at least one text edit is required", ErrInvalidSuggestionRequest)
	}
	if req.OriginKind != diff.OriginSuggestion && req.OriginKind != diff.OriginFix {
		return SuggestionVersionResult{}, fmt.Errorf("%w: originKind must be %q or %q", ErrInvalidSuggestionRequest, diff.OriginSuggestion, diff.OriginFix)
	}

	proj, err := st.GetProject(ctx, req.ProjectID)
	if err != nil {
		return SuggestionVersionResult{}, fmt.Errorf("load target project %s: %w", req.ProjectID, err)
	}

	// Step 1: Derive D-10f source data class fail-closed BEFORE any writes.
	sourceDataClass, err := deriveSuggestionSourceClass(ctx, st, req.SourceKind, req.SourceID)
	if err != nil {
		return SuggestionVersionResult{}, err
	}

	// Step 2: Read immutable parent version files (original version is NEVER mutated).
	parentPV, err := st.GetPromptVersion(ctx, req.ParentVersionID)
	if err != nil {
		return SuggestionVersionResult{}, fmt.Errorf("load parent version %s: %w", req.ParentVersionID, err)
	}
	parentFiles, _, err := diff.ReadVersionFiles(st, parentPV.ManifestBlob)
	if err != nil {
		return SuggestionVersionResult{}, fmt.Errorf("read parent version files: %w", err)
	}

	// Step 3: Run static security scan on ALL edits (N-11, RT-07).
	secFindings := plugins.ScanCandidateFixes(req.Edits)
	if secFindings == nil {
		secFindings = []plugins.FixSecurityFinding{}
	}
	flagged := len(secFindings) > 0

	// Step 4: Apply edits onto a deep copy of parentFiles and build Candidate Diff preview.
	updatedFiles, err := applyTextEdits(parentFiles, req.Edits)
	if err != nil {
		return SuggestionVersionResult{
			ParentVersionID:  req.ParentVersionID,
			SecurityFindings: secFindings,
			Flagged:          flagged,
			SourceDataClass:  sourceDataClass,
			EffectiveClass:   store.MaxClass(proj.DataClass, sourceDataClass),
			DryRun:           req.DryRun,
		}, err
	}
	fileDiffs := buildCandidateFileDiffs(parentFiles, updatedFiles)
	previewClass := store.MaxClass(proj.DataClass, sourceDataClass)

	result := SuggestionVersionResult{
		ParentVersionID:  req.ParentVersionID,
		PreviewFiles:     updatedFiles,
		FileDiffs:        fileDiffs,
		SecurityFindings: secFindings,
		Flagged:          flagged,
		SourceDataClass:  sourceDataClass,
		EffectiveClass:   previewClass,
		VersionFloorSet:  false,
		DryRun:           req.DryRun,
	}

	// Step 5: Enforce preview-only / explicit author approval / high-risk scan gates (F-23, N-11, RT-07).
	if req.DryRun {
		return result, nil
	}
	if !req.AuthorApproved {
		return result, ErrAuthorApprovalRequired
	}
	if hasHighSeveritySecurityFinding(secFindings) && !req.AllowFlaggedHighRisk {
		return result, fmt.Errorf("%w: %d high-severity finding(s) detected", ErrSecurityScanFlagged, countHighSeverityFindings(secFindings))
	}

	// Step 6: Persist immutable new prompt_version + project_prompt + version_lineage(originKind, sourceID).
	label := req.Label
	if label == "" {
		label = fmt.Sprintf("suggestion from %s %s", req.SourceKind, req.SourceID)
	}
	report, err := diff.ImportInlineFiles(
		ctx,
		st,
		req.ProjectID,
		parentPV.Kind,
		updatedFiles,
		req.ParentVersionID,
		label,
		req.OriginKind,
		req.SourceID,
		req.ConfirmClassElevation,
	)
	if err != nil {
		result.ImportReport = &report
		return result, err
	}

	// Step 7: Append D-10f version_floor carrying sourceDataClass so local-only/redacted findings
	// can NEVER be laundered into shareable versions!
	if err := st.AddVersionFloor(ctx, report.VersionID, req.SourceKind, req.SourceID, sourceDataClass); err != nil {
		return result, fmt.Errorf("add version_floor (%s, %s, %s): %w", req.SourceKind, req.SourceID, sourceDataClass, err)
	}

	newPV, err := st.GetPromptVersion(ctx, report.VersionID)
	if err != nil {
		return result, fmt.Errorf("reload new suggestion version %s: %w", report.VersionID, err)
	}
	effClass, err := st.EffectiveVersionClass(ctx, report.VersionID)
	if err != nil {
		return result, fmt.Errorf("derive effective class for suggestion version %s: %w", report.VersionID, err)
	}

	result.Version = &newPV
	result.ImportReport = &report
	result.EffectiveClass = effClass
	result.VersionFloorSet = true
	return result, nil
}

func deriveSuggestionSourceClass(ctx context.Context, st *store.Store, sourceKind, sourceID string) (store.DataClass, error) {
	switch sourceKind {
	case SourceKindClaim:
		cls, err := st.EffectiveClaimClass(ctx, sourceID)
		if err != nil {
			return store.ClassLocalOnly, fmt.Errorf("derive claim source class (%s): %w", sourceID, err)
		}
		return cls, nil
	case SourceKindReview:
		cls, err := st.EffectiveReviewClass(ctx, sourceID)
		if err != nil {
			return store.ClassLocalOnly, fmt.Errorf("derive review source class (%s): %w", sourceID, err)
		}
		return cls, nil
	case SourceKindAnalysis:
		cls, err := st.EffectiveAnalysisClass(ctx, sourceID)
		if err != nil {
			return store.ClassLocalOnly, fmt.Errorf("derive analysis source class (%s): %w", sourceID, err)
		}
		return cls, nil
	case SourceKindSuggestion:
		cls, err := st.EffectiveVersionClass(ctx, sourceID)
		if err != nil {
			return store.ClassLocalOnly, fmt.Errorf("derive parent suggestion source class (%s): %w", sourceID, err)
		}
		return cls, nil
	default:
		return store.ClassLocalOnly, fmt.Errorf("%w: unsupported sourceKind %q (expected claim, review, analysis, or suggestion)", ErrInvalidSuggestionRequest, sourceKind)
	}
}

func hasHighSeveritySecurityFinding(findings []plugins.FixSecurityFinding) bool {
	return countHighSeverityFindings(findings) > 0
}

func countHighSeverityFindings(findings []plugins.FixSecurityFinding) int {
	n := 0
	for _, f := range findings {
		if strings.EqualFold(f.Severity, "high") {
			n++
		}
	}
	return n
}

func sanitizeEditPath(raw string) (string, error) {
	p := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if p == "" {
		return "", fmt.Errorf("%w: empty edit file path", ErrInvalidTextEdit)
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\x00") {
		return "", fmt.Errorf("%w: absolute or invalid path %q", ErrInvalidTextEdit, raw)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: path traversal rejected in %q", ErrInvalidTextEdit, raw)
		}
		if strings.EqualFold(seg, "private") {
			return "", fmt.Errorf("%w: private/ path refused in %q", ErrInvalidTextEdit, raw)
		}
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: invalid normalized path %q", ErrInvalidTextEdit, raw)
	}
	return cleaned, nil
}

// applyTextEdits applies LSP TextEdits onto a deep copy of origFiles without mutating origFiles.
func applyTextEdits(origFiles map[string][]byte, edits []plugins.TextEdit) (map[string][]byte, error) {
	updated := make(map[string][]byte, len(origFiles))
	for k, v := range origFiles {
		cp := make([]byte, len(v))
		copy(cp, v)
		updated[k] = cp
	}

	byFile := make(map[string][]plugins.TextEdit)
	for _, ed := range edits {
		normPath, err := sanitizeEditPath(ed.File)
		if err != nil {
			return nil, err
		}
		if ed.Range.Start.Line < 0 || ed.Range.Start.Character < 0 || ed.Range.End.Line < 0 || ed.Range.End.Character < 0 {
			return nil, fmt.Errorf("%w: negative LSP position in %s", ErrInvalidTextEdit, normPath)
		}
		if compareLSPPos(ed.Range.End, ed.Range.Start) < 0 {
			return nil, fmt.Errorf("%w: end position precedes start position in %s", ErrInvalidTextEdit, normPath)
		}
		ed.File = normPath
		byFile[normPath] = append(byFile[normPath], ed)
	}

	fileKeys := make([]string, 0, len(byFile))
	for k := range byFile {
		fileKeys = append(fileKeys, k)
	}
	sort.Strings(fileKeys)

	for _, filePath := range fileKeys {
		curText := string(updated[filePath])
		nextText, err := applyFileTextEdits(curText, byFile[filePath])
		if err != nil {
			return nil, fmt.Errorf("apply edits to %s: %w", filePath, err)
		}
		updated[filePath] = []byte(nextText)
	}

	return updated, nil
}

type resolvedEdit struct {
	start int
	end   int
	text  string
}

func applyFileTextEdits(content string, edits []plugins.TextEdit) (string, error) {
	lineStarts := computeLineStarts(content)
	resolved := make([]resolvedEdit, 0, len(edits))
	for _, ed := range edits {
		startOff := lspPosToByteOffset(content, lineStarts, ed.Range.Start)
		endOff := lspPosToByteOffset(content, lineStarts, ed.Range.End)
		if endOff < startOff {
			return "", fmt.Errorf("%w: resolved end offset %d < start offset %d", ErrInvalidTextEdit, endOff, startOff)
		}
		resolved = append(resolved, resolvedEdit{
			start: startOff,
			end:   endOff,
			text:  ed.NewText,
		})
	}

	// Sort ascending to verify zero overlapping spans before applying in reverse order.
	sort.Slice(resolved, func(i, j int) bool {
		if resolved[i].start != resolved[j].start {
			return resolved[i].start < resolved[j].start
		}
		return resolved[i].end < resolved[j].end
	})
	for i := 1; i < len(resolved); i++ {
		if resolved[i].start < resolved[i-1].end {
			return "", fmt.Errorf("%w: overlapping edits at byte offset %d", ErrInvalidTextEdit, resolved[i].start)
		}
	}

	// Apply in reverse order so earlier byte offsets remain exact.
	out := content
	for i := len(resolved) - 1; i >= 0; i-- {
		re := resolved[i]
		out = out[:re.start] + re.text + out[re.end:]
	}
	return out, nil
}

func computeLineStarts(s string) []int {
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func lspPosToByteOffset(content string, lineStarts []int, pos plugins.LSPPosition) int {
	if pos.Line >= len(lineStarts) {
		return len(content)
	}
	lineStart := lineStarts[pos.Line]
	lineEnd := len(content)
	if pos.Line+1 < len(lineStarts) {
		lineEnd = lineStarts[pos.Line+1] - 1 // exclude '\n'
	}
	if lineEnd > lineStart && content[lineEnd-1] == '\r' {
		lineEnd-- // exclude '\r' in CRLF
	}

	if pos.Character == 0 {
		return lineStart
	}
	units := 0
	offset := lineStart
	for offset < lineEnd {
		if units >= pos.Character {
			return offset
		}
		r, size := utf8.DecodeRuneInString(content[offset:lineEnd])
		if r == utf8.RuneError && size == 1 {
			units++
			offset++
			continue
		}
		r1, r2 := utf16.EncodeRune(r)
		if r1 != '\uFFFD' || r2 != '\uFFFD' {
			units += 2
		} else {
			units++
		}
		offset += size
	}
	return lineEnd
}

func compareLSPPos(a, b plugins.LSPPosition) int {
	if a.Line != b.Line {
		if a.Line < b.Line {
			return -1
		}
		return 1
	}
	if a.Character != b.Character {
		if a.Character < b.Character {
			return -1
		}
		return 1
	}
	return 0
}

func buildCandidateFileDiffs(origFiles, updatedFiles map[string][]byte) []diff.FileDiff {
	seen := make(map[string]struct{}, len(origFiles)+len(updatedFiles))
	paths := make([]string, 0, len(origFiles)+len(updatedFiles))
	for p := range origFiles {
		seen[p] = struct{}{}
		paths = append(paths, p)
	}
	for p := range updatedFiles {
		if _, ok := seen[p]; !ok {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)

	diffs := make([]diff.FileDiff, 0, len(paths))
	for _, p := range paths {
		aBytes, hasA := origFiles[p]
		bBytes, hasB := updatedFiles[p]
		if hasA && hasB && bytes.Equal(aBytes, bBytes) {
			continue
		}
		var aHash, bHash string
		if hasA {
			aHash = store.HashBytes(aBytes)
		}
		if hasB {
			bHash = store.HashBytes(bBytes)
		}
		diffs = append(diffs, diff.ComputeFileDiff(p, aHash, bHash, aBytes, bBytes))
	}
	return diffs
}

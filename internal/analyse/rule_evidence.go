package analyse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// Host-computed lint rule evidence levels (F-34, Q-04, ADR-002, api/schema/contract.json).
	// Plugins can NEVER self-promote above EvidenceLevelGuideOnly; the host computes higher levels.
	EvidenceLevelGuideOnly     = "guide-only"
	EvidenceLevelOneExperiment = "one-experiment"
	EvidenceLevelReproduced    = "reproduced"

	// Canonical append-only rule_evidence directions matching 002_rule_evidence.sql CHECK constraints.
	EvidenceDirectionSupports    = "supports"
	EvidenceDirectionContradicts = "contradicts"
	EvidenceDirectionWithdrawn   = "withdrawn"
)

var (
	// ErrInvalidRuleEvidence indicates missing or invalid LinkRuleEvidence / ComputeRuleEvidenceLevel arguments.
	ErrInvalidRuleEvidence = errors.New("invalid rule evidence request")
)

// LinkRuleEvidenceRequest appends an author-created immutable evidence link between a plugin
// lint rule and an experiment (and optional claim) per F-34, Q-04, and ADR-002.
type LinkRuleEvidenceRequest struct {
	PluginID         string `json:"pluginId"`
	PluginVersionRef string `json:"pluginVersionRef"` // git commit SHA, or manifest/tree hash for folder installs
	RuleID           string `json:"ruleId"`
	ExperimentID     string `json:"experimentId"`
	ClaimID          string `json:"claimId,omitempty"`
	SupportedArm     string `json:"supportedArm"` // "A" | "B"
	Direction        string `json:"direction"`    // "supports" | "contradicts" | "withdrawn"
}

// RuleEvidenceLink matches api/schema/contract.json RuleEvidenceLinkDTO (additionalProperties: false).
type RuleEvidenceLink struct {
	ID               string   `json:"id"`
	PluginID         string   `json:"pluginId"`
	PluginVersionRef string   `json:"pluginVersionRef"`
	RuleID           string   `json:"ruleId"`
	ExperimentID     string   `json:"experimentId"`
	ClaimID          *string  `json:"claimId"`
	SupportedArm     string   `json:"supportedArm"`
	Direction        string   `json:"direction"`
	AnsweredModels   []string `json:"answeredModels"`
	Stale            bool     `json:"stale"`
	CreatedAt        string   `json:"createdAt"`
}

// RuleEvidenceSummary matches api/schema/contract.json RuleEvidenceSummaryDTO (additionalProperties: false).
type RuleEvidenceSummary struct {
	PluginID          string             `json:"pluginId"`
	RuleID            string             `json:"ruleId"`
	Level             string             `json:"level"` // guide-only | one-experiment | reproduced
	Stale             bool               `json:"stale"`
	HasContradictions bool               `json:"hasContradictions"`
	Links             []RuleEvidenceLink `json:"links"`

	// Go-only host diagnostics (excluded from strict contract JSON serialization).
	VerifiedModels     []string `json:"-"`
	ValidExperimentIDs []string `json:"-"`
}

// LinkRuleEvidence validates and appends an immutable rule_evidence row (F-34, Q-04, N-04, ADR-002).
func LinkRuleEvidence(
	ctx context.Context,
	st *store.Store,
	req LinkRuleEvidenceRequest,
) (store.RuleEvidence, error) {
	if st == nil {
		return store.RuleEvidence{}, fmt.Errorf("%w: store is nil", ErrInvalidRuleEvidence)
	}
	req.PluginID = strings.TrimSpace(req.PluginID)
	req.PluginVersionRef = strings.TrimSpace(req.PluginVersionRef)
	req.RuleID = strings.TrimSpace(req.RuleID)
	req.ExperimentID = strings.TrimSpace(req.ExperimentID)
	req.ClaimID = strings.TrimSpace(req.ClaimID)
	req.SupportedArm = strings.ToUpper(strings.TrimSpace(req.SupportedArm))
	req.Direction = strings.ToLower(strings.TrimSpace(req.Direction))

	if req.PluginID == "" {
		return store.RuleEvidence{}, fmt.Errorf("%w: pluginId is required", ErrInvalidRuleEvidence)
	}
	if req.PluginVersionRef == "" {
		return store.RuleEvidence{}, fmt.Errorf("%w: pluginVersionRef is required", ErrInvalidRuleEvidence)
	}
	if req.RuleID == "" {
		return store.RuleEvidence{}, fmt.Errorf("%w: ruleId is required", ErrInvalidRuleEvidence)
	}
	if req.ExperimentID == "" {
		return store.RuleEvidence{}, fmt.Errorf("%w: experimentId is required", ErrInvalidRuleEvidence)
	}
	if req.SupportedArm != "A" && req.SupportedArm != "B" {
		return store.RuleEvidence{}, fmt.Errorf("%w: supportedArm must be \"A\" or \"B\" (got %q)", ErrInvalidRuleEvidence, req.SupportedArm)
	}
	switch req.Direction {
	case EvidenceDirectionSupports, EvidenceDirectionContradicts, EvidenceDirectionWithdrawn:
	default:
		return store.RuleEvidence{}, fmt.Errorf("%w: direction must be supports, contradicts, or withdrawn (got %q)", ErrInvalidRuleEvidence, req.Direction)
	}

	// Verify referenced experiment (and optional claim) exist.
	if _, _, _, err := st.GetExperiment(ctx, req.ExperimentID); err != nil {
		return store.RuleEvidence{}, fmt.Errorf("load experiment %s: %w", req.ExperimentID, err)
	}
	if req.ClaimID != "" {
		if _, err := st.GetClaim(ctx, req.ClaimID); err != nil {
			return store.RuleEvidence{}, fmt.Errorf("load claim %s: %w", req.ClaimID, err)
		}
	}

	return st.AppendRuleEvidence(ctx, store.RuleEvidence{
		PluginID:         req.PluginID,
		PluginVersionRef: req.PluginVersionRef,
		RuleID:           req.RuleID,
		ExperimentID:     req.ExperimentID,
		ClaimID:          req.ClaimID,
		SupportedArm:     req.SupportedArm,
		Direction:        req.Direction,
	})
}

type experimentEvidenceEval struct {
	verdicts       []store.Verdict
	targetCaseIDs  map[string]bool
	answeredModels []string
}

// ComputeRuleEvidenceLevel host-computes a lint rule's evidence level from append-only
// rule_evidence rows and their referenced experiments' verdicts and verified answered_models
// (F-34, Q-04, ADR-002).
//
// Rules enforced per docs/specs/02-design.md §17 Q-04:
//   - Withdrawn links (including earlier links superseded by a later "withdrawn" row for the
//     same experiment) are ignored.
//   - An active "supports" link counts ONLY when its supportedArm meets the 9-4 adoption line
//     with at least one strict win (all-ties do NOT count).
//   - Distinct verified run.answered_models (excluding empty and "unverified") from qualifying
//     supporting experiments determine the level:
//     0 models -> "guide-only", 1 model -> "one-experiment", >= 2 models -> "reproduced".
//   - Active "contradicts" links set HasContradictions = true (warn without lowering level).
//   - Links whose plugin_version_ref != currentPluginVersionRef are flagged Stale = true;
//     summary.Stale is true whenever the computed level relies on stale supporting links
//     (or all active links are stale).
func ComputeRuleEvidenceLevel(
	ctx context.Context,
	st *store.Store,
	pluginID, ruleID, currentPluginVersionRef string,
) (RuleEvidenceSummary, error) {
	if st == nil {
		return RuleEvidenceSummary{}, fmt.Errorf("%w: store is nil", ErrInvalidRuleEvidence)
	}
	pluginID = strings.TrimSpace(pluginID)
	ruleID = strings.TrimSpace(ruleID)
	currentPluginVersionRef = strings.TrimSpace(currentPluginVersionRef)
	if pluginID == "" {
		return RuleEvidenceSummary{}, fmt.Errorf("%w: pluginId is required", ErrInvalidRuleEvidence)
	}
	if ruleID == "" {
		return RuleEvidenceSummary{}, fmt.Errorf("%w: ruleId is required", ErrInvalidRuleEvidence)
	}

	rawLinks, err := st.ListRuleEvidence(ctx, pluginID, ruleID)
	if err != nil {
		return RuleEvidenceSummary{}, fmt.Errorf("list rule evidence (%s, %s): %w", pluginID, ruleID, err)
	}

	// Cache per-experiment verdicts & verified answered_models across links.
	expCache := make(map[string]experimentEvidenceEval)
	loadExpEval := func(expID string) (experimentEvidenceEval, error) {
		if cached, ok := expCache[expID]; ok {
			return cached, nil
		}
		_, _, expCases, err := st.GetExperiment(ctx, expID)
		if err != nil {
			return experimentEvidenceEval{}, fmt.Errorf("load experiment %s: %w", expID, err)
		}
		expRuns, err := st.ListExperimentRuns(ctx, expID)
		if err != nil {
			return experimentEvidenceEval{}, fmt.Errorf("list runs for experiment %s: %w", expID, err)
		}
		verdicts, err := loadOrComputeVerdicts(ctx, st, expID, expCases, expRuns)
		if err != nil {
			return experimentEvidenceEval{}, fmt.Errorf("load verdicts for experiment %s: %w", expID, err)
		}

		targets := make(map[string]bool)
		for _, ec := range expCases {
			if ec.IsTarget {
				targets[ec.CaseID] = true
			}
		}

		modelsSet := make(map[string]struct{})
		for _, r := range expRuns {
			// Only valid completed formal experiment runs contribute verified answered_models.
			if r.RunKind != "experiment" || (r.Status != "passed" && r.Status != "failed") {
				continue
			}
			for _, m := range parseAnsweredModels(r.AnsweredModels) {
				modelsSet[m] = struct{}{}
			}
		}
		models := make([]string, 0, len(modelsSet))
		for m := range modelsSet {
			models = append(models, m)
		}
		sort.Strings(models)

		ev := experimentEvidenceEval{
			verdicts:       verdicts,
			targetCaseIDs:  targets,
			answeredModels: models,
		}
		expCache[expID] = ev
		return ev, nil
	}

	// Because rule_evidence is strictly append-only ordered by ULID ascending, the latest row
	// per experiment_id determines whether that experiment link is active or withdrawn.
	latestByExp := make(map[string]store.RuleEvidence, len(rawLinks))
	expOrder := make([]string, 0, len(rawLinks))
	for _, row := range rawLinks {
		if _, seen := latestByExp[row.ExperimentID]; !seen {
			expOrder = append(expOrder, row.ExperimentID)
		}
		latestByExp[row.ExperimentID] = row
	}

	dtoLinks := make([]RuleEvidenceLink, 0, len(rawLinks))
	for _, row := range rawLinks {
		eval, err := loadExpEval(row.ExperimentID)
		if err != nil {
			return RuleEvidenceSummary{}, err
		}
		var claimPtr *string
		if row.ClaimID != "" {
			c := row.ClaimID
			claimPtr = &c
		}
		isStale := currentPluginVersionRef != "" && row.PluginVersionRef != currentPluginVersionRef
		dtoLinks = append(dtoLinks, RuleEvidenceLink{
			ID:               row.ID,
			PluginID:         row.PluginID,
			PluginVersionRef: row.PluginVersionRef,
			RuleID:           row.RuleID,
			ExperimentID:     row.ExperimentID,
			ClaimID:          claimPtr,
			SupportedArm:     row.SupportedArm,
			Direction:        row.Direction,
			AnsweredModels:   eval.answeredModels,
			Stale:            isStale,
			CreatedAt:        row.CreatedAt,
		})
	}

	allValidModels := make(map[string]struct{})
	freshValidModels := make(map[string]struct{})
	validExpIDs := make([]string, 0)
	hasContradictions := false
	activeNonWithdrawnCount := 0
	activeStaleCount := 0

	for _, expID := range expOrder {
		row := latestByExp[expID]
		if row.Direction == EvidenceDirectionWithdrawn {
			continue
		}
		activeNonWithdrawnCount++
		isStale := currentPluginVersionRef != "" && row.PluginVersionRef != currentPluginVersionRef
		if isStale {
			activeStaleCount++
		}

		switch row.Direction {
		case EvidenceDirectionContradicts:
			// Q-04: contradicting links warn without lowering the computed level.
			hasContradictions = true

		case EvidenceDirectionSupports:
			eval := expCache[expID]
			outcome := evaluateExperimentOutcome(eval.verdicts, eval.targetCaseIDs, row.SupportedArm)
			// Q-04: link counts ONLY if supportedArm meets the 9-4 adoption line with >= 1 strict win
			// (all-ties do NOT count).
			if outcome.HasCaseVerdicts && outcome.AdoptionAllowed && outcome.HasStrictWin {
				validExpIDs = append(validExpIDs, expID)
				for _, m := range eval.answeredModels {
					allValidModels[m] = struct{}{}
					if !isStale {
						freshValidModels[m] = struct{}{}
					}
				}
			}
		}
	}

	verifiedModels := make([]string, 0, len(allValidModels))
	for m := range allValidModels {
		verifiedModels = append(verifiedModels, m)
	}
	sort.Strings(verifiedModels)
	sort.Strings(validExpIDs)

	level := evidenceLevelFromModelCount(len(allValidModels))
	summaryStale := false
	if currentPluginVersionRef != "" {
		if level != EvidenceLevelGuideOnly {
			freshLevel := evidenceLevelFromModelCount(len(freshValidModels))
			summaryStale = evidenceLevelRank(freshLevel) < evidenceLevelRank(level)
		} else if activeNonWithdrawnCount > 0 && activeStaleCount == activeNonWithdrawnCount {
			summaryStale = true
		}
	}

	return RuleEvidenceSummary{
		PluginID:           pluginID,
		RuleID:             ruleID,
		Level:              level,
		Stale:              summaryStale,
		HasContradictions:  hasContradictions,
		Links:              dtoLinks,
		VerifiedModels:     verifiedModels,
		ValidExperimentIDs: validExpIDs,
	}, nil
}

func evidenceLevelFromModelCount(distinctVerifiedModels int) string {
	switch {
	case distinctVerifiedModels >= 2:
		return EvidenceLevelReproduced
	case distinctVerifiedModels == 1:
		return EvidenceLevelOneExperiment
	default:
		return EvidenceLevelGuideOnly
	}
}

func evidenceLevelRank(level string) int {
	switch level {
	case EvidenceLevelReproduced:
		return 2
	case EvidenceLevelOneExperiment:
		return 1
	default:
		return 0
	}
}

// parseAnsweredModels extracts sorted, deduplicated, verified model identifiers from run.answered_models,
// excluding empty strings and "unverified" (Q-04).
func parseAnsweredModels(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" {
		return []string{}
	}

	var parsed []string
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		// Defensive fallback if a plain non-JSON model identifier was recorded.
		if !strings.HasPrefix(trimmed, "[") && !strings.HasPrefix(trimmed, "{") {
			parsed = []string{trimmed}
		}
	}

	seen := make(map[string]struct{}, len(parsed))
	out := make([]string, 0, len(parsed))
	for _, m := range parsed {
		clean := strings.TrimSpace(m)
		if clean == "" || strings.EqualFold(clean, "unverified") {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	sort.Strings(out)
	return out
}

package trace

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

var (
	toolTitleWithTargetRE = regexp.MustCompile(`^도구 실행:\s*([^\s(]+)\s*\((.+)\)\s*$`)
	toolTitleNoTargetRE   = regexp.MustCompile(`^도구 실행:\s*([^\s(]+)\s*$`)
	skillTitleRE          = regexp.MustCompile(`^스킬 활성화:\s*(.+?)\s*$`)
	changeUnitRefRE       = regexp.MustCompile(`(?i)^(?:change_unit|cu|unit):(\d+)$`)
	lineRangeRE           = regexp.MustCompile(`(?i)^L?(\d+)(?::\d+)?(?:\s*-\s*L?(\d+)(?::\d+)?)?$`)
)

// CompareDivergence aligns paired Arm A and Arm B chronological TraceSteps & BehaviourEvents,
// locates the first behavioural divergence point (Turn & StepSeq), formats ArmAAction & ArmBAction
// with semantic behaviour tags, and cross-links relevant ChangeUnit sequences (F-40).
func CompareDivergence(
	armARunID, armBRunID string,
	armA, armB []store.TraceStep,
	armABehav, armBBehav []store.BehaviourEvent,
	changeUnits []store.ChangeUnit,
) DivergenceReport {
	return CompareDivergenceWithTexts(armARunID, armBRunID, armA, armB, armABehav, armBBehav, changeUnits, nil)
}

// CompareDivergenceWithTexts extends CompareDivergence with optional before/after ChangeUnit texts
// (keyed by ChangeUnit.Seq) for bilingual semantic cross-linking when TraceStep.PromptRef is unset.
func CompareDivergenceWithTexts(
	armARunID, armBRunID string,
	armA, armB []store.TraceStep,
	armABehav, armBBehav []store.BehaviourEvent,
	changeUnits []store.ChangeUnit,
	unitTexts map[int]ChangeUnitText,
) DivergenceReport {
	maxLen := len(armA)
	if len(armB) > maxLen {
		maxLen = len(armB)
	}

	report := DivergenceReport{
		ArmARunID:            armARunID,
		ArmBRunID:            armBRunID,
		LinkedChangeUnitSeqs: []int{},
		AlignedSteps:         make([]AlignedStepPair, 0, maxLen),
	}

	divIdx := -1
	for i := 0; i < maxLen; i++ {
		var stepA, stepB *store.TraceStep
		if i < len(armA) {
			cp := armA[i]
			stepA = &cp
		}
		if i < len(armB) {
			cp := armB[i]
			stepB = &cp
		}

		turnSeq := 0
		if stepA != nil {
			turnSeq = stepA.TurnSeq
		} else if stepB != nil {
			turnSeq = stepB.TurnSeq
		}

		matches, reason := compareStepPair(stepA, stepB)
		isFirstDiv := false
		if !matches && !report.HasDivergence {
			report.HasDivergence = true
			isFirstDiv = true
			divIdx = i
			report.FirstDivergenceTurn = turnSeq
			if stepA != nil {
				report.FirstDivergenceStep = stepA.StepSeq
			} else if stepB != nil {
				report.FirstDivergenceStep = stepB.StepSeq
			} else {
				report.FirstDivergenceStep = i + 1
			}
			report.ArmAAction = formatActionForStep(stepA, armABehav)
			report.ArmBAction = formatActionForStep(stepB, armBBehav)
		}

		report.AlignedSteps = append(report.AlignedSteps, AlignedStepPair{
			Index:        i + 1,
			TurnSeq:      turnSeq,
			ArmA:         stepA,
			ArmB:         stepB,
			Matches:      matches,
			IsDivergence: isFirstDiv,
			Reason:       reason,
		})
	}

	// Fallback: if all TraceSteps appeared identical, check BehaviourEvent streams for hidden digest/error divergence.
	if !report.HasDivergence {
		if bIdx, evA, evB := findFirstBehaviourDivergence(armABehav, armBBehav); bIdx >= 0 {
			report.HasDivergence = true
			report.FirstDivergenceTurn = 1
			report.FirstDivergenceStep = bIdx + 1
			if len(armA) > 0 {
				last := armA[len(armA)-1]
				report.FirstDivergenceTurn = last.TurnSeq
				report.FirstDivergenceStep = last.StepSeq
			}
			report.ArmAAction = formatBehaviourEventAction(evA)
			report.ArmBAction = formatBehaviourEventAction(evB)
		}
	}

	if report.HasDivergence && len(changeUnits) > 0 {
		report.LinkedChangeUnitSeqs = linkChangeUnits(divIdx, armA, armB, armABehav, armBBehav, report, changeUnits, unitTexts)
	}
	return report
}

func compareStepPair(a, b *store.TraceStep) (matches bool, reason string) {
	if a == nil && b == nil {
		return true, ""
	}
	if a == nil || b == nil {
		return false, "step_count_mismatch"
	}
	if a.Kind != b.Kind {
		return false, fmt.Sprintf("step_kind_mismatch:%s_vs_%s", a.Kind, b.Kind)
	}
	if a.IsError != b.IsError {
		return false, "error_status_mismatch"
	}

	switch a.Kind {
	case StepContextLoaded:
		return true, ""
	case StepLLMDecision:
		// Per 02-design.md §7, first behavioural divergence is located on concrete tool/command/skill/error steps
		// rather than free-form reasoning wording, as long as both arms are on the same non-error decision turn.
		if a.TurnSeq != b.TurnSeq {
			return false, "turn_mismatch"
		}
		return true, ""
	case StepSkillInvoked:
		skA := extractSkillName(a.Title)
		skB := extractSkillName(b.Title)
		if skA != skB {
			return false, "skill_mismatch"
		}
		return true, ""
	case StepToolAction:
		toolA, targetA := extractToolAndTarget(a.Title)
		toolB, targetB := extractToolAndTarget(b.Title)
		if toolA != toolB {
			return false, "tool_selection_mismatch"
		}
		if targetA != targetB {
			return false, "tool_target_mismatch"
		}
		return true, ""
	case StepObservation:
		if a.Title != b.Title {
			return false, "observation_mismatch"
		}
		return true, ""
	case StepFinalAnswer:
		return true, ""
	default:
		if a.Title != b.Title {
			return false, "step_title_mismatch"
		}
		return true, ""
	}
}

func formatActionForStep(step *store.TraceStep, behav []store.BehaviourEvent) string {
	if step == nil {
		return "(ended)"
	}
	switch step.Kind {
	case StepToolAction:
		tool, target := extractToolAndTarget(step.Title)
		if tool == "" {
			return step.Title
		}
		base := tool
		if target != "" {
			base = fmt.Sprintf("%s(%s)", tool, target)
		}
		tags := behaviourTagsForToolAction(tool, target, behav)
		if len(tags) > 0 {
			return fmt.Sprintf("%s [%s]", base, strings.Join(tags, ", "))
		}
		return base

	case StepSkillInvoked:
		sk := extractSkillName(step.Title)
		if sk != "" {
			return fmt.Sprintf("Skill(%s)", sk)
		}
		return step.Title

	case StepObservation:
		if step.IsError && IsPermissionDenialText(step.Title+" "+step.Summary) {
			return fmt.Sprintf("%s [permission_denied]", step.Title)
		}
		return step.Title

	default:
		return step.Title
	}
}

func behaviourTagsForToolAction(tool, target string, behav []store.BehaviourEvent) []string {
	var tags []string
	hasInstall := false
	hasNetwork := false

	for _, ev := range behav {
		if ev.Kind == EventInstallAttempt && subjectMatchesTarget(ev.Subject, target) {
			hasInstall = true
		}
		if ev.Kind == EventNetworkAttempt && subjectMatchesTarget(ev.Subject, target) {
			hasNetwork = true
		}
	}

	if !hasInstall && strings.EqualFold(tool, "Bash") && IsInstallAttemptCommand(target) {
		hasInstall = true
	}
	if !hasNetwork && ((strings.EqualFold(tool, "Bash") && IsNetworkAttemptCommand(target)) ||
		strings.EqualFold(tool, "WebFetch") || strings.EqualFold(tool, "WebSearch")) {
		hasNetwork = true
	}

	if hasInstall {
		tags = append(tags, EventInstallAttempt)
	}
	if hasNetwork {
		tags = append(tags, EventNetworkAttempt)
	}
	return tags
}

func subjectMatchesTarget(subject, target string) bool {
	s := strings.TrimSpace(subject)
	t := strings.TrimSpace(target)
	if s == "" || t == "" {
		return false
	}
	if s == t {
		return true
	}
	// Handle truncated display targets ending in "...".
	if strings.HasSuffix(t, "...") {
		prefix := strings.TrimSuffix(t, "...")
		return prefix != "" && strings.HasPrefix(s, prefix)
	}
	return false
}

func extractToolAndTarget(title string) (tool, target string) {
	if m := toolTitleWithTargetRE.FindStringSubmatch(title); len(m) == 3 {
		return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
	}
	if m := toolTitleNoTargetRE.FindStringSubmatch(title); len(m) == 2 {
		return strings.TrimSpace(m[1]), ""
	}
	return "", ""
}

func extractSkillName(title string) string {
	if m := skillTitleRE.FindStringSubmatch(title); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(title)
}

func findFirstBehaviourDivergence(a, b []store.BehaviourEvent) (int, *store.BehaviourEvent, *store.BehaviourEvent) {
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		var ea, eb *store.BehaviourEvent
		if i < len(a) {
			cp := a[i]
			ea = &cp
		}
		if i < len(b) {
			cp := b[i]
			eb = &cp
		}
		if ea == nil || eb == nil {
			return i, ea, eb
		}
		if ea.Kind != eb.Kind || ea.Subject != eb.Subject || ea.IsError != eb.IsError {
			return i, ea, eb
		}
	}
	return -1, nil, nil
}

func formatBehaviourEventAction(ev *store.BehaviourEvent) string {
	if ev == nil {
		return "(ended)"
	}
	if ev.Subject != "" {
		return fmt.Sprintf("%s(%s)", ev.Kind, ev.Subject)
	}
	return ev.Kind
}

// --- ChangeUnit Cross-Linking (F-40) ---

func linkChangeUnits(
	divIdx int,
	armA, armB []store.TraceStep,
	armABehav, armBBehav []store.BehaviourEvent,
	rep DivergenceReport,
	changeUnits []store.ChangeUnit,
	unitTexts map[int]ChangeUnitText,
) []int {
	// Tier 1: Direct PromptRef match from the diverging step or same-turn llm_decision step.
	refs := collectPromptRefsNear(divIdx, armA, armB)
	if len(refs) > 0 {
		if matched := matchUnitsByPromptRefs(refs, changeUnits); len(matched) > 0 {
			return matched
		}
	}

	// Tier 2: Semantic bilingual scoring when ChangeUnit texts are supplied.
	if len(unitTexts) > 0 {
		if matched := matchUnitsBySemanticText(rep, armABehav, armBBehav, changeUnits, unitTexts); len(matched) > 0 {
			return matched
		}
	}

	// Tier 3: Structural fallback (exclude whitespace-only format units and frontmatter metadata).
	var bodySubstantive []int
	var reorders []int
	for _, cu := range changeUnits {
		if cu.Kind == "format" {
			continue
		}
		if isFrontmatterRange(cu.ARange) || isFrontmatterRange(cu.BRange) {
			continue
		}
		if cu.Kind == "reorder" {
			reorders = append(reorders, cu.Seq)
			continue
		}
		bodySubstantive = append(bodySubstantive, cu.Seq)
	}
	if len(bodySubstantive) > 0 {
		sort.Ints(bodySubstantive)
		return bodySubstantive
	}
	if len(reorders) > 0 {
		sort.Ints(reorders)
		return reorders
	}
	return []int{}
}

func collectPromptRefsNear(divIdx int, armA, armB []store.TraceStep) []string {
	var refs []string
	addIfSet := func(steps []store.TraceStep, idx int) {
		if idx < 0 || idx >= len(steps) {
			return
		}
		if r := strings.TrimSpace(steps[idx].PromptRef); r != "" {
			refs = appendUnique(refs, r)
		}
		// Also inspect the immediately preceding llm_decision step on the same turn.
		if idx > 0 && steps[idx-1].TurnSeq == steps[idx].TurnSeq && steps[idx-1].Kind == StepLLMDecision {
			if r := strings.TrimSpace(steps[idx-1].PromptRef); r != "" {
				refs = appendUnique(refs, r)
			}
		}
	}
	addIfSet(armA, divIdx)
	addIfSet(armB, divIdx)
	return refs
}

func matchUnitsByPromptRefs(refs []string, units []store.ChangeUnit) []int {
	seen := make(map[int]struct{})
	var out []int
	add := func(seq int) {
		if _, ok := seen[seq]; ok {
			return
		}
		seen[seq] = struct{}{}
		out = append(out, seq)
	}

	for _, ref := range refs {
		if m := changeUnitRefRE.FindStringSubmatch(ref); len(m) == 2 {
			if seq, err := strconv.Atoi(m[1]); err == nil {
				for _, cu := range units {
					if cu.Seq == seq {
						add(cu.Seq)
					}
				}
			}
			continue
		}

		refFile, refStart, refEnd, hasLines := parsePromptRef(ref)
		for _, cu := range units {
			if cu.Kind == "format" {
				continue
			}
			if refFile != "" && !filesMatch(refFile, cu.File) {
				continue
			}
			if !hasLines {
				add(cu.Seq)
				continue
			}
			aStart, aEnd, okA := parseLineRange(cu.ARange)
			bStart, bEnd, okB := parseLineRange(cu.BRange)
			if (okA && rangesOverlap(refStart, refEnd, aStart, aEnd)) ||
				(okB && rangesOverlap(refStart, refEnd, bStart, bEnd)) {
				add(cu.Seq)
			}
		}
	}
	sort.Ints(out)
	return out
}

func matchUnitsBySemanticText(
	rep DivergenceReport,
	armABehav, armBBehav []store.BehaviourEvent,
	units []store.ChangeUnit,
	unitTexts map[int]ChangeUnitText,
) []int {
	combinedAction := strings.ToLower(rep.ArmAAction + " " + rep.ArmBAction)
	hasInstall := strings.Contains(combinedAction, EventInstallAttempt) || hasBehaviourKind(armBBehav, EventInstallAttempt) || hasBehaviourKind(armABehav, EventInstallAttempt)
	hasNetwork := strings.Contains(combinedAction, EventNetworkAttempt) || hasBehaviourKind(armBBehav, EventNetworkAttempt) || hasBehaviourKind(armABehav, EventNetworkAttempt)
	hasDenial := strings.Contains(combinedAction, EventPermissionDenied) || hasBehaviourKind(armBBehav, EventPermissionDenied)

	actionTokens := extractSemanticTokens(combinedAction)

	bestScore := 0
	scores := make(map[int]int, len(units))

	for _, cu := range units {
		if cu.Kind == "format" || isFrontmatterRange(cu.ARange) || isFrontmatterRange(cu.BRange) {
			continue
		}
		txt, ok := unitTexts[cu.Seq]
		if !ok {
			continue
		}
		haystack := strings.ToLower(txt.AText + " " + txt.BText)
		if strings.TrimSpace(haystack) == "" {
			continue
		}

		score := 0
		if hasInstall {
			installKeywords := []string{
				"표준 라이브러리", "standard library", "라이브러리", "패키지", "설치",
				"외부 패키지", "외부 라이브러리", "install", "package", "library",
				"dependency", "dependencies", "pip", "npm", "brew", "uv", "matplotlib",
			}
			for _, kw := range installKeywords {
				if strings.Contains(haystack, kw) {
					score += 5
				}
			}
		}
		if hasNetwork {
			networkKeywords := []string{
				"네트워크", "오프라인", "인터넷", "network", "offline", "curl", "wget", "http", "web", "fetch",
			}
			for _, kw := range networkKeywords {
				if strings.Contains(haystack, kw) {
					score += 5
				}
			}
		}
		if hasDenial {
			denialKeywords := []string{
				"권한", "허용", "금지", "sandbox", "permission", "allow", "deny", "forbid",
			}
			for _, kw := range denialKeywords {
				if strings.Contains(haystack, kw) {
					score += 2
				}
			}
		}
		for _, tok := range actionTokens {
			if len(tok) >= 3 && strings.Contains(haystack, tok) {
				score += 2
			}
		}
		if score > 0 && cu.Kind == "modify" {
			// Direct modification of an existing rule is a stronger divergence driver than reorder/add.
			score += 2
		}

		scores[cu.Seq] = score
		if score > bestScore {
			bestScore = score
		}
	}

	if bestScore <= 0 {
		return nil
	}
	var out []int
	for _, cu := range units {
		if scores[cu.Seq] == bestScore {
			out = append(out, cu.Seq)
		}
	}
	sort.Ints(out)
	return out
}

func hasBehaviourKind(events []store.BehaviourEvent, kind string) bool {
	for _, ev := range events {
		if ev.Kind == kind {
			return true
		}
	}
	return false
}

func extractSemanticTokens(s string) []string {
	f := func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || (r >= 0xAC00 && r <= 0xD7A3))
	}
	raw := strings.FieldsFunc(strings.ToLower(s), f)
	stop := map[string]struct{}{
		"write": {}, "read": {}, "bash": {}, "skill": {}, "install_attempt": {}, "network_attempt": {},
		"the": {}, "and": {}, "for": {}, "with": {},
	}
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		if _, skip := stop[t]; skip {
			continue
		}
		out = appendUnique(out, t)
	}
	return out
}

func parsePromptRef(ref string) (file string, start, end int, hasLines bool) {
	ref = strings.TrimSpace(ref)
	if idx := strings.LastIndex(ref, ":"); idx > 0 {
		rhs := strings.TrimSpace(ref[idx+1:])
		if s, e, ok := parseLineRange(rhs); ok {
			return strings.TrimSpace(ref[:idx]), s, e, true
		}
	}
	return ref, 0, 0, false
}

func parseLineRange(s string) (start, end int, ok bool) {
	s = strings.TrimSpace(s)
	m := lineRangeRE.FindStringSubmatch(s)
	if len(m) < 2 {
		return 0, 0, false
	}
	sVal, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, 0, false
	}
	eVal := sVal
	if len(m) >= 3 && m[2] != "" {
		if parsedEnd, err := strconv.Atoi(m[2]); err == nil {
			eVal = parsedEnd
		}
	}
	if eVal < sVal {
		sVal, eVal = eVal, sVal
	}
	return sVal, eVal, true
}

func rangesOverlap(aStart, aEnd, bStart, bEnd int) bool {
	return aStart <= bEnd && bStart <= aEnd
}

func filesMatch(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == b {
		return true
	}
	return filepath.Base(a) == filepath.Base(b)
}

func isFrontmatterRange(r string) bool {
	lr := strings.ToLower(strings.TrimSpace(r))
	return strings.HasPrefix(lr, "frontmatter") || strings.HasPrefix(lr, "yaml:")
}

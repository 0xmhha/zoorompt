package diff

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/store"
)

// canonicalSegmentOrder orders the 9 canonical context segment kinds deterministically (F-47).
var canonicalSegmentOrder = map[string]int{
	"harness_system":    1,
	"author_prompt":     2,
	"skill_body":        3,
	"tool_definitions":  4,
	"harness_reminder":  5,
	"user_input":        6,
	"assistant_history": 7,
	"tool_results":      8,
	"excluded_private":  9,
}

// BuildSyncedDiffBundle builds a synchronized comparison bundle (F-14, F-47) containing:
//   - Line-level FileDiff[] for prompt/skill version files (A vs B)
//   - 3-pass ChangeUnits[]
//   - When expID is non-empty and runs exist for (caseID, repeat):
//       * Paired Arm A vs Arm B ReplyDiff
//       * WrittenFileDiffs[] from run_artifact(kind='file')
//       * Per-turn ContextDeltas[] from store.GetRunContextTurns
//       * Basic paired run MetricDelta (cost, duration, tokens, status)
//
// Timeline divergence (FirstDivergenceStep) and verdict summaries are attached downstream by
// internal/api from internal/trace and internal/grade so internal/diff remains strictly decoupled.
func BuildSyncedDiffBundle(
	ctx context.Context,
	st *store.Store,
	aVer, bVer, expID, caseID string,
	repeat int,
) (SyncedDiffBundle, error) {
	if st == nil {
		return SyncedDiffBundle{}, errors.New("store is nil")
	}

	// Resolve aVer/bVer from experiment's change if omitted.
	if (aVer == "" || bVer == "") && expID != "" {
		exp, _, _, err := st.GetExperiment(ctx, expID)
		if err != nil {
			return SyncedDiffBundle{}, fmt.Errorf("get experiment %s: %w", expID, err)
		}
		ch, _, err := st.GetChangeByID(ctx, exp.ChangeID)
		if err != nil {
			return SyncedDiffBundle{}, fmt.Errorf("get change %s: %w", exp.ChangeID, err)
		}
		if aVer == "" {
			aVer = ch.AVersion
		}
		if bVer == "" {
			bVer = ch.BVersion
		}
	}

	aPV, err := st.GetPromptVersion(ctx, aVer)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("get prompt version A %s: %w", aVer, err)
	}
	bPV, err := st.GetPromptVersion(ctx, bVer)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("get prompt version B %s: %w", bVer, err)
	}

	aFiles, aEntries, err := ReadVersionFiles(st, aPV.ManifestBlob)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("read version A files: %w", err)
	}
	bFiles, bEntries, err := ReadVersionFiles(st, bPV.ManifestBlob)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("read version B files: %w", err)
	}

	aHashes := make(map[string]string, len(aEntries))
	for _, e := range aEntries {
		aHashes[e.Path] = e.BlobHash
	}
	bHashes := make(map[string]string, len(bEntries))
	for _, e := range bEntries {
		bHashes[e.Path] = e.BlobHash
	}

	fileDiffs := buildFileDiffList(aFiles, bFiles, aHashes, bHashes)
	changeUnits, _ := ComputeChangeUnits(aFiles, bFiles)

	bundle := SyncedDiffBundle{
		AVersionID:          aVer,
		BVersionID:          bVer,
		ExperimentID:        expID,
		CaseID:              caseID,
		Repeat:              repeat,
		FileDiffs:           fileDiffs,
		ChangeUnits:         changeUnits,
		ReplyDiff:           nil,
		WrittenFileDiffs:    []FileDiff{},
		ContextDeltas:       []ContextTurnDelta{},
		FirstDivergenceStep: 0,
	}

	if expID == "" {
		return bundle, nil
	}

	runs, err := st.ListExperimentRuns(ctx, expID)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("list experiment runs %s: %w", expID, err)
	}
	if len(runs) == 0 {
		return bundle, nil
	}

	chosenCase := caseID
	if chosenCase == "" {
		for _, r := range runs {
			if r.CaseID != "" {
				chosenCase = r.CaseID
				break
			}
		}
	}
	bundle.CaseID = chosenCase

	var caseRuns []store.Run
	for _, r := range runs {
		if chosenCase == "" || r.CaseID == chosenCase {
			caseRuns = append(caseRuns, r)
		}
	}
	if len(caseRuns) == 0 {
		return bundle, nil
	}

	chosenRepeat := repeat
	hasExactRepeat := false
	minRepeat := caseRuns[0].Repeat
	for _, r := range caseRuns {
		if r.Repeat == chosenRepeat {
			hasExactRepeat = true
		}
		if r.Repeat < minRepeat {
			minRepeat = r.Repeat
		}
	}
	if !hasExactRepeat && repeat == 0 {
		chosenRepeat = minRepeat
	}
	bundle.Repeat = chosenRepeat

	runA := selectArmRun(caseRuns, chosenRepeat, "A")
	runB := selectArmRun(caseRuns, chosenRepeat, "B")
	if runA == nil && runB == nil {
		return bundle, nil
	}

	var (
		artA, artB     []store.RunArtifact
		turnsA, turnsB []store.RunContextTurn
		aRunID, bRunID string
	)
	if runA != nil {
		aRunID = runA.ID
		artA, err = st.GetRunArtifacts(ctx, runA.ID)
		if err != nil {
			return SyncedDiffBundle{}, fmt.Errorf("get arm A artifacts: %w", err)
		}
		turnsA, err = st.GetRunContextTurns(ctx, runA.ID)
		if err != nil {
			return SyncedDiffBundle{}, fmt.Errorf("get arm A context turns: %w", err)
		}
	}
	if runB != nil {
		bRunID = runB.ID
		artB, err = st.GetRunArtifacts(ctx, runB.ID)
		if err != nil {
			return SyncedDiffBundle{}, fmt.Errorf("get arm B artifacts: %w", err)
		}
		turnsB, err = st.GetRunContextTurns(ctx, runB.ID)
		if err != nil {
			return SyncedDiffBundle{}, fmt.Errorf("get arm B context turns: %w", err)
		}
	}

	// 1. ReplyDiff.
	replyA, hasReplyA, err := readArtifactReply(st, artA)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("read arm A reply: %w", err)
	}
	replyB, hasReplyB, err := readArtifactReply(st, artB)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("read arm B reply: %w", err)
	}
	if hasReplyA || hasReplyB {
		td := ComputeTextDiff(aRunID, bRunID, replyA, replyB)
		bundle.ReplyDiff = &td
	}

	// 2. WrittenFileDiffs (run_artifact kind == "file").
	wFilesA, wHashesA, err := readWrittenFiles(st, artA)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("read arm A written files: %w", err)
	}
	wFilesB, wHashesB, err := readWrittenFiles(st, artB)
	if err != nil {
		return SyncedDiffBundle{}, fmt.Errorf("read arm B written files: %w", err)
	}
	bundle.WrittenFileDiffs = buildFileDiffList(wFilesA, wFilesB, wHashesA, wHashesB)

	// 3. Per-turn ContextDeltas from run_context_turn (F-47).
	bundle.ContextDeltas = buildContextTurnDeltas(turnsA, turnsB)

	// 4. Basic paired run MetricDelta.
	if runA != nil && runB != nil {
		bundle.MetricDelta = map[string]any{
			"aRunId":          runA.ID,
			"bRunId":          runB.ID,
			"aStatus":         runA.Status,
			"bStatus":         runB.Status,
			"costDeltaUsd":    runB.CostUSD - runA.CostUSD,
			"durationDeltaMs": runB.DurationMS - runA.DurationMS,
			"tokensInDelta":   runB.TokensIn - runA.TokensIn,
			"tokensOutDelta":  runB.TokensOut - runA.TokensOut,
		}
	}

	return bundle, nil
}

// ComputeFileDiff builds a line-level unified FileDiff for a single file path.
func ComputeFileDiff(filePath, aHash, bHash string, aBytes, bBytes []byte) FileDiff {
	hasA := aBytes != nil
	hasB := bBytes != nil

	if aHash == "" && hasA {
		aHash = store.HashBytes(aBytes)
	}
	if bHash == "" && hasB {
		bHash = store.HashBytes(bBytes)
	}

	fd := FileDiff{
		Path:      filePath,
		ABlobHash: aHash,
		BBlobHash: bHash,
		Hunks:     []DiffHunk{},
	}

	aBinary := hasA && isBinaryBytes(aBytes)
	bBinary := hasB && isBinaryBytes(bBytes)

	if hasA && !aBinary {
		s := string(aBytes)
		fd.AContent = &s
	}
	if hasB && !bBinary {
		s := string(bBytes)
		fd.BContent = &s
	}

	switch {
	case !hasA && hasB:
		fd.Status = FileStatusAdded
		if !bBinary {
			fd.Hunks = ComputeLineDiffHunks("", string(bBytes), 3)
		}
	case hasA && !hasB:
		fd.Status = FileStatusRemoved
		if !aBinary {
			fd.Hunks = ComputeLineDiffHunks(string(aBytes), "", 3)
		}
	case bytes.Equal(aBytes, bBytes):
		fd.Status = FileStatusUnchanged
	default:
		fd.Status = FileStatusModified
		if !aBinary && !bBinary {
			fd.Hunks = ComputeLineDiffHunks(string(aBytes), string(bBytes), 3)
		}
	}
	return fd
}

// ComputeTextDiff builds a unified TextDiff between two text payloads (e.g., paired replies).
func ComputeTextDiff(aRunID, bRunID, aText, bText string) TextDiff {
	return TextDiff{
		ARunID: aRunID,
		BRunID: bRunID,
		AText:  aText,
		BText:  bText,
		Hunks:  ComputeLineDiffHunks(aText, bText, 3),
	}
}

func buildFileDiffList(aFiles, bFiles map[string][]byte, aHashes, bHashes map[string]string) []FileDiff {
	pathSet := make(map[string]bool, len(aFiles)+len(bFiles))
	for p := range aFiles {
		pathSet[p] = true
	}
	for p := range bFiles {
		pathSet[p] = true
	}
	paths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	out := make([]FileDiff, 0, len(paths))
	for _, p := range paths {
		aBytes, hasA := aFiles[p]
		bBytes, hasB := bFiles[p]
		if !hasA {
			aBytes = nil
		}
		if !hasB {
			bBytes = nil
		}
		out = append(out, ComputeFileDiff(p, aHashes[p], bHashes[p], aBytes, bBytes))
	}
	return out
}

func selectArmRun(runs []store.Run, repeat int, arm string) *store.Run {
	var best *store.Run
	for i := range runs {
		r := &runs[i]
		if r.Repeat != repeat || r.Arm != arm {
			continue
		}
		if best == nil {
			best = r
			continue
		}
		// Prefer valid completed runs (passed/failed) over env_failed/cancelled.
		bestValid := best.Status == "passed" || best.Status == "failed"
		currValid := r.Status == "passed" || r.Status == "failed"
		if currValid && !bestValid {
			best = r
		}
	}
	return best
}

func readArtifactReply(st *store.Store, arts []store.RunArtifact) (string, bool, error) {
	for _, a := range arts {
		if a.Kind == "reply" && a.Blob != "" {
			data, err := st.Blobs().Get(a.Blob)
			if err != nil {
				return "", false, err
			}
			return string(data), true, nil
		}
	}
	return "", false, nil
}

func readWrittenFiles(st *store.Store, arts []store.RunArtifact) (map[string][]byte, map[string]string, error) {
	files := make(map[string][]byte)
	hashes := make(map[string]string)
	for _, a := range arts {
		if a.Kind != "file" || a.Path == "" || a.Blob == "" {
			continue
		}
		data, err := st.Blobs().Get(a.Blob)
		if err != nil {
			return nil, nil, err
		}
		files[a.Path] = data
		hashes[a.Path] = a.Blob
	}
	return files, hashes, nil
}

type rawContextSegment struct {
	Kind      string `json:"kind"`
	Bytes     int    `json:"bytes"`
	EstTokens int    `json:"estTokens"`
}

func buildContextTurnDeltas(turnsA, turnsB []store.RunContextTurn) []ContextTurnDelta {
	if len(turnsA) == 0 && len(turnsB) == 0 {
		return []ContextTurnDelta{}
	}

	mapA := make(map[int]store.RunContextTurn, len(turnsA))
	mapB := make(map[int]store.RunContextTurn, len(turnsB))
	seqSet := make(map[int]bool, len(turnsA)+len(turnsB))
	for _, t := range turnsA {
		mapA[t.TurnSeq] = t
		seqSet[t.TurnSeq] = true
	}
	for _, t := range turnsB {
		mapB[t.TurnSeq] = t
		seqSet[t.TurnSeq] = true
	}

	seqs := make([]int, 0, len(seqSet))
	for s := range seqSet {
		seqs = append(seqs, s)
	}
	sort.Ints(seqs)

	out := make([]ContextTurnDelta, 0, len(seqs))
	for _, seq := range seqs {
		tA, hasA := mapA[seq]
		tB, hasB := mapB[seq]

		segA := aggregateSegmentsJSON(tA.SegmentsJSON)
		segB := aggregateSegmentsJSON(tB.SegmentsJSON)

		kindSet := make(map[string]bool, len(segA)+len(segB))
		for k := range segA {
			kindSet[k] = true
		}
		for k := range segB {
			kindSet[k] = true
		}
		kinds := make([]string, 0, len(kindSet))
		for k := range kindSet {
			kinds = append(kinds, k)
		}
		sort.Slice(kinds, func(i, j int) bool {
			oi := canonicalSegmentOrder[kinds[i]]
			oj := canonicalSegmentOrder[kinds[j]]
			if oi == 0 {
				oi = 100
			}
			if oj == 0 {
				oj = 100
			}
			if oi != oj {
				return oi < oj
			}
			return kinds[i] < kinds[j]
		})

		segDeltas := make([]ContextSegmentDelta, 0, len(kinds))
		for _, k := range kinds {
			aStat := segA[k]
			bStat := segB[k]
			segDeltas = append(segDeltas, ContextSegmentDelta{
				Kind:           k,
				ABytes:         aStat.bytes,
				BBytes:         bStat.bytes,
				DeltaBytes:     bStat.bytes - aStat.bytes,
				AEstTokens:     aStat.estTokens,
				BEstTokens:     bStat.estTokens,
				DeltaEstTokens: bStat.estTokens - aStat.estTokens,
			})
		}

		sysChanged := false
		toolsChanged := false
		if hasA || hasB {
			sysChanged = tA.SystemPromptHash != tB.SystemPromptHash
			toolsChanged = tA.ToolsHash != tB.ToolsHash
		}

		out = append(out, ContextTurnDelta{
			TurnSeq:             seq,
			ATokensIn:           tA.TokensIn,
			BTokensIn:           tB.TokensIn,
			DeltaTokensIn:       tB.TokensIn - tA.TokensIn,
			ATokensCached:       tA.TokensCached,
			BTokensCached:       tB.TokensCached,
			DeltaTokensCached:   tB.TokensCached - tA.TokensCached,
			ATokensOut:          tA.TokensOut,
			BTokensOut:          tB.TokensOut,
			DeltaTokensOut:      tB.TokensOut - tA.TokensOut,
			SystemPromptChanged: sysChanged,
			ToolsChanged:        toolsChanged,
			SegmentDeltas:       segDeltas,
		})
	}
	return out
}

type segAggregate struct {
	bytes     int
	estTokens int
}

func aggregateSegmentsJSON(raw string) map[string]segAggregate {
	res := make(map[string]segAggregate)
	if strings.TrimSpace(raw) == "" {
		return res
	}
	var segs []rawContextSegment
	if err := json.Unmarshal([]byte(raw), &segs); err != nil {
		return res
	}
	for _, s := range segs {
		if s.Kind == "" {
			continue
		}
		cur := res[s.Kind]
		cur.bytes += s.Bytes
		cur.estTokens += s.EstTokens
		res[s.Kind] = cur
	}
	return res
}

func isBinaryBytes(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return true
	}
	return !utf8.Valid(b)
}

// --- Myers O(ND) Line Diff & Unified Hunk Builder ---

type editOp struct {
	op   string
	text string
	aIdx int // 1-based line number in A (0 if add)
	bIdx int // 1-based line number in B (0 if remove)
}

// ComputeLineDiffHunks computes unified diff hunks with up to contextLines surrounding unchanged lines
// using Myers O(ND) shortest-edit-script diff.
func ComputeLineDiffHunks(aText, bText string, contextLines int) []DiffHunk {
	if contextLines < 0 {
		contextLines = 0
	}
	aLines := splitLinesPreserveContent(aText)
	bLines := splitLinesPreserveContent(bText)

	if len(aLines) == 0 && len(bLines) == 0 {
		return []DiffHunk{}
	}
	if len(aLines) == 0 {
		lines := make([]DiffLine, len(bLines))
		for i, l := range bLines {
			lines[i] = DiffLine{Op: DiffOpAdd, Text: l}
		}
		return []DiffHunk{{
			AStart: 0,
			ALines: 0,
			BStart: 1,
			BLines: len(bLines),
			Lines:  lines,
		}}
	}
	if len(bLines) == 0 {
		lines := make([]DiffLine, len(aLines))
		for i, l := range aLines {
			lines[i] = DiffLine{Op: DiffOpRemove, Text: l}
		}
		return []DiffHunk{{
			AStart: 1,
			ALines: len(aLines),
			BStart: 0,
			BLines: 0,
			Lines:  lines,
		}}
	}

	ops := myersDiffLines(aLines, bLines)

	// Find indices of all non-context edits.
	var changeIdxs []int
	for i, op := range ops {
		if op.op != DiffOpContext {
			changeIdxs = append(changeIdxs, i)
		}
	}
	if len(changeIdxs) == 0 {
		return []DiffHunk{}
	}

	// Group edits whose context windows overlap or abut into contiguous hunks.
	type span struct{ start, end int }
	var spans []span
	for _, idx := range changeIdxs {
		s := idx - contextLines
		if s < 0 {
			s = 0
		}
		e := idx + contextLines + 1
		if e > len(ops) {
			e = len(ops)
		}
		if len(spans) > 0 && s <= spans[len(spans)-1].end {
			if e > spans[len(spans)-1].end {
				spans[len(spans)-1].end = e
			}
		} else {
			spans = append(spans, span{start: s, end: e})
		}
	}

	hunks := make([]DiffHunk, 0, len(spans))
	for _, sp := range spans {
		slice := ops[sp.start:sp.end]
		lines := make([]DiffLine, 0, len(slice))
		aStart, bStart := 0, 0
		aCount, bCount := 0, 0
		for _, op := range slice {
			lines = append(lines, DiffLine{Op: op.op, Text: op.text})
			switch op.op {
			case DiffOpContext:
				if aStart == 0 {
					aStart = op.aIdx
				}
				if bStart == 0 {
					bStart = op.bIdx
				}
				aCount++
				bCount++
			case DiffOpRemove:
				if aStart == 0 {
					aStart = op.aIdx
				}
				aCount++
			case DiffOpAdd:
				if bStart == 0 {
					bStart = op.bIdx
				}
				bCount++
			}
		}
		if aCount > 0 && aStart == 0 {
			aStart = 1
		}
		if bCount > 0 && bStart == 0 {
			bStart = 1
		}
		hunks = append(hunks, DiffHunk{
			AStart: aStart,
			ALines: aCount,
			BStart: bStart,
			BLines: bCount,
			Lines:  lines,
		})
	}
	return hunks
}

func myersDiffLines(a, b []string) []editOp {
	n, m := len(a), len(b)
	maxD := n + m
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, 16)

	foundD := -1
	for d := 0; d <= maxD; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if d == 0 {
				x = 0
			} else if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		// Save compact slice v[offset-d : offset+d+1] for backtracking.
		snap := make([]int, 2*d+1)
		copy(snap, v[offset-d:offset+d+1])
		trace = append(trace, snap)
		if foundD >= 0 {
			break
		}
	}

	// Backtrack from (n, m) down to (0, 0).
	rev := make([]editOp, 0, n+m)
	x, y := n, m
	for d := foundD; d > 0; d-- {
		k := x - y
		prevV := trace[d-1]
		prevOff := d - 1
		var prevK int
		if k == -d || (k != d && prevV[prevOff+k-1] < prevV[prevOff+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prevV[prevOff+prevK]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			rev = append(rev, editOp{op: DiffOpContext, text: a[x-1], aIdx: x, bIdx: y})
			x--
			y--
		}
		if x == prevX {
			rev = append(rev, editOp{op: DiffOpAdd, text: b[prevY], bIdx: prevY + 1})
		} else {
			rev = append(rev, editOp{op: DiffOpRemove, text: a[prevX], aIdx: prevX + 1})
		}
		x, y = prevX, prevY
	}
	for x > 0 && y > 0 {
		rev = append(rev, editOp{op: DiffOpContext, text: a[x-1], aIdx: x, bIdx: y})
		x--
		y--
	}

	// Reverse in place.
	for l, r := 0, len(rev)-1; l < r; l, r = l+1, r-1 {
		rev[l], rev[r] = rev[r], rev[l]
	}
	return rev
}

package grade

import (
	"math"
	"sort"

	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	fisherRelLogTol    = 1e-11
	powerLinearLimitN  = 200
	powerMaxSearchN    = 10000
	powerSawtoothCheck = 8
)

// ClassifyNineFour applies the zoorompt 9-4 decision rule (docs/specs/02-design.md §8, F-11)
// to valid pass counts (kA/nA vs kB/nB) after environment failures and cancelled runs are removed.
//
// When nA == nB, exact integer cross-multiplication reduces identically to comparing kA vs kB;
// when an arm lost a run to env_failed (nA != nB), comparing kA*nB vs kB*nA preserves exact pass rates.
func ClassifyNineFour(kA, nA, kB, nB int) string {
	if nA <= 0 || nB <= 0 {
		return VerdictHold
	}
	if kA == nA && kB == nB {
		return VerdictTie
	}
	if kA == 0 && kB == 0 {
		return VerdictHold
	}
	lhs := int64(kA) * int64(nB)
	rhs := int64(kB) * int64(nA)
	switch {
	case rhs > lhs:
		return VerdictBWins
	case lhs > rhs:
		return VerdictAWins
	default:
		return VerdictTieUnstable
	}
}

// FisherExactTwoSided computes the exact two-sided Fisher test p-value for a 2x2 table
// [[kA, nA-kA], [kB, nB-kB]] using log-factorials (math.Lgamma) without overflow (F-11).
//
// Sums the hypergeometric probability P(X = x) over all tables with fixed margins (nA, nB, kA+kB)
// satisfying P(X = x) <= P(X = kA) (within 1e-11 relative log tolerance).
func FisherExactTwoSided(kA, nA, kB, nB int) float64 {
	if nA <= 0 || nB <= 0 || kA < 0 || kB < 0 || kA > nA || kB > nB {
		return 1.0
	}
	K := kA + kB
	N := nA + nB
	if K == 0 || K == N {
		return 1.0
	}

	minX := K - nB
	if minX < 0 {
		minX = 0
	}
	maxX := nA
	if K < maxX {
		maxX = K
	}

	logDenom := logChoose(N, K)
	logPObs := logChoose(nA, kA) + logChoose(nB, K-kA) - logDenom

	sum := 0.0
	for x := minX; x <= maxX; x++ {
		logP := logChoose(nA, x) + logChoose(nB, K-x) - logDenom
		if logP <= logPObs+fisherRelLogTol {
			sum += math.Exp(logP)
		}
	}
	if sum > 1.0 {
		sum = 1.0
	}
	if sum < 0.0 {
		sum = 0.0
	}
	return sum
}

func logChoose(n, k int) float64 {
	if k < 0 || k > n {
		return math.Inf(-1)
	}
	if k == 0 || k == n {
		return 0
	}
	lgN, _ := math.Lgamma(float64(n + 1))
	lgK, _ := math.Lgamma(float64(k + 1))
	lgNK, _ := math.Lgamma(float64(n - k + 1))
	return lgN - lgK - lgNK
}

type armCounts struct {
	kA, nA int
	kB, nB int
}

type caseAccumulator struct {
	caseCounts  armCounts
	envFailures int
	graders     map[string]*armCounts
}

// ComputeVerdicts aggregates immutable experiment RunBundles into case-level (GraderID == "")
// and per-grader store.Verdict rows using the 9-4 rule and exact two-sided Fisher test (F-11, F-12).
//
// Invariants enforced:
//   - STRICTLY filters r.Run.RunKind == "experiment" (exploratory & tutorial runs NEVER enter verdicts, D-13/D-15).
//   - Counts status == "env_failed" separately in EnvFailures and EXCLUDES them from n_a / n_b denominators (F-12).
//   - Excludes status == "cancelled" from n_a / n_b denominators.
//   - Case-level verdicts always store GraderID == "" (never NULL, D-07).
//   - adoptionAllowed is true iff:
//     (1) at least one case verdict exists,
//     (2) NO case-level verdict is "A wins",
//     (3) EVERY target case is "B wins" or full-pass "Tie", and
//     (4) NO grader regressed ("A wins").
func ComputeVerdicts(experimentID string, runs []store.RunBundle, targetCaseIDs map[string]bool) (verdicts []store.Verdict, adoptionAllowed bool) {
	byCase := make(map[string]*caseAccumulator)

	for _, rb := range runs {
		r := rb.Run
		// D-13 & D-15: exploratory and tutorial runs NEVER enter formal experiment verdicts.
		if r.RunKind != "experiment" {
			continue
		}
		if experimentID != "" && r.ExperimentID != "" && r.ExperimentID != experimentID {
			continue
		}
		if r.CaseID == "" {
			continue
		}

		acc := byCase[r.CaseID]
		if acc == nil {
			acc = &caseAccumulator{graders: make(map[string]*armCounts)}
			byCase[r.CaseID] = acc
		}

		// F-12: env_failed runs are counted separately and excluded from n_a / n_b denominators.
		if r.Status == "env_failed" {
			acc.envFailures++
			continue
		}
		// Cancelled runs do not enter denominators.
		if r.Status == "cancelled" {
			continue
		}
		if r.Status != "passed" && r.Status != "failed" {
			continue
		}
		if r.Arm != "A" && r.Arm != "B" {
			continue
		}

		casePass := r.Status == "passed"
		if casePass && len(rb.GraderResults) > 0 {
			casePass = AllGradersPassed(rb.GraderResults)
		}

		if r.Arm == "A" {
			acc.caseCounts.nA++
			if casePass {
				acc.caseCounts.kA++
			}
		} else {
			acc.caseCounts.nB++
			if casePass {
				acc.caseCounts.kB++
			}
		}

		for _, gr := range rb.GraderResults {
			if gr.GraderID == "" {
				continue
			}
			gc := acc.graders[gr.GraderID]
			if gc == nil {
				gc = &armCounts{}
				acc.graders[gr.GraderID] = gc
			}
			if r.Arm == "A" {
				gc.nA++
				if gr.Result == ResultPass {
					gc.kA++
				}
			} else {
				gc.nB++
				if gr.Result == ResultPass {
					gc.kB++
				}
			}
		}
	}

	caseIDs := make([]string, 0, len(byCase))
	for cid := range byCase {
		caseIDs = append(caseIDs, cid)
	}
	sort.Strings(caseIDs)

	verdicts = make([]store.Verdict, 0, len(caseIDs))
	caseVerdicts := make(map[string]store.Verdict, len(caseIDs))

	anyCaseAWins := false
	anyGraderRegressed := false

	for _, cid := range caseIDs {
		acc := byCase[cid]
		cc := acc.caseCounts
		cv := store.Verdict{
			ExperimentID: experimentID,
			CaseID:       cid,
			GraderID:     "", // D-07: empty string (never NULL) for case-level verdict
			KA:           cc.kA,
			NA:           cc.nA,
			KB:           cc.kB,
			NB:           cc.nB,
			EnvFailures:  acc.envFailures,
			Result:       ClassifyNineFour(cc.kA, cc.nA, cc.kB, cc.nB),
			FisherP:      FisherExactTwoSided(cc.kA, cc.nA, cc.kB, cc.nB),
		}
		verdicts = append(verdicts, cv)
		caseVerdicts[cid] = cv
		if cv.Result == VerdictAWins {
			anyCaseAWins = true
		}

		graderIDs := make([]string, 0, len(acc.graders))
		for gid := range acc.graders {
			graderIDs = append(graderIDs, gid)
		}
		sort.Strings(graderIDs)

		for _, gid := range graderIDs {
			gc := acc.graders[gid]
			gv := store.Verdict{
				ExperimentID: experimentID,
				CaseID:       cid,
				GraderID:     gid,
				KA:           gc.kA,
				NA:           gc.nA,
				KB:           gc.kB,
				NB:           gc.nB,
				EnvFailures:  acc.envFailures,
				Result:       ClassifyNineFour(gc.kA, gc.nA, gc.kB, gc.nB),
				FisherP:      FisherExactTwoSided(gc.kA, gc.nA, gc.kB, gc.nB),
			}
			verdicts = append(verdicts, gv)
			if gv.Result == VerdictAWins {
				anyGraderRegressed = true
			}
		}
	}

	adoptionAllowed = evaluateAdoptionAllowed(caseVerdicts, targetCaseIDs, anyCaseAWins, anyGraderRegressed)
	return verdicts, adoptionAllowed
}

func evaluateAdoptionAllowed(
	caseVerdicts map[string]store.Verdict,
	targetCaseIDs map[string]bool,
	anyCaseAWins bool,
	anyGraderRegressed bool,
) bool {
	if len(caseVerdicts) == 0 || anyCaseAWins || anyGraderRegressed {
		return false
	}

	var requiredTargets []string
	for cid, isTarget := range targetCaseIDs {
		if isTarget {
			requiredTargets = append(requiredTargets, cid)
		}
	}

	if len(requiredTargets) == 0 {
		// When no explicit target subset is declared, every case must be "B wins" or full-pass "Tie".
		for _, v := range caseVerdicts {
			if !isAcceptableTargetVerdict(v) {
				return false
			}
		}
		return true
	}

	for _, cid := range requiredTargets {
		v, ok := caseVerdicts[cid]
		if !ok || !isAcceptableTargetVerdict(v) {
			return false
		}
	}
	return true
}

func isAcceptableTargetVerdict(v store.Verdict) bool {
	if v.Result == VerdictBWins {
		return true
	}
	if v.Result == VerdictTie && v.NA > 0 && v.NB > 0 && v.KA == v.NA && v.KB == v.NB {
		return true
	}
	return false
}

// ExactFisherPower computes the exact statistical power P(FisherExactTwoSided(KA, n, KB, n) <= alpha)
// for two independent Binomial(n, pA) and Binomial(n, pB) arms (INF-05).
func ExactFisherPower(n int, pA, pB, alpha float64) float64 {
	if n <= 0 || pA < 0 || pA > 1 || pB < 0 || pB > 1 || alpha <= 0 || alpha >= 1 {
		return 0
	}

	lg := precomputeLogFactorials(2 * n)
	pmfA := binomialPMF(n, pA, lg)
	pmfB := binomialPMF(n, pB, lg)

	power := 0.0
	// K == 0 and K == 2*n always have Fisher p == 1.0 > alpha, so skip them.
	for K := 1; K < 2*n; K++ {
		minX := K - n
		if minX < 0 {
			minX = 0
		}
		maxX := n
		if K < maxX {
			maxX = K
		}

		logDenom := logChooseFast(lg, 2*n, K)
		tailSum := 0.0
		lo, hi := minX, maxX
		for lo <= hi {
			logP := logChooseFast(lg, n, lo) + logChooseFast(lg, n, K-lo) - logDenom
			p := math.Exp(logP)
			if lo == hi {
				tailSum += p
				if tailSum <= alpha+1e-12 {
					power += pmfA[lo] * pmfB[K-lo]
				}
				break
			}
			// Since nA == nB == n, hypergeometric PMF is strictly symmetric: P(X=lo) == P(X=hi)
			// and unimodal toward the center, so tailSum accumulates exact two-sided Fisher p-values.
			tailSum += 2.0 * p
			if tailSum <= alpha+1e-12 {
				power += pmfA[lo]*pmfB[K-lo] + pmfA[hi]*pmfB[K-hi]
				lo++
				hi--
			} else {
				break
			}
		}
	}

	if power > 1.0 {
		power = 1.0
	}
	if power < 0.0 {
		power = 0.0
	}
	return power
}

// RequiredRepeatsForPower computes the minimum runs_per_case per arm (n >= 1) such that the
// exact two-sided Fisher test at significance level alpha achieves statistical power >= targetPower
// when true arm pass rates are pA and pB (INF-05).
//
// Returns 0 if inputs are invalid (out of range, pA == pB) or no n <= 10000 reaches targetPower.
func RequiredRepeatsForPower(pA, pB, alpha, targetPower float64) int {
	if pA < 0 || pA > 1 || pB < 0 || pB > 1 || alpha <= 0 || alpha >= 1 || targetPower <= 0 || targetPower >= 1 {
		return 0
	}
	if math.Abs(pA-pB) < 1e-12 {
		return 0
	}

	// Exact linear search for small/medium sample sizes (covers almost all practical prompt A/B experiments).
	for n := 1; n <= powerLinearLimitN; n++ {
		if ExactFisherPower(n, pA, pB, alpha) >= targetPower {
			return n
		}
	}

	// Exponential bracket + binary search for very small effect sizes needing n > 200.
	lo := powerLinearLimitN
	hi := powerLinearLimitN * 2
	for hi <= powerMaxSearchN {
		if ExactFisherPower(hi, pA, pB, alpha) >= targetPower {
			break
		}
		lo = hi
		hi *= 2
	}
	if hi > powerMaxSearchN {
		hi = powerMaxSearchN
		if ExactFisherPower(hi, pA, pB, alpha) < targetPower {
			return 0
		}
	}

	for lo+1 < hi {
		mid := lo + (hi-lo)/2
		if ExactFisherPower(mid, pA, pB, alpha) >= targetPower {
			hi = mid
		} else {
			lo = mid
		}
	}

	// Guard against discrete Fisher power sawtooth right below hi by refining downward
	// until no smaller n within the sawtooth window achieves targetPower.
	best := hi
	for {
		foundLower := false
		start := best - powerSawtoothCheck
		if start < powerLinearLimitN+1 {
			start = powerLinearLimitN + 1
		}
		for n := start; n < best; n++ {
			if ExactFisherPower(n, pA, pB, alpha) >= targetPower {
				best = n
				foundLower = true
				break
			}
		}
		if !foundLower {
			break
		}
	}
	return best
}

func precomputeLogFactorials(maxN int) []float64 {
	lg := make([]float64, maxN+1)
	for i := 1; i <= maxN; i++ {
		v, _ := math.Lgamma(float64(i + 1))
		lg[i] = v
	}
	return lg
}

func logChooseFast(lg []float64, n, k int) float64 {
	if k < 0 || k > n {
		return math.Inf(-1)
	}
	return lg[n] - lg[k] - lg[n-k]
}

func binomialPMF(n int, p float64, lg []float64) []float64 {
	pmf := make([]float64, n+1)
	if p <= 0 {
		pmf[0] = 1.0
		return pmf
	}
	if p >= 1 {
		pmf[n] = 1.0
		return pmf
	}
	logP := math.Log(p)
	logQ := math.Log(1.0 - p)
	for k := 0; k <= n; k++ {
		logProb := logChooseFast(lg, n, k) + float64(k)*logP + float64(n-k)*logQ
		pmf[k] = math.Exp(logProb)
	}
	return pmf
}

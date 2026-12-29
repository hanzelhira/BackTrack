package search

import "math"

// Wilson is the 95% interval for a true rate after k hits in n runs. Unlike k/n ± error it behaves at the
// edges: 5/5 gives about 57–100%, not "100% ± 0".
func Wilson(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.96
	p, m := float64(k)/float64(n), float64(n)
	mid := (p + z*z/(2*m)) / (1 + z*z/m)
	half := z / (1 + z*z/m) * math.Sqrt(p*(1-p)/m+z*z/(4*m*m))
	return math.Max(0, mid-half), math.Min(1, mid+half)
}

type Decision int

const (
	Continue Decision = iota
	Real              // the bug happens at a meaningful rate
	Noise             // the hits, if any, look like judge error
)

// SPRT decides after each run whether to stop. H0: the "bug" shows 2% of the time (judge noise).
// H1: it shows at least 25%. 5% error either way.
func SPRT(k, n int) Decision {
	const p0, p1, alpha, beta = 0.02, 0.25, 0.05, 0.05
	llr := float64(k)*math.Log(p1/p0) + float64(n-k)*math.Log((1-p1)/(1-p0))
	switch {
	case llr >= math.Log((1-beta)/alpha):
		return Real
	case llr <= math.Log(beta/(1-alpha)):
		return Noise
	}
	return Continue
}

// RunsToSee is how many runs give a 95% chance of at least one hit at this rate.
func RunsToSee(rate float64) int {
	if rate >= 0.95 {
		return 1
	}
	if rate <= 0 {
		return math.MaxInt32
	}
	return int(math.Ceil(math.Log(0.05) / math.Log(1-rate)))
}

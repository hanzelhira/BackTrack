package confirm

import (
	"github.com/hanzelhira/BackTrack/pkg/verifykit/oracle"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/search"
)

type FixVerdict string

const (
	Fixed       FixVerdict = "fixed"
	StillBroken FixVerdict = "still reproduces"
	CantTell    FixVerdict = "can't tell"
)

// JudgeFix needs positive evidence: no hits, and enough runs that reached the screen and saw it working.
// Replays that diverged don't count as fixed.
func JudgeFix(runs []Run) FixVerdict {
	clean := 0
	for _, r := range runs {
		switch r.Outcome {
		case oracle.Reproduced:
			return StillBroken
		case oracle.Clean:
			clean++
		}
	}
	if len(runs) > 0 && clean >= Need(len(runs)) {
		return Fixed
	}
	return CantTell
}

// FixRuns is how many replays a fix needs: 5, or more for a flaky bug that 5 clean runs could miss.
func FixRuns(r *Rate) int {
	if r == nil || r.Hits == 0 {
		return 5
	}
	return max(5, search.RunsToSee(r.Value()))
}

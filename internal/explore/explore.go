// Package explore lets the driver model try the steps until a trace looks promising.
package explore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hanzelhira/BackTrack/internal/interpret"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/oracle"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

// ErrLooseCheck means the check sees the bug where it can't be.
var ErrLooseCheck = errors.New("bug check is too loose")

type Attempt struct {
	Actions []record.Action `json:"actions"`
	Verdict oracle.Verdict  `json:"verdict"`
	Viewer  string          `json:"viewer"`
	Error   string          `json:"error,omitempty"`
}

// Task is what the driver is asked to do. It gets the steps, not the bug, so it has no goal of "finding" it.
func Task(s interpret.Spec, tried []Attempt) string {
	var b strings.Builder
	b.WriteString("Carry out these steps in order, then stop. Do nothing else, even if something looks wrong on screen.\n")
	for i, st := range s.Steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, st.Text)
	}
	if n := len(tried); n > 0 {
		b.WriteString("An earlier try did only this and did not get far enough:\n")
		for _, a := range tried[n-1].Actions {
			fmt.Fprintf(&b, "- %s\n", a)
		}
	}
	out := []rune(b.String())
	return string(out[:min(len(out), 3900)]) // Verify's limit is 4000
}

// CheckStart is the first control: on the start screen the bug can't be showing yet.
func CheckStart(ctx context.Context, d session.Device, c oracle.Check) error {
	v, err := oracle.Judge(ctx, d, c)
	if err == nil && v.Outcome == oracle.Reproduced {
		err = fmt.Errorf("%w: it reports the bug on the start screen", ErrLooseCheck)
	}
	return err
}

// Run stops at the first attempt that shows the bug. Attempts that reached the right screen without the bug
// are kept too: a flaky bug can miss.
func Run(ctx context.Context, b *session.Broker, url string, s interpret.Spec, c oracle.Check, attempts int, log func(string, ...any)) ([]Attempt, error) {
	var tried []Attempt
	for i := range attempts {
		var a Attempt
		err := b.With(ctx, url, func(d session.Device) error {
			a.Viewer = d.ViewerURL()
			log("attempt %d: %s", i+1, a.Viewer)
			if i == 0 {
				if err := CheckStart(ctx, d, c); err != nil {
					return err
				}
			}
			var retryHint []Attempt
			if len(tried) > 0 && tried[len(tried)-1].Verdict.Outcome == oracle.Inconclusive {
				retryHint = tried
			}
			var err error
			if a.Actions, err = d.Drive(ctx, Task(s, retryHint)); err != nil {
				return err
			}
			a.Verdict, err = oracle.Judge(ctx, d, c)
			return err
		})
		if errors.Is(err, ErrLooseCheck) || errors.Is(err, session.ErrBudget) || ctx.Err() != nil {
			return tried, err
		}
		if err != nil {
			a.Error = err.Error()
			a.Verdict.Outcome = oracle.Inconclusive
		}
		log("attempt %d: %d actions, %s %s", i+1, len(a.Actions), a.Verdict.Outcome, a.Error)
		tried = append(tried, a)
		if a.Verdict.Outcome == oracle.Reproduced {
			break
		}
	}
	return tried, nil
}

// Best picks the trace worth confirming: one that showed the bug, else one that reached the screen.
func Best(tried []Attempt) ([]record.Action, bool) {
	for _, want := range []oracle.Outcome{oracle.Reproduced, oracle.Clean} {
		for _, a := range tried {
			if a.Verdict.Outcome == want && len(a.Actions) > 0 {
				return a.Actions, true
			}
		}
	}
	return nil, false
}

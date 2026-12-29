// Package confirm measures how often a trace shows the bug, using fresh sessions and no model driving.
package confirm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/oracle"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/replay"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/search"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

type Run struct {
	Outcome    oracle.Outcome `json:"outcome"`
	Reasons    []string       `json:"reasons,omitempty"`
	Error      string         `json:"error,omitempty"` // divergence or infrastructure
	Viewer     string         `json:"viewer,omitempty"`
	Screenshot string         `json:"screenshot,omitempty"`
}

type Rate struct {
	Hits int     `json:"hits"`
	Runs int     `json:"runs"`
	Low  float64 `json:"low"` // 95% Wilson interval
	High float64 `json:"high"`
}

func (r Rate) String() string {
	return fmt.Sprintf("%d/%d (95%% interval %.0f–%.0f%%)", r.Hits, r.Runs, r.Low*100, r.High*100)
}

func (r Rate) Value() float64 {
	if r.Runs == 0 {
		return 0
	}
	return float64(r.Hits) / float64(r.Runs)
}

func Summarize(runs []Run) Rate {
	r := Rate{Runs: len(runs)}
	for _, x := range runs {
		if x.Outcome == oracle.Reproduced {
			r.Hits++
		}
	}
	r.Low, r.High = search.Wilson(r.Hits, r.Runs)
	return r
}

type Runner struct {
	Broker    *session.Broker
	URL       string
	Check     oracle.Check
	Tolerance float64
	ShotDir   string // save each run's last screen here; empty saves nothing
	Log       func(string, ...any)

	mu    sync.Mutex
	shots int
}

// Once replays and judges one time. A diverged or broken run is Inconclusive, never Clean.
func (r *Runner) Once(ctx context.Context, trace []record.Action) (Run, error) {
	var out Run
	err := r.Broker.With(ctx, r.URL, func(d session.Device) error {
		out.Viewer = d.ViewerURL()
		if err := replay.Run(ctx, d, trace, r.Tolerance); err != nil {
			return err
		}
		v, err := oracle.Judge(ctx, d, r.Check)
		out.Outcome, out.Reasons = v.Outcome, v.Reasons
		if err != nil {
			return err
		}
		if r.ShotDir == "" {
			return nil
		}
		png, err := d.Screenshot(ctx)
		if err != nil {
			return err
		}
		r.mu.Lock()
		r.shots++
		name := filepath.Join(r.ShotDir, fmt.Sprintf("run-%02d-%s.png", r.shots, v.Outcome))
		r.mu.Unlock()
		out.Screenshot = filepath.Base(name)
		return errors.Join(os.MkdirAll(r.ShotDir, 0o755), os.WriteFile(name, png, 0o600))
	})
	if ctx.Err() != nil || errors.Is(err, session.ErrBudget) {
		if out.Outcome == "" {
			out.Outcome = oracle.Inconclusive
		}
		return out, err
	}
	if err != nil {
		out.Outcome, out.Error = oracle.Inconclusive, err.Error()
	}
	r.Log("  %s %s %s", out.Outcome, out.Viewer, out.Error)
	return out, nil
}

// Many replays n times. The broker decides how many run at once.
func (r *Runner) Many(ctx context.Context, trace []record.Action, n int) ([]Run, error) {
	runs, errs := make([]Run, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); runs[i], errs[i] = r.Once(ctx, trace) }()
	}
	wg.Wait()
	var done []Run
	for i := range runs {
		if errs[i] == nil {
			done = append(done, runs[i])
		}
	}
	return done, errors.Join(errs...)
}

type Status string

const (
	Confirmed     Status = "confirmed"      // at least 80% of runs
	Intermittent  Status = "intermittent"   // real, but below 80%
	NotReproduced Status = "not_reproduced" // includes "not enough evidence"
)

// Need is how many of n runs must show the bug: 4 of 5.
func Need(n int) int { return (4*n + 4) / 5 }

// Confirm runs n replays. If the bug shows too rarely to confirm, it keeps going up to flakyMax runs, one
// at a time, until SPRT can say "real but flaky" or "noise".
func (r *Runner) Confirm(ctx context.Context, trace []record.Action, n, flakyMax int) (Status, []Run, error) {
	runs, err := r.Many(ctx, trace, n)
	if err != nil {
		return NotReproduced, runs, err
	}
	for {
		rate := Summarize(runs)
		if rate.Hits >= Need(rate.Runs) {
			return Confirmed, runs, nil
		}
		usable := 0
		for _, x := range runs {
			if x.Outcome != oracle.Inconclusive {
				usable++
			}
		}
		// Replays that never got there say nothing about the bug, so more of them won't help.
		if usable == 0 {
			return NotReproduced, runs, nil
		}
		switch search.SPRT(rate.Hits, usable) {
		case search.Real:
			return Intermittent, runs, nil
		case search.Noise:
			return NotReproduced, runs, nil
		}
		if len(runs) >= flakyMax {
			return NotReproduced, runs, nil
		}
		next, err := r.Once(ctx, trace)
		if err != nil {
			return NotReproduced, runs, err
		}
		runs = append(runs, next)
	}
}

// Minimize cuts the trace with ddmin. rate decides how often to retry each cut before calling the bug gone.
func (r *Runner) Minimize(ctx context.Context, trace []record.Action, rate float64) ([]record.Action, error) {
	tries := search.RunsToSee(rate)
	failed := map[string]bool{} // ddmin can propose the same cut twice; sessions cost money
	return search.DDMin(ctx, record.WithoutHashes(trace), func(cut []record.Action) (bool, error) {
		key := fmt.Sprintf("%+v", cut)
		if failed[key] {
			return false, nil
		}
		r.Log("minimize: trying %d of %d actions", len(cut), len(trace))
		for range tries {
			run, err := r.Once(ctx, cut)
			if err != nil {
				return false, err
			}
			if run.Outcome == oracle.Reproduced {
				return true, nil
			}
			if run.Outcome == oracle.Inconclusive {
				break // the cut removed something needed to get there
			}
		}
		failed[key] = true
		return false, nil
	})
}

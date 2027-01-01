package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/hanzelhira/BackTrack/internal/confirm"
	"github.com/hanzelhira/BackTrack/internal/explore"
	"github.com/hanzelhira/BackTrack/internal/handoff"
	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/internal/interpret"
	"github.com/hanzelhira/BackTrack/internal/oraclebuild"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/models"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/oracle"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

type Pipeline struct {
	Config       Config
	Opener       session.Opener
	Investigator models.Investigator
	OutDir       string // empty writes no files
	Log          func(string, ...any)
}

func (p Pipeline) shots(dir ...string) string {
	if p.OutDir == "" {
		return ""
	}
	return filepath.Join(append([]string{p.OutDir}, dir...)...)
}

// Run always writes a handoff once it has a spec, including when the bug didn't reproduce or it was cut short.
func (p Pipeline) Run(ctx context.Context, report intake.Report) (res handoff.Result, err error) {
	res = handoff.Result{Status: confirm.NotReproduced, Report: report, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	b := p.Config.Budget

	p.Log("reading the report")
	if res.Spec, err = interpret.Interpret(ctx, p.Investigator, report, p.Config.Flows); err != nil {
		return res, err
	}
	for _, d := range res.Spec.Dropped {
		p.Log("step not run: %s", d)
	}
	check, err := oraclebuild.Build(ctx, p.Investigator, res.Spec)
	if err != nil {
		return res, err
	}
	res.Repro = handoff.Repro{Version: 1, Name: res.Spec.Summary, URL: p.Config.URL, Platform: p.Config.Platform, Check: check}
	broker := session.NewBroker(p.Opener, b.Sessions, b.Parallel)
	defer func() {
		res.Sessions = broker.Used()
		if err != nil && res.Note == "" {
			res.Note = "Stopped early: " + err.Error()
		}
		if p.OutDir != "" {
			err = errors.Join(err, handoff.Write(p.OutDir, res))
		}
	}()

	res.Attempts, err = explore.Run(ctx, broker, p.Config.URL, res.Spec, check, b.Attempts, p.Log)
	if err != nil {
		return res, err
	}
	trace, ok := explore.Best(res.Attempts)
	if !ok {
		res.Note = "No attempt reached the state where the bug could show."
		return res, nil
	}

	runner := &confirm.Runner{Broker: broker, URL: p.Config.URL, Check: check, Tolerance: b.HashTolerance, ShotDir: p.shots("runs"), Log: p.Log}
	p.Log("confirming %d actions", len(trace))
	status, runs, err := runner.Confirm(ctx, trace, b.ConfirmRuns, b.FlakyRuns)
	res.Runs, res.Repro.Actions = runs, trace
	if err != nil {
		return res, err
	}
	rate := confirm.Summarize(runs)
	p.Log("%s: %s", status, rate)
	if status == confirm.NotReproduced {
		res.Note = "The best trace did not show the bug often enough to call it real."
		return res, nil
	}

	if p.Config.ControlURL != "" {
		p.Log("control: same trace on the known-good build")
		control := &confirm.Runner{Broker: broker, URL: p.Config.ControlURL, Check: check, Tolerance: 1, Log: p.Log}
		run, err := control.Once(ctx, trace)
		if err != nil {
			return res, err
		}
		if run.Outcome == oracle.Reproduced {
			res.Note = "The check also reports the bug on the known-good build, so it can't be trusted."
			return res, fmt.Errorf("%w: it reports the bug on the known-good build", explore.ErrLooseCheck)
		}
	}
	res.Status, res.Repro.Rate = status, &rate

	// From here the bug is established. Failing to shorten the trace must not lose it.
	runner.ShotDir = ""
	short, minErr := runner.Minimize(ctx, trace, rate.Value())
	if len(short) < len(trace) {
		runner.ShotDir = p.shots("runs", "minimal")
		p.Log("confirming the %d-action version", len(short))
		again, shortRuns, err := runner.Confirm(ctx, short, b.ConfirmRuns, b.FlakyRuns)
		if err != nil {
			minErr = errors.Join(minErr, err)
		} else if again == status || again == confirm.Confirmed {
			for i := range shortRuns {
				if shortRuns[i].Screenshot != "" {
					shortRuns[i].Screenshot = "minimal/" + shortRuns[i].Screenshot
				}
			}
			r := confirm.Summarize(shortRuns)
			res.Status, res.Runs, res.Repro.Actions, res.Repro.Rate = again, shortRuns, short, &r
			res.Minimal = minErr == nil
		} else {
			res.Note = "A shorter trace was found but did not confirm, so this is the original one."
		}
	} else {
		res.Minimal = minErr == nil
	}
	if minErr != nil {
		res.Note = "Minimizing stopped early: " + minErr.Error()
		p.Log("%s", res.Note)
	}
	return res, nil
}

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/hanzelhira/BackTrack/internal/handoff"
	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/internal/pipeline"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/models"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
)

// sessions is above the usual cap of 40 because the race bug needs 42 to finish minimizing.
const sessions = 60

// Session is one opened session, as the page plays it back.
type Session struct {
	Phase   string          `json:"phase"` // attempt, confirm, control, minimize or final
	Cut     int             `json:"cut"`   // minimize only: which shorter version this is, from 1
	URL     string          `json:"url"`
	Actions []record.Action `json:"actions"`
	Screens []int           `json:"screens"` // indexes into Run.Screens: the start, then after each action
	Outcome string          `json:"outcome"`
}

type Run struct {
	Bug      string         `json:"bug"`
	Error    string         `json:"error,omitempty"`
	Sessions []Session      `json:"sessions"`
	Screens  [][]string     `json:"screens"`
	Result   handoff.Result `json:"result"`
}

// play runs the pipeline on the simulated shop and records every session.
func play(ctx context.Context, cfg pipeline.Config, bug string, report intake.Report, shop *fake.Shop, inv models.Investigator) Run {
	run := Run{Bug: bug}
	if bug != "" {
		cfg.URL += "?bug=" + bug
	}
	cfg.Budget.Sessions, cfg.Budget.Parallel = sessions, 1 // one at a time keeps the seeded race repeatable
	var mu sync.Mutex                                      // a verdict can be logged after the next session has already opened
	seen := map[string]int{}
	shop.OnScreen = func(id int, url string, a *record.Action, lines []string) {
		mu.Lock()
		defer mu.Unlock()
		if a == nil {
			run.Sessions = append(run.Sessions, Session{URL: url})
		}
		s := &run.Sessions[id-1]
		if a != nil {
			clean := *a
			clean.ScreenHash = ""
			s.Actions = append(s.Actions, clean)
		}
		key := strings.Join(lines, "\n")
		if _, ok := seen[key]; !ok {
			seen[key] = len(run.Screens)
			run.Screens = append(run.Screens, lines)
		}
		s.Screens = append(s.Screens, seen[key])
	}
	phase, cut := "attempt", 0
	logf := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasPrefix(format, "confirming the"):
			phase = "final"
		case strings.HasPrefix(format, "confirming"):
			phase = "confirm"
		case strings.HasPrefix(format, "control"):
			phase = "control"
		case strings.HasPrefix(format, "minimize"):
			phase = "minimize"
			cut++
		case strings.HasPrefix(format, "  %s"): // a replay was judged
			var id int
			if _, err := fmt.Sscanf(fmt.Sprint(args[1]), "fake://session/%d", &id); err != nil {
				return // left without a verdict, which is reported below
			}
			s := &run.Sessions[id-1]
			s.Phase, s.Outcome = phase, fmt.Sprint(args[0])
			if phase == "minimize" {
				s.Cut = cut
			}
		}
	}
	var err error
	run.Result, err = pipeline.Pipeline{Config: cfg, Opener: shop, Investigator: inv, Log: logf}.Run(ctx, report)
	if err != nil {
		run.Error = err.Error()
	}
	for i, a := range run.Result.Attempts {
		run.Sessions[i].Phase, run.Sessions[i].Outcome = "attempt", string(a.Verdict.Outcome)
	}
	return run
}

// complete reports whether every session got a verdict, as they all do when a run ends without an error.
func (r Run) complete() error {
	if r.Error != "" {
		return errors.New(r.Error)
	}
	for i, s := range r.Sessions {
		if s.Phase == "" || s.Outcome == "" {
			return fmt.Errorf("session %d has no verdict; did the pipeline's log lines change?", i+1)
		}
	}
	return nil
}

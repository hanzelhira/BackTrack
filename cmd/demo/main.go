// Command demo runs the real pipeline on the simulated shop and writes one HTML page that plays the runs back.
// It opens no Revyl session and calls no model: the driver, the report reader and the judge are scripted.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/hanzelhira/BackTrack/internal/handoff"
	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/internal/pipeline"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/models"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/oracle"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
)

//go:embed page.html
var page []byte

// sessions is above the usual cap of 40 because the race bug needs 42 to finish minimizing.
const sessions = 60

// What the scripted driver does: a first try that never applies the coupon, then a messy one that does.
var (
	mug    = record.Action{Kind: "tap", Target: "Add Mug to cart"}
	shirt  = record.Action{Kind: "tap", Target: "Add T-shirt to cart"}
	scroll = record.Action{Kind: "swipe", Direction: "up"}
	typo   = record.Action{Kind: "type", Target: "Coupon code", Text: "SAVE"}
	code   = record.Action{Kind: "type", Target: "Coupon code", Text: "SAVE10"}
	apply  = record.Action{Kind: "tap", Target: "Apply coupon"}
	script = [][]record.Action{{mug, shirt}, {scroll, mug, typo, apply, scroll, shirt, code, scroll, apply, scroll}}
)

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
	Sessions []Session      `json:"sessions"`
	Screens  [][]string     `json:"screens"`
	Result   handoff.Result `json:"result"`
}

func main() {
	out := flag.String("out", filepath.Join("out", "demo.html"), "page to write")
	flag.Parse()
	var runs []Run
	for _, bug := range []string{"total", "banner", "race"} {
		r, err := play(bug)
		if err != nil {
			log.Fatalf("%s: %v", bug, err)
		}
		fmt.Printf("%s: %s, %d steps, %d sessions\n", bug, r.Result.Status, len(r.Result.Repro.Actions), len(r.Sessions))
		runs = append(runs, r)
	}
	data, err := json.Marshal(runs) // escapes <, > and &, so report text can't end the script tag
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, bytes.Replace(page, []byte("/*RUNS*/[]"), data, 1), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println("open", *out)
}

func play(bug string) (Run, error) {
	run := Run{Bug: bug}
	cfg, err := pipeline.LoadConfig("backtrack.yaml")
	if err != nil {
		return run, err
	}
	cfg.URL += "?bug=" + bug
	cfg.Budget.Sessions, cfg.Budget.Parallel = sessions, 1 // one at a time keeps the seeded race repeatable
	report, err := intake.FromFiles(filepath.Join("bench", "reports", bug+"-clear.md"), "")
	if err != nil {
		return run, err
	}
	known, err := handoff.Load(filepath.Join("bench", "cases", bug+".json"))
	if err != nil {
		return run, err
	}
	dir, err := os.MkdirTemp("", "backtrack-demo")
	if err != nil {
		return run, err
	}
	defer os.RemoveAll(dir)

	var mu sync.Mutex // a verdict can be logged after the next session has already opened
	seen := map[string]int{}
	shop := &fake.Shop{Script: script, OnScreen: func(id int, url string, a *record.Action, lines []string) {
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
	}}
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
	run.Result, err = pipeline.Pipeline{Config: cfg, Opener: shop, Investigator: reader(bug, known.Check), OutDir: dir, Log: logf}.
		Run(context.Background(), report)
	if err != nil {
		return run, err
	}
	for i, a := range run.Result.Attempts {
		run.Sessions[i].Phase, run.Sessions[i].Outcome = "attempt", string(a.Verdict.Outcome)
	}
	for i, s := range run.Sessions {
		if s.Phase == "" || s.Outcome == "" {
			return run, fmt.Errorf("session %d has no verdict; did the pipeline's log lines change?", i+1)
		}
	}
	return run, nil
}

// reader stands in for the model that reads the report: a fixed spec, then the hand-written bug check.
func reader(bug string, c oracle.Check) models.Investigator {
	return models.Func(func(system, user string) (string, error) {
		var v any
		if strings.Contains(system, "reproduction specs") {
			step := func(text, flow string) map[string]string {
				return map[string]string{"text": text, "flow": flow, "source": "reported"}
			}
			v = map[string]any{
				"summary": map[string]string{
					"total":  "SAVE10 takes too much off the total",
					"banner": "A valid coupon shows an error banner",
					"race":   "The total sometimes ignores the coupon",
				}[bug],
				"steps": []any{step("Add Mug to cart", "add_to_cart"), step("Add T-shirt to cart", "add_to_cart"), step("Type SAVE10 and click Apply coupon", "apply_coupon")},
			}
		} else {
			a := map[string]string{"reached": c.Reached, "primary": c.Primary, "counter": c.Counter}
			if c.Value != nil {
				a["value_question"], a["value_bug"], a["value_good"] = c.Value.Question, c.Value.Bug, c.Value.Good
			}
			v = a
		}
		b, err := json.Marshal(v)
		return string(b), err
	})
}

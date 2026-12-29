package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hanzelhira/BackTrack/internal/confirm"
	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

// bench runs each report against its seeded bug, then replays the result on the healthy shop. A repro only
// scores if it shows the bug on the buggy build and not on the healthy one. Models never see bugs.yaml.
func (a *app) bench(ctx context.Context) (int, error) {
	var truth struct {
		Bugs []struct {
			ID    string `yaml:"id"`
			Param string `yaml:"url_param"`
		} `yaml:"bugs"`
	}
	data, err := os.ReadFile("bench/bugs.yaml")
	if err != nil {
		return 3, err
	}
	if err := yaml.Unmarshal(data, &truth); err != nil {
		return 3, err
	}
	reports, err := filepath.Glob("bench/reports/*.md")
	if err != nil || len(reports) == 0 {
		return 3, errors.New("no reports in bench/reports")
	}
	if err := a.gate(fmt.Sprintf("up to %d (%d reports)", len(reports)*(a.cfg.Budget.Sessions+5), len(reports))); err != nil {
		return 3, err
	}
	healthy, _, _ := strings.Cut(a.cfg.URL, "?")
	pass := 0
	var table strings.Builder
	for _, path := range reports {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		id, _, _ := strings.Cut(name, "-")
		param := ""
		for _, b := range truth.Bugs {
			if b.ID == id {
				param = b.Param
			}
		}
		if param == "" {
			return 3, fmt.Errorf("%s: no bug %q in bugs.yaml", path, id)
		}
		r, err := intake.FromFiles(path, "")
		if err != nil {
			return 3, err
		}
		r.Source = "bench report" // the file name would give the answer away
		one := *a
		one.cfg.URL, one.cfg.ControlURL, one.out = healthy+param, "", a.outDir("bench-"+name)
		res, _, err := one.reproduce(ctx, r, name)
		if ctx.Err() != nil {
			return 3, ctx.Err()
		}
		score, sessions := "miss", res.Sessions
		if err != nil {
			score = "error"
			log.Printf("%s: %v", name, err)
		} else if res.Status != confirm.NotReproduced {
			b := session.NewBroker(a.revyl(healthy, nil), 5, a.cfg.Budget.Parallel)
			runs, err := a.replays(ctx, b, res.Repro, healthy, "", 5)
			sessions += b.Used()
			if score = "false alarm"; err == nil && confirm.JudgeFix(runs) == confirm.Fixed {
				score = "pass"
				pass++
			}
		}
		fmt.Fprintf(&table, "| %s | %s | %s | %s | %d | %d |\n", name, score, res.Status, confirm.Summarize(res.Runs), len(res.Repro.Actions), sessions)
	}
	fmt.Printf("\ndriver %s, investigator %s\n\n| report | score | status | rate | steps | sessions |\n|---|---|---|---|---|---|\n%s\n%d/%d passed\n",
		a.cfg.Models.Driver, a.cfg.Models.Investigator, table.String(), pass, len(reports))
	return 0, nil
}

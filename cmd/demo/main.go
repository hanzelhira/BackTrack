//go:build !js

// Command demo writes a web page that runs BackTrack on the simulated shop. It opens no Revyl session.
//
// The page starts with three recorded examples, whose driver and report reader are scripted. Hosted on claude.ai, it
// also runs reports people type in: this same package, built for the browser (main_js.go), with Claude as the model.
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
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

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

func main() {
	out := flag.String("out", filepath.Join("out", "demo"), "folder to write")
	flag.Parse()
	if err := write(*out); err != nil {
		log.Fatal(err)
	}
	fmt.Println("open", filepath.Join(*out, "index.html"))
}

func write(out string) error {
	var runs []Run
	for _, bug := range []string{"total", "banner", "race"} {
		r, err := example(bug)
		if err != nil {
			return fmt.Errorf("%s: %w", bug, err)
		}
		fmt.Printf("%s: %s, %d steps, %d sessions\n", bug, r.Result.Status, len(r.Result.Repro.Actions), len(r.Sessions))
		runs = append(runs, r)
	}
	cfg, err := pipeline.LoadConfig("backtrack.yaml")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	html := page
	for mark, v := range map[string]any{"/*RUNS*/[]": runs, "/*CONFIG*/{}": cfg} {
		b, err := json.Marshal(v) // escapes <, > and &, so report text can't end the script tag
		if err != nil {
			return err
		}
		html = bytes.Replace(html, []byte(mark), b, 1)
	}
	if err := os.WriteFile(filepath.Join(out, "index.html"), html, 0o644); err != nil {
		return err
	}
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(out, "backtrack.wasm"), "./cmd/demo")
	build.Env, build.Stderr = append(os.Environ(), "GOOS=js", "GOARCH=wasm"), os.Stderr
	if err := build.Run(); err != nil {
		return err
	}
	glue, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "wasm_exec.js"), glue, 0o644)
}

// example records one of the three planted bugs with everything scripted, so it needs no model.
func example(bug string) (Run, error) {
	cfg, err := pipeline.LoadConfig("backtrack.yaml")
	if err != nil {
		return Run{}, err
	}
	report, err := intake.FromFiles(filepath.Join("bench", "reports", bug+"-clear.md"), "")
	if err != nil {
		return Run{}, err
	}
	known, err := handoff.Load(filepath.Join("bench", "cases", bug+".json"))
	if err != nil {
		return Run{}, err
	}
	run := play(context.Background(), cfg, bug, report, &fake.Shop{Script: script}, reader(bug, known.Check))
	return run, run.complete()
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

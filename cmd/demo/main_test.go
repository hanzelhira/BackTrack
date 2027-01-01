//go:build !js

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/internal/pipeline"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
)

// The page is only honest if every recorded session is there with its verdict.
func TestPlayRecordsEverySession(t *testing.T) {
	t.Chdir("../..")
	for bug, steps := range map[string]int{"total": 4, "banner": 2, "race": 4} {
		r, err := example(bug)
		if err != nil {
			t.Fatal(bug, err)
		}
		if len(r.Sessions) != r.Result.Sessions || len(r.Result.Repro.Actions) != steps || !r.Result.Minimal {
			t.Errorf("%s: %d sessions recorded, %d used, %d steps", bug, len(r.Sessions), r.Result.Sessions, len(r.Result.Repro.Actions))
		}
		for i, s := range r.Sessions {
			// Verdicts must sit on the session they came from: only the finished screen can show the bug.
			last := strings.Join(r.Screens[s.Screens[len(s.Screens)-1]], "\n")
			sign := map[string]string{"total": "Total $25.92", "banner": "Something went wrong", "race": "Total $32.00"}[bug]
			shows := strings.Contains(last, "SAVE10 applied") && strings.Contains(last, sign)
			if shows != (s.Outcome == "reproduced") {
				t.Errorf("%s session %d: verdict %s doesn't match its last screen", bug, i+1, s.Outcome)
			}
			if len(s.Screens) != len(s.Actions)+1 {
				t.Errorf("%s session %d: %d screens for %d actions", bug, i+1, len(s.Screens), len(s.Actions))
			}
		}
	}
}

// A typed report goes through the same pipeline, with a model answering. Here the answers are canned.
func TestTypedReport(t *testing.T) {
	t.Chdir("../..")
	cfg, err := pipeline.LoadConfig("backtrack.yaml")
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	ask := func(stage, prompt string) (string, error) {
		switch stage {
		case "read":
			return `{"summary":"Error on a valid coupon","steps":[{"text":"Apply SAVE10","flow":"apply_coupon","source":"reported"}]}`, nil
		case "check":
			if checks++; checks == 1 { // vague, so it must be sent back once
				return `{"reached":"the coupon worked","primary":"an error shows","counter":"no error"}`, nil
			}
			return `{"reached":"The text \"SAVE10 applied\" is visible","primary":"The text \"[alert]\" is visible","counter":"The text \"[alert]\" is not visible"}`, nil
		}
		return `{"actions":[{"kind":"tap","target":"Add Mug to cart"},{"kind":"type","target":"Coupon code","text":"SAVE10"},{"kind":"tap","target":"Apply coupon"},{"kind":"tap","target":"Delete account"}]}`, nil
	}
	for bug, want := range map[string]string{"banner": "confirmed", "total": "not_reproduced"} {
		checks = 0
		r := play(context.Background(), cfg, bug, intake.Report{Text: "coupon throws an error"}, &fake.Shop{Driver: driver(ask)}, investigator{ask})
		if err := r.complete(); err != nil || string(r.Result.Status) != want || checks != 2 {
			t.Errorf("%s: %s, want %s, %d checks, %v", bug, r.Result.Status, want, checks, err)
		}
		if bug == "banner" && len(r.Result.Repro.Actions) != 2 {
			t.Errorf("not minimal: %v", r.Result.Repro.Actions)
		}
	}
}

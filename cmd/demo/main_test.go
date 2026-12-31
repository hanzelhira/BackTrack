package main

import "testing"

// The page is only honest if every recorded session is there with its verdict.
func TestPlayRecordsEverySession(t *testing.T) {
	t.Chdir("../..")
	for bug, steps := range map[string]int{"total": 4, "banner": 2, "race": 4} {
		r, err := play(bug)
		if err != nil {
			t.Fatal(bug, err)
		}
		if len(r.Sessions) != r.Result.Sessions || len(r.Result.Repro.Actions) != steps || !r.Result.Minimal {
			t.Errorf("%s: %d sessions recorded, %d used, %d steps", bug, len(r.Sessions), r.Result.Sessions, len(r.Result.Repro.Actions))
		}
		for i, s := range r.Sessions {
			if len(s.Screens) != len(s.Actions)+1 {
				t.Errorf("%s session %d: %d screens for %d actions", bug, i+1, len(s.Screens), len(s.Actions))
			}
		}
	}
}

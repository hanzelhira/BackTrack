package main

import (
	"strings"
	"testing"
)

// Nothing may open a billable session by accident.
func TestEveryCommandNeedsLive(t *testing.T) {
	t.Chdir("../..")
	for _, args := range [][]string{
		{"smoke"}, {"run", "--report", "bench/reports/total-clear.md"}, {"replay", "bench/cases/total.json"},
		{"bisect", "bench/cases/total.json", "--urls", "go.mod"}, {"bench"},
	} {
		if _, err := run(args); err == nil || !strings.Contains(err.Error(), "--live") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

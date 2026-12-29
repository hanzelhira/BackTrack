// Package oracle decides whether the bug is on screen. It only ever talks to the judge, never the driver.
package oracle

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

// Check says how we know the error state was reached.
type Check struct {
	Reached string `json:"reached" yaml:"reached"` // true when we got far enough for the bug to show, bug or not
	Primary string `json:"primary" yaml:"primary"` // true only when the bug is showing
	Counter string `json:"counter" yaml:"counter"` // true only when the app behaved correctly
	// Value, if set, reads one value and compares it in code, which is steadier than asking about numbers.
	Value *Value `json:"value,omitempty" yaml:"value,omitempty"`
}

type Value struct {
	Question string `json:"question" yaml:"question"`
	Bug      string `json:"bug" yaml:"bug"`
	Good     string `json:"good" yaml:"good"`
}

func (c Check) Valid() error {
	if strings.TrimSpace(c.Reached) == "" || strings.TrimSpace(c.Primary) == "" || strings.TrimSpace(c.Counter) == "" {
		return errors.New("bug check needs reached, primary and counter statements")
	}
	if v := c.Value; v != nil && (v.Question == "" || v.Bug == "" || v.Good == "" || normal(v.Bug) == normal(v.Good)) {
		return errors.New("bug check value needs a question and different bug and good values")
	}
	return nil
}

type Outcome string

const (
	Reproduced   Outcome = "reproduced"
	Clean        Outcome = "clean"        // reached the state and the app behaved
	Inconclusive Outcome = "inconclusive" // never reached it, or the answers contradict each other
)

type Verdict struct {
	Outcome Outcome  `json:"outcome"`
	Reasons []string `json:"reasons"`
}

func Judge(ctx context.Context, d session.Device, c Check) (Verdict, error) {
	var v Verdict
	ask := func(name, statement string) (bool, error) {
		ok, why, err := d.Validate(ctx, statement)
		v.Reasons = append(v.Reasons, fmt.Sprintf("%s=%t: %s", name, ok, why))
		return ok, err
	}
	reached, err := ask("reached", c.Reached)
	if err != nil {
		return v, err
	}
	if !reached {
		v.Outcome = Inconclusive
		return v, nil
	}
	primary, err := ask("primary", c.Primary)
	if err != nil {
		return v, err
	}
	counter, err := ask("counter", c.Counter)
	if err != nil {
		return v, err
	}
	bug, good := primary && !counter, counter && !primary
	if c.Value != nil {
		got, err := d.Extract(ctx, c.Value.Question)
		if err != nil {
			return v, err
		}
		v.Reasons = append(v.Reasons, fmt.Sprintf("value=%q (bug %q, good %q)", got, c.Value.Bug, c.Value.Good))
		bug = bug && normal(got) == normal(c.Value.Bug)
		good = good && normal(got) == normal(c.Value.Good)
	}
	switch {
	case bug:
		v.Outcome = Reproduced
	case good:
		v.Outcome = Clean
	default:
		v.Outcome = Inconclusive
	}
	return v, nil
}

// normal ignores case, spaces, currency signs and thousands separators.
func normal(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(" \t\n$€£,", r) {
			return -1
		}
		return r
	}, strings.ToLower(strings.Trim(strings.TrimSpace(s), ".")))
}

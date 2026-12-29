// Package pipeline runs report to handoff.
package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/hanzelhira/BackTrack/internal/interpret"
)

type Config struct {
	URL        string           `yaml:"url"`         // build where the bug was reported
	ControlURL string           `yaml:"control_url"` // optional build known to work
	Platform   string           `yaml:"platform"`    // web, ios or android
	AppID      string           `yaml:"app_id"`
	BundleID   string           `yaml:"bundle_id"`
	Models     Models           `yaml:"models"`
	Budget     Budget           `yaml:"budget"`
	Flows      []interpret.Flow `yaml:"flows"`
}

type Models struct {
	Driver       string `yaml:"driver"`
	Investigator string `yaml:"investigator"`
}

type Budget struct {
	Sessions      int     `yaml:"sessions"` // hard cap for one command
	Parallel      int     `yaml:"parallel"`
	Attempts      int     `yaml:"attempts"`
	MaxTurns      int     `yaml:"max_turns"`
	ConfirmRuns   int     `yaml:"confirm_runs"`
	FlakyRuns     int     `yaml:"flaky_runs"`
	Minutes       int     `yaml:"minutes"`
	HashTolerance float64 `yaml:"hash_tolerance"`
}

func Defaults() Config {
	return Config{
		Platform: "web",
		Models:   Models{Driver: "anthropic/claude-sonnet-5-5", Investigator: "anthropic/claude-sonnet-5-5"},
		Budget:   Budget{Sessions: 40, Parallel: 3, Attempts: 3, MaxTurns: 20, ConfirmRuns: 5, FlakyRuns: 20, Minutes: 45, HashTolerance: 0.15},
	}
}

func LoadConfig(path string) (Config, error) {
	c := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.Validate()
}

func (c Config) Validate() error {
	b := c.Budget
	if b.Sessions < 1 || b.Parallel < 1 || b.Attempts < 1 || b.MaxTurns < 1 || b.ConfirmRuns < 5 || b.Minutes < 1 {
		return errors.New("budget values must be positive, and confirm_runs at least 5")
	}
	switch c.Platform {
	case "web":
		if u, err := url.Parse(c.URL); err != nil || u.Scheme != "https" || u.Host == "" {
			return fmt.Errorf("url %q must be public https", c.URL)
		}
	case "ios", "android":
		if (c.AppID == "") == (c.BundleID == "") {
			return errors.New("ios and android need exactly one of app_id and bundle_id")
		}
	default:
		return fmt.Errorf("platform %q: use web, ios or android", c.Platform)
	}
	return nil
}

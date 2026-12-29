// Command backtrack turns a bug report into a confirmed, minimal, replayable repro.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	verify "github.com/RevylAI/verify/go"

	"github.com/hanzelhira/BackTrack/internal/confirm"
	"github.com/hanzelhira/BackTrack/internal/handoff"
	"github.com/hanzelhira/BackTrack/internal/intake"
	"github.com/hanzelhira/BackTrack/internal/pipeline"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/models"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/search"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

const usage = `backtrack: bug report in, replayable repro out

  backtrack smoke  --live                              open one session, screenshot, close
  backtrack run    --report bug.md --live              report to handoff
                   --issue owner/repo#12 --live        same, from a GitHub issue
  backtrack replay repro.json [--url URL] --live       0 = fixed, 1 = still reproduces, 2 = can't tell
  backtrack bisect repro.json --urls urls.txt --live   first bad build, from URLs listed oldest first
  backtrack bench  --live                              every report in bench/reports, scored on bench/bugs.yaml

Everything opens billable Revyl sessions, so nothing runs without --live. Without it you see the plan.
Common flags: --config backtrack.yaml, --sessions N (hard cap).
`

type app struct {
	fs                                         *flag.FlagSet
	config, url, report, telemetry, issue, out string
	urls                                       string
	live                                       bool
	sessions, runs                             int
	cfg                                        pipeline.Config
}

func main() {
	log.SetFlags(log.Ltime)
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		if code == 0 {
			code = 3
		}
	}
	os.Exit(code)
}

func run(args []string) (int, error) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(usage)
		return 0, nil
	}
	a := &app{fs: flag.NewFlagSet(args[0], flag.ContinueOnError)}
	a.fs.StringVar(&a.config, "config", "backtrack.yaml", "config file")
	a.fs.StringVar(&a.url, "url", "", "build to test, instead of the configured one")
	a.fs.StringVar(&a.report, "report", "", "report file")
	a.fs.StringVar(&a.telemetry, "telemetry", "", "telemetry file")
	a.fs.StringVar(&a.issue, "issue", "", "GitHub issue, owner/repo#123")
	a.fs.StringVar(&a.out, "out", "", "output folder")
	a.fs.StringVar(&a.urls, "urls", "", "file with one build URL per line, oldest first")
	a.fs.BoolVar(&a.live, "live", false, "open billable Revyl sessions")
	a.fs.IntVar(&a.sessions, "sessions", 0, "session cap, instead of the configured one")
	a.fs.IntVar(&a.runs, "n", 0, "replays per build")
	// Allow the repro file before or after the flags.
	rest, file := args[1:], ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		file, rest = rest[0], rest[1:]
	}
	if err := a.fs.Parse(rest); err != nil {
		return 3, err
	}
	if file == "" {
		file = a.fs.Arg(0)
	}
	var err error
	if a.cfg, err = pipeline.LoadConfig(a.config); err != nil {
		return 3, err
	}
	if a.url != "" {
		a.cfg.URL = a.url
	}
	if a.sessions > 0 {
		a.cfg.Budget.Sessions = a.sessions
	}
	if err := a.cfg.Validate(); err != nil {
		return 3, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	limit := time.Duration(a.cfg.Budget.Minutes) * time.Minute
	if args[0] == "bench" {
		limit *= 9 // one share per report
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	switch args[0] {
	case "smoke":
		return a.smoke(ctx)
	case "run":
		return a.run(ctx)
	case "replay":
		return a.replay(ctx, file)
	case "bisect":
		return a.bisect(ctx, file)
	case "bench":
		return a.bench(ctx)
	}
	return 3, fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
}

// gate is the only way to a real session. It stops with the cost when --live is missing.
func (a *app) gate(expect string) error {
	if a.live {
		return nil
	}
	return fmt.Errorf("this would open %s billable Revyl sessions (cap %d). Add --live to run it", expect, a.cfg.Budget.Sessions)
}

func (a *app) revyl(target string, driver verify.ModelAdapter) session.Revyl {
	origin := ""
	if u, err := url.Parse(target); err == nil && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	return session.Revyl{
		Target:   verify.Target{Platform: verify.Platform(a.cfg.Platform), AppID: a.cfg.AppID, BundleID: a.cfg.BundleID},
		Driver:   driver,
		Policy:   record.Policy{Origin: origin},
		MaxTurns: a.cfg.Budget.MaxTurns,
		Log:      func(s string) { log.Print(s) },
	}
}

func (a *app) outDir(name string) string {
	if a.out != "" {
		return a.out
	}
	return filepath.Join("out", time.Now().Format("20060102-150405")+"-"+name)
}

func (a *app) smoke(ctx context.Context) (int, error) {
	if err := a.gate("1"); err != nil {
		return 3, err
	}
	dir := a.outDir("smoke")
	err := session.NewBroker(a.revyl(a.cfg.URL, nil), 1, 1).With(ctx, a.cfg.URL, func(d session.Device) error {
		fmt.Println("watch:", d.ViewerURL())
		png, err := d.Screenshot(ctx)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, "screen.png")
		fmt.Println("saved:", path)
		return errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(path, png, 0o600))
	})
	return 0, err
}

func (a *app) run(ctx context.Context) (int, error) {
	if (a.report == "") == (a.issue == "") {
		return 3, errors.New("pass exactly one of --report and --issue")
	}
	b := a.cfg.Budget
	if err := a.gate(fmt.Sprintf("about %d to %d", 1+b.ConfirmRuns*2, b.Sessions)); err != nil {
		return 3, err
	}
	var r intake.Report
	var err error
	if a.issue != "" {
		r, err = intake.FromGitHub(a.issue)
	} else {
		r, err = intake.FromFiles(a.report, a.telemetry)
	}
	if err != nil {
		return 3, err
	}
	res, dir, err := a.reproduce(ctx, r, "run")
	fmt.Printf("\n%s: %s, %d sessions\n%s\n", res.Status, confirm.Summarize(res.Runs), res.Sessions, filepath.Join(dir, "HANDOFF.md"))
	if err != nil {
		return 3, err
	}
	if res.Status == confirm.NotReproduced {
		return 1, nil
	}
	return 0, nil
}

func (a *app) reproduce(ctx context.Context, r intake.Report, name string) (handoff.Result, string, error) {
	none := handoff.Result{Status: confirm.NotReproduced}
	driver, err := models.Driver(a.cfg.Models.Driver)
	if err != nil {
		return none, "", err
	}
	inv, err := models.NewInvestigator(a.cfg.Models.Investigator)
	if err != nil {
		return none, "", err
	}
	dir := a.outDir(name)
	res, err := pipeline.Pipeline{Config: a.cfg, Opener: a.revyl(a.cfg.URL, driver), Investigator: inv, OutDir: dir, Log: log.Printf}.Run(ctx, r)
	return res, dir, err
}

// replays runs a repro n times on one build. Only targets are checked, since another build may look different.
func (a *app) replays(ctx context.Context, b *session.Broker, r handoff.Repro, build, dir string, n int) ([]confirm.Run, error) {
	runner := &confirm.Runner{Broker: b, URL: build, Check: r.Check, ShotDir: dir, Log: log.Printf}
	return runner.Many(ctx, record.WithoutHashes(r.Actions), n)
}

func (a *app) load(file string) (handoff.Repro, int, error) {
	if file == "" {
		return handoff.Repro{}, 0, errors.New("pass a repro file")
	}
	r, err := handoff.Load(file)
	if err != nil {
		return r, 0, err
	}
	if r.Platform != "" && r.Platform != a.cfg.Platform {
		return r, 0, fmt.Errorf("repro is for %s, config is for %s", r.Platform, a.cfg.Platform)
	}
	if a.runs > 0 {
		return r, a.runs, nil
	}
	return r, confirm.FixRuns(r.Rate), nil
}

func (a *app) replay(ctx context.Context, file string) (int, error) {
	r, n, err := a.load(file)
	if err != nil {
		return 3, err
	}
	build := r.URL
	if a.url != "" {
		build = a.url
	}
	if err := a.gate(fmt.Sprint(n)); err != nil {
		return 3, err
	}
	dir := a.outDir("replay")
	runs, err := a.replays(ctx, session.NewBroker(a.revyl(build, nil), a.cfg.Budget.Sessions, a.cfg.Budget.Parallel), r, build, dir, n)
	if err != nil {
		return 3, err
	}
	v := confirm.JudgeFix(runs)
	fmt.Printf("\n%s: bug seen in %s on %s\nscreenshots: %s\n", v, confirm.Summarize(runs), build, dir)
	return map[confirm.FixVerdict]int{confirm.Fixed: 0, confirm.StillBroken: 1, confirm.CantTell: 2}[v], nil
}

func (a *app) bisect(ctx context.Context, file string) (int, error) {
	r, n, err := a.load(file)
	if err != nil {
		return 3, err
	}
	data, err := os.ReadFile(a.urls)
	if err != nil {
		return 3, fmt.Errorf("--urls: %w", err)
	}
	builds := strings.Fields(string(data))
	if len(builds) < 2 {
		return 3, errors.New("bisect needs at least two builds")
	}
	if err := a.gate(fmt.Sprintf("up to %d", n*(2+len(fmt.Sprintf("%b", len(builds)))))); err != nil {
		return 3, err
	}
	// Builds can be on different hosts, so each gets its own policy, but they share one budget.
	left := a.cfg.Budget.Sessions
	i, err := search.Bisect(len(builds), func(i int) (bool, error) {
		b := session.NewBroker(a.revyl(builds[i], nil), left, a.cfg.Budget.Parallel)
		runs, err := a.replays(ctx, b, r, builds[i], "", n)
		left -= b.Used()
		if err != nil {
			return false, err
		}
		v := confirm.JudgeFix(runs)
		log.Printf("%s: %s", builds[i], v)
		if v == confirm.CantTell {
			return false, fmt.Errorf("can't tell whether %s has the bug", builds[i])
		}
		return v == confirm.StillBroken, nil
	})
	if err != nil {
		return 2, err
	}
	if i == len(builds) {
		fmt.Println("the newest build does not have the bug")
		return 2, nil
	}
	fmt.Println("first bad build:", builds[i])
	return 0, nil
}

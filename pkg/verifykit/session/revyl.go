package session

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	verify "github.com/RevylAI/verify/go"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
)

// Revyl opens real, billable Revyl sessions.
type Revyl struct {
	Target   verify.Target       // Platform and app; for web the URL comes from Open
	Driver   verify.ModelAdapter // nil when only replaying
	Policy   record.Policy
	MaxTurns int
	Log      func(string)
}

func (r Revyl) Open(ctx context.Context, rawURL string) (Device, error) {
	t := r.Target
	if t.Platform == "" {
		t.Platform = verify.Web
	}
	t.IdleTimeoutSeconds = 120 // if we crash, Revyl ends the session soon after
	full := ""
	if t.Platform == verify.Web {
		// Verify refuses target URLs with a query, so open the bare page, then load the full URL.
		u, err := url.Parse(rawURL)
		if err != nil {
			return nil, err
		}
		if u.RawQuery != "" || u.Fragment != "" {
			full = rawURL
			u.RawQuery, u.Fragment = "", ""
		}
		t.URL = u.String()
	}
	log := r.Log
	if log == nil {
		log = func(string) {}
	}
	// No model or agent here: the session's own agent stays Revyl's, so it can judge.
	s, err := verify.Open(ctx, t, verify.OpenOptions{Log: log})
	if err != nil {
		return nil, err
	}
	d := &revylDevice{s: s, cfg: r}
	if full != "" {
		if err := s.OpenURL(ctx, full); err != nil {
			return nil, errors.Join(fmt.Errorf("load %s: %w", full, err), d.Close())
		}
	}
	return d, nil
}

type revylDevice struct {
	s   *verify.Session
	cfg Revyl
}

func (d *revylDevice) ViewerURL() string { return d.s.ViewerURL() }

func (d *revylDevice) Close() error {
	// Fresh context: the work context may already be cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return d.s.Close(ctx)
}

func (d *revylDevice) Drive(ctx context.Context, task string) ([]record.Action, error) {
	if d.cfg.Driver == nil {
		return nil, errors.New("no driver model configured")
	}
	rec := &record.Recorder{Inner: d.cfg.Driver, Policy: d.cfg.Policy, Log: d.cfg.Log}
	res, err := d.s.Instruction(ctx, task, verify.WithAgent(verify.LocalAgent{
		Model: rec, Grounding: verify.GroundingRevyl, MaxTurns: d.cfg.MaxTurns,
	}))
	if res.Model == nil {
		return nil, err
	}
	// The driver saying "I failed" is not a verdict. Keep the trace; the judge decides.
	return rec.Actions(res.Model.Turns)
}

func (d *revylDevice) Do(ctx context.Context, a record.Action) error {
	if why := d.cfg.Policy.Blocked(a); why != "" {
		return fmt.Errorf("blocked: %s: %s", a, why)
	}
	var err error
	at := verify.Element(a.Target)
	clear := !a.Append
	switch a.Kind {
	case "tap":
		_, err = d.s.Tap(ctx, at)
	case "double_tap":
		_, err = d.s.DoubleTap(ctx, at)
	case "long_press":
		_, err = d.s.LongPress(ctx, at)
	case "type":
		_, err = d.s.Type(ctx, at, a.Text, verify.TypeOptions{Clear: &clear})
	case "type_focused":
		err = d.s.TypeFocused(ctx, a.Text, verify.TypeOptions{Clear: &clear})
	case "swipe":
		var o verify.SwipeOptions
		if a.Target != "" {
			o.From = at
		}
		err = d.s.Swipe(ctx, verify.SwipeDirection(a.Direction), o)
	case "drag":
		err = d.s.Drag(ctx, at, verify.Element(a.To))
	case "press_key":
		var o verify.KeyOptions
		for _, m := range a.Modifiers {
			o.Modifiers = append(o.Modifiers, verify.KeyModifier(m))
		}
		err = d.s.PressKey(ctx, verify.Key(a.Key), o)
	case "back":
		err = d.s.Back(ctx)
	case "go_home":
		err = d.s.GoHome(ctx)
	case "open_url":
		err = d.s.OpenURL(ctx, a.URL)
	default:
		return fmt.Errorf("unknown action %q", a.Kind)
	}
	return notFound(err)
}

func (d *revylDevice) Locate(ctx context.Context, target string) error {
	_, err := d.s.Locate(ctx, target)
	return notFound(err)
}

// notFound separates "the element isn't there" from infrastructure errors, which must not look like a
// changed app. The SDK has no code for it, only this message.
func notFound(err error) error {
	var e *verify.Error
	if errors.As(err, &e) && e.Code == verify.ErrActionFailed &&
		(strings.Contains(e.Message, "could not find") || strings.Contains(e.Message, "target_not_found")) {
		return fmt.Errorf("%w: %s", ErrNotFound, e.Message)
	}
	return err
}

func (d *revylDevice) Screenshot(ctx context.Context) ([]byte, error) { return d.s.Screenshot(ctx) }

func (d *revylDevice) Validate(ctx context.Context, statement string) (bool, string, error) {
	r, err := d.s.Validation(ctx, statement, verify.ValidationOptions{Soft: true})
	return r.Passed, r.Reason, err
}

func (d *revylDevice) Extract(ctx context.Context, q string) (string, error) {
	r, err := d.s.Extract(ctx, q)
	return r.Value, err
}

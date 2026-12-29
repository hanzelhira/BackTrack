package record

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"

	verify "github.com/RevylAI/verify/go"
)

// Policy blocks actions before they reach the device, whatever the model (or a malicious report) wants.
type Policy struct {
	Origin string         // open_url may only stay on this scheme+host; empty blocks open_url
	Deny   *regexp.Regexp // matched against target descriptions
}

// DefaultDeny covers actions that destroy data or move money.
var DefaultDeny = regexp.MustCompile(`(?i)\b(delete|erase|wipe|deactivate|close account|pay|purchase|buy now|place order|transfer|withdraw|send money)\b`)

// Blocked returns why the action is not allowed, or "".
func (p Policy) Blocked(a Action) string {
	if a.Kind == "open_url" {
		u, err := url.Parse(a.URL)
		o, _ := url.Parse(p.Origin)
		if err != nil || p.Origin == "" || !strings.EqualFold(u.Scheme, o.Scheme) || !strings.EqualFold(u.Host, o.Host) {
			return "leaves the app under test"
		}
	}
	deny := p.Deny
	if deny == nil {
		deny = DefaultDeny
	}
	for _, t := range a.Targets() {
		if m := deny.FindString(t); m != "" {
			return "destructive target (" + m + ")"
		}
	}
	return ""
}

// Recorder wraps a model adapter. It sees every tool call on its way to the device, so it can record
// exact arguments (Verify's own turn log shortens text) and stop calls the policy forbids.
type Recorder struct {
	Inner  verify.ModelAdapter
	Policy Policy
	Log    func(string)

	mu    sync.Mutex
	turns []turn
}

type turn struct {
	action Action
	ok     bool // a device action, not done / no tool call / blocked
}

func (r *Recorder) Name() string { return r.Inner.Name() }

func (r *Recorder) Complete(ctx context.Context, req verify.ModelRequest) (verify.ModelReply, error) {
	reply, err := r.Inner.Complete(ctx, req)
	if err != nil {
		return reply, err
	}
	var t turn
	if c := reply.ToolCall; c != nil && c.Name != "done" && c.Name != "verdict" {
		t.action, t.ok = FromToolCall(c.Name, c.Arguments), true
		if why := r.Policy.Blocked(t.action); why != "" {
			if r.Log != nil {
				r.Log("blocked: " + t.action.String() + ": " + why)
			}
			// An unknown tool name never runs; Verify reports it back to the model as a failed turn.
			reply.ToolCall = &verify.ModelToolCall{Name: "blocked_by_policy"}
			t.ok = false
		} else if t.action.ScreenHash, err = HashPNG(req.Image.PNG); err != nil {
			return reply, err
		}
	}
	r.mu.Lock()
	r.turns = append(r.turns, t)
	r.mu.Unlock()
	return reply, nil
}

// Actions pairs recorded calls 1:1 with Verify's turns and keeps those that actually ran.
func (r *Recorder) Actions(turns []verify.ModelTurn) ([]Action, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(turns) != len(r.turns) {
		return nil, fmt.Errorf("recorder saw %d turns but Verify reports %d: trace not trustworthy", len(r.turns), len(turns))
	}
	var out []Action
	for i, t := range r.turns {
		if t.ok && turns[i].OK {
			out = append(out, t.action)
		}
	}
	return out, nil
}

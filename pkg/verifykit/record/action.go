// Package record turns what a driver model did into a trace of exact, replayable actions.
package record

import (
	"fmt"
	"strings"
)

// Action is one exact UI action. Targets are descriptions ("Apply coupon button"), not coordinates.
type Action struct {
	Kind      string   `json:"kind"` // tap, double_tap, long_press, type, type_focused, swipe, drag, press_key, back, go_home, open_url
	Target    string   `json:"target,omitempty"`
	To        string   `json:"to,omitempty"` // drag only
	Text      string   `json:"text,omitempty"`
	Append    bool     `json:"append,omitempty"` // type without clearing the field first
	Direction string   `json:"direction,omitempty"`
	Key       string   `json:"key,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"`
	URL       string   `json:"url,omitempty"`
	// ScreenHash is the screen the driver saw just before acting. Empty means "don't check".
	ScreenHash string `json:"screen_hash,omitempty"`
}

func (a Action) String() string {
	switch a.Kind {
	case "type":
		return fmt.Sprintf("type %q into %q", a.Text, a.Target)
	case "type_focused":
		return fmt.Sprintf("type %q into the focused field", a.Text)
	case "drag":
		return fmt.Sprintf("drag %q to %q", a.Target, a.To)
	case "swipe":
		if a.Target != "" {
			return fmt.Sprintf("swipe %s from %q", a.Direction, a.Target)
		}
		return "swipe " + a.Direction
	case "press_key":
		return "press " + strings.Join(append(append([]string{}, a.Modifiers...), a.Key), "+")
	case "open_url":
		return "open " + a.URL
	case "back", "go_home":
		return strings.ReplaceAll(a.Kind, "_", " ")
	}
	return fmt.Sprintf("%s %q", strings.ReplaceAll(a.Kind, "_", " "), a.Target)
}

// Targets lists the elements that must be on screen before the action can run.
func (a Action) Targets() []string {
	var out []string
	for _, t := range []string{a.Target, a.To} {
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// FromToolCall converts a driver tool call (Verify's tool names, grounding "revyl") into an Action.
func FromToolCall(name string, args map[string]any) Action {
	str := func(k string) string { s, _ := args[k].(string); return strings.TrimSpace(s) }
	a := Action{Kind: name, Target: str("target"), Direction: str("direction"), Key: str("key"), URL: str("url")}
	if name == "drag" {
		a.Target, a.To = str("from_target"), str("to_target")
	}
	if name == "type" || name == "type_focused" {
		a.Text, _ = args["text"].(string)
		a.Append = args["clear"] == false
	}
	if mods, ok := args["modifiers"].([]any); ok {
		for _, m := range mods {
			if s, ok := m.(string); ok {
				a.Modifiers = append(a.Modifiers, s)
			}
		}
	}
	return a
}

// WithoutHashes returns a copy that replays on any build: only targets are checked, not pixels.
func WithoutHashes(in []Action) []Action {
	out := append([]Action(nil), in...)
	for i := range out {
		out[i].ScreenHash = ""
	}
	return out
}

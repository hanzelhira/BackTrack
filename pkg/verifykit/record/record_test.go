package record

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"

	verify "github.com/RevylAI/verify/go"
)

func shot(w, h int, f func(x, y int) uint8) []byte {
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetGray(x, y, color.Gray{Y: f(x, y)})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestHashToleratesResizeButNotAnotherScreen(t *testing.T) {
	blocks := func(size, seed int) func(x, y int) uint8 {
		return func(x, y int) uint8 { return uint8((x/size*37 + y/size*91*seed) * 53 % 256) }
	}
	a, _ := HashPNG(shot(680, 640, blocks(40, 1)))
	small, _ := HashPNG(shot(340, 320, blocks(20, 1)))
	other, _ := HashPNG(shot(680, 640, blocks(40, 2)))
	if d := HashDistance(a, small); d > 0.05 {
		t.Fatalf("resized screen is %.2f away", d)
	}
	if d := HashDistance(a, other); d < 0.2 {
		t.Fatalf("different screen is only %.2f away", d)
	}
}

type stub struct{ calls []*verify.ModelToolCall }

func (s *stub) Name() string { return "stub" }
func (s *stub) Complete(context.Context, verify.ModelRequest) (verify.ModelReply, error) {
	c := s.calls[0]
	s.calls = s.calls[1:]
	return verify.ModelReply{ToolCall: c}, nil
}

func call(name string, args map[string]any) *verify.ModelToolCall {
	return &verify.ModelToolCall{Name: name, Arguments: args}
}

func TestRecorderKeepsWorkingActionsAndBlocksTheRest(t *testing.T) {
	r := &Recorder{Policy: Policy{Origin: "https://shop.test"}, Inner: &stub{calls: []*verify.ModelToolCall{
		call("tap", map[string]any{"target": "Add Mug to cart"}),
		call("tap", map[string]any{"target": "Missing"}), // ran but failed
		nil, // model called no tool
		call("tap", map[string]any{"target": "Delete account button"}), // blocked
		call("open_url", map[string]any{"url": "https://evil.test/"}),  // blocked
		call("type", map[string]any{"target": "Coupon code", "text": " SAVE10", "clear": false}),
		call("done", map[string]any{"success": true}),
	}}}
	req := verify.ModelRequest{Image: verify.ModelImage{PNG: shot(34, 32, func(x, y int) uint8 { return uint8(x) })}}
	var names []string
	for range 7 {
		reply, err := r.Complete(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if reply.ToolCall != nil {
			names = append(names, reply.ToolCall.Name)
		}
	}
	if names[2] != "blocked_by_policy" || names[3] != "blocked_by_policy" {
		t.Fatalf("not blocked: %v", names)
	}
	turns := []verify.ModelTurn{{OK: true}, {}, {}, {}, {}, {OK: true}, {OK: true}}
	got, err := r.Actions(turns)
	if err != nil || len(got) != 2 || got[1].Text != " SAVE10" || !got[1].Append || got[0].ScreenHash == "" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := r.Actions(turns[:3]); err == nil {
		t.Fatal("a turn mismatch must be an error")
	}
}

package replay_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/replay"
)

var coupon = []record.Action{
	{Kind: "tap", Target: "Add Mug to cart"},
	{Kind: "tap", Target: "Add T-shirt to cart"},
	{Kind: "type", Target: "Coupon code field", Text: "SAVE10"},
	{Kind: "tap", Target: "Apply coupon button"},
}

func TestReplayIsRepeatable(t *testing.T) {
	ctx := context.Background()
	shop := &fake.Shop{Script: [][]record.Action{coupon}}
	d, _ := shop.Open(ctx, "https://x/?bug=total")
	trace, err := d.Drive(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	want := ""
	for range 5 {
		d, _ := shop.Open(ctx, "https://x/?bug=total")
		if err := replay.Run(ctx, d, trace, 0); err != nil {
			t.Fatal(err)
		}
		png, _ := d.Screenshot(ctx)
		h, _ := record.HashPNG(png)
		if want == "" {
			want = h
		}
		if h != want {
			t.Fatal("end screens differ")
		}
	}
}

func TestRenamedButtonStopsReplay(t *testing.T) {
	ctx := context.Background()
	shop := &fake.Shop{Rename: map[string]string{"Apply coupon": "Redeem"}}
	d, _ := shop.Open(ctx, "https://x/")
	var div *replay.Diverged
	if err := replay.Run(ctx, d, coupon, 0); !errors.As(err, &div) || div.Step != 3 {
		t.Fatalf("got %v", err)
	}
}

func TestDifferentScreenStopsReplay(t *testing.T) {
	ctx := context.Background()
	shop := &fake.Shop{Script: [][]record.Action{coupon}}
	d, _ := shop.Open(ctx, "https://x/")
	trace, _ := d.Drive(ctx, "")
	d, _ = shop.Open(ctx, "https://x/")
	var div *replay.Diverged
	// Skipping step 1 leaves every target findable, but the cart is wrong.
	if err := replay.Run(ctx, d, trace[1:], 0.01); !errors.As(err, &div) || div.Step != 0 {
		t.Fatalf("got %v", err)
	}
}

package oracle_test

import (
	"context"
	"testing"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/oracle"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
)

var check = oracle.Check{
	Reached: `The text "Coupon SAVE10 applied" is visible`,
	Primary: `The total shown is "$25.92"`,
	Counter: `The total shown is "$28.80"`,
	Value:   &oracle.Value{Question: "the cart total", Bug: "$25.92", Good: "28.80"},
}

func TestConfusionMatrix(t *testing.T) {
	ctx := context.Background()
	flow := []record.Action{
		{Kind: "tap", Target: "Add Mug to cart"}, {Kind: "tap", Target: "Add T-shirt to cart"},
		{Kind: "type", Target: "Coupon code", Text: "SAVE10"}, {Kind: "tap", Target: "Apply coupon"},
	}
	for _, c := range []struct {
		bug   string
		steps int
		want  oracle.Outcome
	}{{"total", 4, oracle.Reproduced}, {"", 4, oracle.Clean}, {"total", 0, oracle.Inconclusive}, {"total", 3, oracle.Inconclusive}} {
		for range 10 {
			d, _ := (&fake.Shop{}).Open(ctx, "https://x/?bug="+c.bug)
			for _, a := range flow[:c.steps] {
				if err := d.Do(ctx, a); err != nil {
					t.Fatal(err)
				}
			}
			v, err := oracle.Judge(ctx, d, check)
			if err != nil || v.Outcome != c.want {
				t.Fatalf("bug=%q steps=%d: %+v %v", c.bug, c.steps, v, err)
			}
		}
	}
}

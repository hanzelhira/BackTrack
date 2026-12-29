package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/fake"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

func TestBrokerClosesOnCancelAndEnforcesBudget(t *testing.T) {
	shop := &fake.Shop{}
	b := session.NewBroker(shop, 1, 1)
	ctx, cancel := context.WithCancel(context.Background())
	err := b.With(ctx, "https://x/", func(d session.Device) error {
		cancel() // Ctrl-C mid-run
		_, err := d.Screenshot(ctx)
		return err
	})
	if !errors.Is(err, context.Canceled) || shop.Closed != 1 {
		t.Fatalf("closed=%d err=%v", shop.Closed, err)
	}
	if err := b.With(context.Background(), "https://x/", nil); !errors.Is(err, session.ErrBudget) || shop.Opened != 1 {
		t.Fatalf("opened=%d err=%v", shop.Opened, err)
	}
}

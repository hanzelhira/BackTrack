// Package replay runs a recorded trace with exact actions and no model.
package replay

import (
	"context"
	"errors"
	"fmt"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

// Diverged means the app is no longer where the recording was, so the rest of the trace is meaningless.
type Diverged struct {
	Step   int
	Action record.Action
	Why    string
}

func (d *Diverged) Error() string {
	return fmt.Sprintf("replay diverged at step %d (%s): %s", d.Step+1, d.Action, d.Why)
}

// Run checks the screen before each action and stops at the first difference. tolerance is the share of
// hash bits allowed to differ; actions without a hash are only checked for their target.
func Run(ctx context.Context, d session.Device, trace []record.Action, tolerance float64) error {
	for i, a := range trace {
		if err := ctx.Err(); err != nil {
			return err
		}
		if a.ScreenHash != "" {
			shot, err := d.Screenshot(ctx)
			if err != nil {
				return err
			}
			h, err := record.HashPNG(shot)
			if err != nil {
				return err
			}
			if dist := record.HashDistance(h, a.ScreenHash); dist > tolerance {
				return &Diverged{i, a, fmt.Sprintf("screen differs from the recording (%.0f%% of hash bits, limit %.0f%%)", dist*100, tolerance*100)}
			}
		}
		for _, t := range a.Targets() {
			if err := d.Locate(ctx, t); errors.Is(err, session.ErrNotFound) {
				return &Diverged{i, a, err.Error()}
			} else if err != nil {
				return err
			}
		}
		if err := d.Do(ctx, a); errors.Is(err, session.ErrNotFound) {
			return &Diverged{i, a, err.Error()}
		} else if err != nil {
			return fmt.Errorf("step %d (%s): %w", i+1, a, err)
		}
	}
	return nil
}

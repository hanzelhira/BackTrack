// Package session opens devices and keeps them inside a budget.
package session

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
)

// ErrNotFound means the target is not on screen.
var ErrNotFound = errors.New("target not found on screen")

// ErrBudget means the run used all the sessions it was allowed.
var ErrBudget = errors.New("session budget used up")

// Device is one open session: a Revyl runner, or the fake shop in tests.
type Device interface {
	// Drive lets the driver model carry out a task and returns the actions that worked.
	Drive(ctx context.Context, task string) ([]record.Action, error)
	Do(ctx context.Context, a record.Action) error
	Locate(ctx context.Context, target string) error
	Screenshot(ctx context.Context) ([]byte, error)
	// Validate and Extract are the judge. They never run on the driver model.
	Validate(ctx context.Context, statement string) (passed bool, reason string, err error)
	Extract(ctx context.Context, question string) (string, error)
	ViewerURL() string
	Close() error
}

type Opener interface {
	Open(ctx context.Context, url string) (Device, error)
}

// Broker caps how many sessions a run may open in total and at once.
type Broker struct {
	opener Opener
	max    int
	slots  chan struct{}

	mu   sync.Mutex
	used int
}

func NewBroker(o Opener, maxSessions, parallel int) *Broker {
	return &Broker{opener: o, max: maxSessions, slots: make(chan struct{}, max(1, parallel))}
}

func (b *Broker) Used() int { b.mu.Lock(); defer b.mu.Unlock(); return b.used }
func (b *Broker) Left() int { return b.max - b.Used() }

// With opens a session, runs fn and always closes the session, even when ctx was cancelled by Ctrl-C.
func (b *Broker) With(ctx context.Context, url string, fn func(Device) error) (err error) {
	select {
	case b.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-b.slots }()
	b.mu.Lock()
	if b.used >= b.max {
		b.mu.Unlock()
		return fmt.Errorf("%w (%d)", ErrBudget, b.max)
	}
	b.used++
	b.mu.Unlock()
	d, err := b.opener.Open(ctx, url)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := d.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close session %s: %w", d.ViewerURL(), cerr))
		}
	}()
	return fn(d)
}

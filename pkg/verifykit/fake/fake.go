// Package fake is bench/app simulated in memory behind session.Device, so tests never open a live session.
package fake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/hanzelhira/BackTrack/pkg/verifykit/record"
	"github.com/hanzelhira/BackTrack/pkg/verifykit/session"
)

// Shop opens simulated sessions. The bug comes from the URL's ?bug=, as on the real page.
type Shop struct {
	Script [][]record.Action // what the "driver" does on its 1st, 2nd... Drive; the last one repeats
	// Driver, if set, replaces Script: it gets the task and the text on screen, and returns what to do.
	Driver func(ctx context.Context, task string, lines []string) ([]record.Action, error)
	Rename map[string]string // old button label -> new label, to test divergence
	Rand   func() float64    // for ?bug=race; defaults to a fixed seed
	// OnScreen, if set, gets the text on screen when a session opens (nil action) and after each action.
	OnScreen func(session int, url string, a *record.Action, lines []string)

	mu             sync.Mutex
	drives         int
	Opened, Closed int
}

func (s *Shop) Open(ctx context.Context, raw string) (session.Device, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Rand == nil {
		s.Rand = rand.New(rand.NewSource(1)).Float64
	}
	s.Opened++
	d := &device{shop: s, id: s.Opened, url: raw, bug: u.Query().Get("bug"), cart: map[string]int{}}
	d.show(nil)
	return d, nil
}

type device struct {
	shop                 *Shop
	id                   int
	url                  string
	bug                  string
	cart                 map[string]int
	coupon, msg          string
	discount             float64
	stale                int // race bug: the total still on screen; 0 means up to date
	banner, done, closed bool
}

var products = []struct {
	name  string
	cents int
}{{"Mug", 1200}, {"T-shirt", 2000}, {"Sticker", 300}}

func (d *device) subtotal() (t int) {
	for _, p := range products {
		t += p.cents * d.cart[p.name]
	}
	return t
}

func (d *device) total() string {
	t := float64(d.subtotal()) * (1 - d.discount)
	if d.bug == "total" {
		t *= 1 - d.discount
	}
	if d.stale > 0 {
		t = float64(d.stale)
	}
	return fmt.Sprintf("$%.2f", float64(int(t+0.5))/100)
}

func (d *device) label(l string) string {
	if n, ok := d.shop.Rename[l]; ok {
		return n
	}
	return l
}

// lines is the text on screen, one entry per row.
func (d *device) lines() []string {
	out := []string{"Bench Shop"}
	if d.banner {
		out = append(out, "[alert] Something went wrong applying your coupon.")
	}
	for _, p := range products {
		out = append(out, fmt.Sprintf("%s $%.2f %s", p.name, float64(p.cents)/100, d.label("Add "+p.name+" to cart")))
	}
	for _, p := range products {
		if n := d.cart[p.name]; n > 0 {
			out = append(out, fmt.Sprintf("%s × %d", p.name, n))
		}
	}
	if len(d.cart) == 0 {
		out = append(out, "Cart is empty")
	}
	out = append(out, "Coupon code "+d.coupon, d.label("Apply coupon"), d.msg, "Total "+d.total(), d.label("Checkout"))
	if d.done {
		out = append(out, "Order placed (test).")
	}
	return out
}

func (d *device) controls() []string {
	out := []string{"Coupon code", d.label("Apply coupon"), d.label("Checkout")}
	for _, p := range products {
		out = append(out, d.label("Add "+p.name+" to cart"))
	}
	return out
}

func clean(s string) string {
	s = strings.ToLower(s)
	for _, w := range []string{" button", " field", " input", "the "} {
		s = strings.ReplaceAll(s, w, "")
	}
	return strings.TrimSpace(s)
}

func (d *device) find(target string) (string, error) {
	for _, c := range d.controls() {
		if clean(c) == clean(target) {
			return c, nil
		}
	}
	return "", fmt.Errorf("%w: %q", session.ErrNotFound, target)
}

func (d *device) show(a *record.Action) {
	if d.shop.OnScreen != nil {
		d.shop.OnScreen(d.id, d.url, a, d.lines())
	}
}

func (d *device) Do(ctx context.Context, a record.Action) error {
	err := d.do(ctx, a)
	if err == nil {
		d.show(&a)
	}
	return err
}

func (d *device) do(ctx context.Context, a record.Action) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.Kind == "swipe" || a.Kind == "press_key" {
		return nil
	}
	at, err := d.find(a.Target)
	if err != nil {
		return err
	}
	switch a.Kind {
	case "type":
		if a.Append {
			d.coupon += a.Text
		} else {
			d.coupon = a.Text
		}
		return nil
	case "tap":
	default:
		return fmt.Errorf("fake shop can't %s", a.Kind)
	}
	switch at {
	case d.label("Apply coupon"):
		d.banner = false
		if !strings.EqualFold(strings.TrimSpace(d.coupon), "SAVE10") {
			d.msg = "Invalid coupon"
			return nil
		}
		d.msg = "Coupon SAVE10 applied: 10% off"
		d.shop.mu.Lock()
		unlucky := d.bug == "race" && d.shop.Rand() < 0.3
		d.shop.mu.Unlock()
		if unlucky && d.discount == 0 {
			d.stale = d.subtotal()
		}
		d.discount = 0.10
		d.banner = d.bug == "banner"
	case d.label("Checkout"):
		d.done = true
	default:
		for _, p := range products {
			if at == d.label("Add "+p.name+" to cart") {
				d.cart[p.name]++
				d.stale = 0 // adding re-renders, which hides the race bug
			}
		}
	}
	return nil
}

func (d *device) plan(ctx context.Context, task string) ([]record.Action, error) {
	if d.shop.Driver != nil {
		return d.shop.Driver(ctx, task, d.lines())
	}
	d.shop.mu.Lock()
	defer d.shop.mu.Unlock()
	i := min(d.shop.drives, len(d.shop.Script)-1)
	d.shop.drives++
	if i < 0 {
		return nil, errors.New("fake driver has no script")
	}
	return d.shop.Script[i], nil
}

func (d *device) Drive(ctx context.Context, task string) ([]record.Action, error) {
	plan, err := d.plan(ctx, task)
	if err != nil {
		return nil, err
	}
	var out []record.Action
	for _, a := range plan {
		shot, err := d.Screenshot(ctx)
		if err != nil {
			return out, err
		}
		if a.ScreenHash, err = record.HashPNG(shot); err != nil {
			return out, err
		}
		if d.Do(ctx, a) == nil { // like a real driver, failed actions aren't part of the trace
			out = append(out, a)
		}
	}
	return out, nil
}

func (d *device) Locate(ctx context.Context, target string) error {
	_, err := d.find(target)
	return err
}

var quoted = regexp.MustCompile(`"([^"]+)"`)

// Validate understands statements that quote on-screen text. "No ..." or "... not ..." negates.
func (d *device) Validate(ctx context.Context, s string) (bool, string, error) {
	qs := quoted.FindAllStringSubmatch(s, -1)
	if len(qs) == 0 {
		return false, "fake judge needs quoted text", nil
	}
	screen, all := strings.Join(d.lines(), "\n"), true
	for _, q := range qs {
		all = all && strings.Contains(screen, q[1])
	}
	if strings.HasPrefix(s, "No ") || strings.Contains(s, " not ") {
		all = !all
	}
	return all, "fake", nil
}

func (d *device) Extract(ctx context.Context, q string) (string, error) {
	if strings.Contains(strings.ToLower(q), "total") {
		return d.total(), nil
	}
	return "", errors.New("fake judge can only read the total")
}

// Screenshot paints each text row as grey blocks derived from its text: same text, same picture.
func (d *device) Screenshot(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img := image.NewGray(image.Rect(0, 0, 340, 320))
	for row, line := range d.lines() {
		sum := sha256.Sum256([]byte(line))
		for y := row * 20; y < (row+1)*20 && y < 320; y++ {
			for x := 0; x < 340; x++ {
				img.SetGray(x, y, color.Gray{Y: sum[x/20]})
			}
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func (d *device) ViewerURL() string { return fmt.Sprintf("fake://session/%d", d.id) }

func (d *device) Close() error {
	d.shop.mu.Lock()
	defer d.shop.mu.Unlock()
	if !d.closed {
		d.closed = true
		d.shop.Closed++
	}
	return nil
}

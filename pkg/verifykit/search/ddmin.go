// Package search shrinks traces and reasons about flaky results.
package search

import "context"

// DDMin returns a smaller list that still makes test true, keeping order. When it finishes without error
// the result is 1-minimal: removing any single item makes the bug go away. On error it returns the best
// list so far. test must already be true for items.
func DDMin[T any](ctx context.Context, items []T, test func([]T) (bool, error)) ([]T, error) {
	n := 2
	for len(items) > 1 {
		if err := ctx.Err(); err != nil {
			return items, err
		}
		n = min(n, len(items))
		reduced := false
		// Try each chunk alone (only useful at n=2), then everything except each chunk.
		for pass := 0; pass < 2 && !reduced; pass++ {
			if pass == 0 && n != 2 || pass == 1 && n == 2 {
				continue // at n=2 a chunk and a complement are the same thing
			}
			for i := 0; i < n; i++ {
				lo, hi := i*len(items)/n, (i+1)*len(items)/n
				var candidate []T
				if pass == 0 {
					candidate = append(candidate, items[lo:hi]...)
				} else {
					candidate = append(append(candidate, items[:lo]...), items[hi:]...)
				}
				ok, err := test(candidate)
				if err != nil {
					return items, err
				}
				if ok {
					items, reduced = candidate, true
					if pass == 0 {
						n = 2
					} else {
						n = max(n-1, 2)
					}
					break
				}
			}
		}
		if !reduced {
			if n == len(items) {
				break
			}
			n = min(n*2, len(items))
		}
	}
	return items, nil
}

// Bisect finds the first bad index in an oldest-to-newest list, assuming good builds come before bad ones.
// It returns n if the newest build is good.
func Bisect(n int, bad func(int) (bool, error)) (int, error) {
	last, err := bad(n - 1)
	if err != nil || !last {
		return n, err
	}
	lo, hi := 0, n-1
	for lo < hi {
		mid := (lo + hi) / 2
		b, err := bad(mid)
		if err != nil {
			return n, err
		}
		if b {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo, nil
}

package search

import (
	"context"
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestDDMinKeepsOnlyEssential(t *testing.T) {
	items := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	calls := 0
	got, err := DDMin(context.Background(), items, func(c []int) (bool, error) {
		calls++
		return slices.Contains(c, 2) && slices.Contains(c, 7) && slices.Contains(c, 11), nil
	})
	if err != nil || !reflect.DeepEqual(got, []int{2, 7, 11}) {
		t.Fatalf("got %v, %v", got, err)
	}
	t.Logf("%d tests", calls)
}

func TestWilson(t *testing.T) {
	lo, hi := Wilson(5, 5)
	if math.Abs(lo-0.566) > 0.01 || hi != 1 {
		t.Fatalf("5/5: %v %v", lo, hi)
	}
	lo, hi = Wilson(6, 20)
	if lo > 0.3 || hi < 0.3 || lo < 0.1 || hi > 0.55 {
		t.Fatalf("6/20: %v %v", lo, hi)
	}
}

func TestSPRT(t *testing.T) {
	if SPRT(1, 1) != Continue || SPRT(2, 5) != Real {
		t.Fatal("two hits should be enough, one should not")
	}
	n := 1
	for SPRT(0, n) == Continue {
		n++
	}
	if n != 12 && n != 11 {
		t.Fatalf("clean runs needed to call it noise: %d", n)
	}
	if RunsToSee(0.3) != 9 {
		t.Fatal(RunsToSee(0.3))
	}
}

func TestBisect(t *testing.T) {
	for want := 0; want <= 7; want++ {
		got, _ := Bisect(7, func(i int) (bool, error) { return i >= want, nil })
		if got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}
}

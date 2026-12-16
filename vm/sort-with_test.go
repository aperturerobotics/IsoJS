package vm

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
)

// mergeSortCopyBack is the merge sort mergeSortBy replaced, which merged
// into a buffer and copied each merge back. It is the reference the pair
// sequence must match.
func mergeSortCopyBack(vals []Value, greater func(left, right *Value) (bool, error)) error {
	buf := make([]Value, len(vals))
	var sortRange func(low, high int) error
	sortRange = func(low, high int) error {
		if high-low <= 1 {
			return nil
		}
		middle := low + (high-low)/2
		if err := sortRange(low, middle); err != nil {
			return err
		}
		if err := sortRange(middle, high); err != nil {
			return err
		}
		left, right, at := low, middle, low
		for left < middle && right < high {
			after, err := greater(&vals[left], &vals[right])
			if err != nil {
				return err
			}
			if after {
				buf[at] = vals[right]
				right++
			} else {
				buf[at] = vals[left]
				left++
			}
			at++
		}
		at += copy(buf[at:], vals[left:middle])
		copy(buf[at:], vals[right:high])
		copy(vals[low:high], buf[low:high])
		return nil
	}
	return sortRange(0, len(vals))
}

// TestMergeSortByMatchesCopyBack sorts random lists of every length up to
// 70, with many equal keys, by key and by an inconsistent comparator, and
// checks that mergeSortBy asks greater the same pairs in the same order and
// leaves the same order as the copy back sort, ties included. Each value
// carries its first position in Str so stability is visible.
func TestMergeSortByMatchesCopyBack(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	type pair [2]StrID
	for n := range 71 {
		for trial := range 4 {
			vals := make([]Value, n)
			for i := range vals {
				vals[i] = Value{Kind: KindNum, Num: float64(rng.IntN(1 + n/3)), ref: uint32(i)}
			}
			flip := trial == 3
			cmp := func(seen *[]pair) func(l, r *Value) (bool, error) {
				return func(l, r *Value) (bool, error) {
					*seen = append(*seen, pair{l.Str(), r.Str()})
					if flip {
						return (l.Str()+r.Str())%3 == 0, nil
					}
					return l.Num > r.Num, nil
				}
			}
			var gotPairs, wantPairs []pair
			got, want := slices.Clone(vals), slices.Clone(vals)
			merges := 0
			if err := mergeSortBy(got, func() { merges++ }, cmp(&gotPairs)); err != nil {
				t.Fatal(err)
			}
			if err := mergeSortCopyBack(want, cmp(&wantPairs)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(gotPairs, wantPairs) || !slices.Equal(got, want) {
				t.Fatalf("n %d trial %d: pairs or order differ\ngot  %v\nwant %v", n, trial, got, want)
			}
			if n > 1 && merges != n-1 {
				t.Fatalf("n %d: %d merges, want %d", n, merges, n-1)
			}
		}
	}

	// An error stops the sort at the same call.
	stop := errors.New("stop")
	calls := 0
	vals := []Value{NumValue(3), NumValue(1), NumValue(2), NumValue(0)}
	err := mergeSortBy(vals, func() {}, func(l, r *Value) (bool, error) {
		if calls++; calls == 2 {
			return false, stop
		}
		return l.Num > r.Num, nil
	})
	if err != stop || calls != 2 {
		t.Fatalf("error %v after %d calls, want stop after 2", err, calls)
	}
}

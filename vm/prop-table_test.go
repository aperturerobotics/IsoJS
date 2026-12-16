package vm

import (
	"math/rand/v2"
	"testing"
)

// TestPropTableIndexMatchesScan drives a table through random inserts and
// deletes past the index threshold, checking every lookup against a scan of
// List so a probe run broken by a delete shows up as a missing key.
func TestPropTableIndexMatchesScan(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	var pt PropTable
	for step := range 20000 {
		key := Atom(rng.IntN(200))
		if rng.IntN(3) == 0 {
			pt.Delete(key)
		} else if pt.Find(key) < 0 {
			pt.PushNew(key, NumValue(float64(key)), PropDefault)
		}
		if len(pt.List) > propIndexMin && pt.index == nil {
			t.Fatalf("step %d: %d properties and no index", step, len(pt.List))
		}
		for k := range Atom(200) {
			want := -1
			for i := range pt.List {
				if pt.List[i].Key == k {
					want = i
				}
			}
			if got := pt.Find(k); got != want {
				t.Fatalf("step %d: Find(%d) = %d, want %d", step, k, got, want)
			}
		}
	}
}

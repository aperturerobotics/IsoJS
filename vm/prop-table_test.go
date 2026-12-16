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

// TestPushNewClearsStaleAccessor deletes an accessor, leaving its slot past
// the list's length, and checks a property pushed into that slot is a data
// property holding its own value.
func TestPushNewClearsStaleAccessor(t *testing.T) {
	var pt PropTable
	pt.PushNew(1, NumValue(1), PropConfigurable)
	pt.PushNew(2, UndefValue(), PropConfigurable)
	get := NumValue(9)
	var h Heap
	h.SetAccessor(&pt.List[1], &get, nil)
	if !pt.Delete(2) {
		t.Fatal("delete refused")
	}
	pt.PushNew(3, NumValue(3), PropConfigurable)
	p, ok := pt.Get(3)
	if !ok || p.acc != 0 || p.Value.Num != 3 || p.Key != 3 {
		t.Fatalf("pushed property %+v, want data property 3", p)
	}
}

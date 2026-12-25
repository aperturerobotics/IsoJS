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

// TestPropTableDeletesFromTheFront keeps a table at one size by adding a key
// and deleting the oldest, across the point where the index renumbers its
// entries, and checks each lookup and the order of the list.
func TestPropTableDeletesFromTheFront(t *testing.T) {
	var pt PropTable
	const live = 40
	for k := range Atom(live) {
		pt.PushNew(k, NumValue(float64(k)), PropDefault)
	}
	pt.index.base = maxIndexBase - 100
	for i := range pt.index.slots {
		if pt.index.slots[i] != 0 {
			pt.index.slots[i] += maxIndexBase - 100
		}
	}
	for k := Atom(live); k < 1000; k++ {
		pt.PushNew(k, NumValue(float64(k)), PropDefault)
		if !pt.Delete(k - live) {
			t.Fatalf("delete %d refused", k-live)
		}
		if pt.Find(k-live) != -1 {
			t.Fatalf("deleted key %d found", k-live)
		}
		for i := range live {
			key := k - live + 1 + Atom(i)
			if pt.List[i].Key != key || pt.Find(key) != i {
				t.Fatalf("after %d: position %d holds %d, Find gives %d", k, i, pt.List[i].Key, pt.Find(key))
			}
		}
	}
	if pt.index.base >= maxIndexBase {
		t.Fatal("base was never reset")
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

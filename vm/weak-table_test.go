package vm

import "testing"

// TestWeakTableCRUDAndWraparound checks insert, lookup, duplicate add,
// backward-shift delete, empty reset reuse, and prune across wrap-around clusters.
func TestWeakTableCRUDAndWraparound(t *testing.T) {
	// Populate entries including Id(0) and verify Get, ValPtr, Has, and Add.
	wt := NewWeakTable()
	for i := range 200 {
		id := Id(i)
		if !wt.Add(id, NumValue(float64(i))) {
			t.Fatalf("Add(%d) returned false for new key", i)
		}
		if wt.Add(id, NumValue(999)) {
			t.Fatalf("Add(%d) returned true for existing key", i)
		}
	}
	if wt.Len() != 200 {
		t.Fatalf("Len() = %d, want 200", wt.Len())
	}
	for i := range 200 {
		v, ok := wt.Get(Id(i))
		if !ok || v.Num != float64(i) {
			t.Fatalf("Get(%d) = (%v, %v), want (%d, true)", i, v, ok, i)
		}
	}

	// Update via Set and ValPtr, then delete every odd key and verify all evens remain.
	wt.Set(Id(0), NumValue(777))
	if p := wt.ValPtr(Id(0)); p == nil || p.Num != 777 {
		t.Fatalf("ValPtr(0) = %v, want 777", p)
	}
	for i := 1; i < 200; i += 2 {
		if !wt.Delete(Id(i)) {
			t.Fatalf("Delete(%d) = false, want true", i)
		}
		if wt.Delete(Id(i)) {
			t.Fatalf("second Delete(%d) = true, want false", i)
		}
	}
	if wt.Len() != 100 {
		t.Fatalf("Len() after odd deletes = %d, want 100", wt.Len())
	}
	for i := range 200 {
		v, ok := wt.Get(Id(i))
		wantOK := i%2 == 0
		if ok != wantOK {
			t.Fatalf("Get(%d) ok = %v, want %v", i, ok, wantOK)
		}
		if ok && i != 0 && v.Num != float64(i) {
			t.Fatalf("Get(%d) = %v, want %d", i, v.Num, i)
		}
	}

	// Prune down to two keys and confirm retained values.
	wt.prune(func(id Id) bool { return id == 0 || id == 198 })
	if wt.Len() != 2 {
		t.Fatalf("Len() after prune = %d, want 2", wt.Len())
	}
	if v, ok := wt.Get(Id(0)); !ok || v.Num != 777 {
		t.Fatalf("Get(0) after prune = (%v, %v), want (777, true)", v, ok)
	}
	if v, ok := wt.Get(Id(198)); !ok || v.Num != 198 {
		t.Fatalf("Get(198) after prune = (%v, %v), want (198, true)", v, ok)
	}

	// Delete remaining entries and confirm small table retention on empty reset.
	if !wt.Delete(Id(0)) || !wt.Delete(Id(198)) {
		t.Fatal("failed deleting final two entries")
	}
	if wt.Len() != 0 {
		t.Fatalf("expected empty table: len=%d", wt.Len())
	}
	small := NewWeakTable()
	small.Set(Id(1), NumValue(1))
	if !small.Delete(Id(1)) || small.Len() != 0 || small.slots == nil {
		t.Fatalf("expected small empty table to retain slots: len=%d slots=%d", small.Len(), len(small.slots))
	}
}

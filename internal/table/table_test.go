package table

import (
	"math"
	"testing"
)

func TestFind(t *testing.T) {
	tab := []Entry[string, int]{{"a", 1}, {"c", 3}, {"e", 5}}
	if !Sorted(tab) {
		t.Fatal("table reported unsorted")
	}
	for _, k := range []string{"a", "c", "e"} {
		if v, ok := Find(tab, k); !ok || v != int(k[0]-'a'+1) {
			t.Fatalf("Find(%q) = %d, %v", k, v, ok)
		}
	}
	for _, k := range []string{"", "b", "f"} {
		if _, ok := Find(tab, k); ok {
			t.Fatalf("Find(%q) found a missing key", k)
		}
	}
	if Sorted([]Entry[string, int]{{"b", 1}, {"a", 2}}) || Sorted([]Entry[string, int]{{"a", 1}, {"a", 2}}) {
		t.Fatal("unsorted or repeated table reported sorted")
	}
}

// TestFindFloatKeys checks that lookup and ordering agree on NaNs and zeros.
func TestFindFloatKeys(t *testing.T) {
	nan := math.NaN()
	other := math.Float64frombits(0xfff8000000000042)
	tab := []Entry[float64, int]{{nan, 1}, {0, 2}}
	if !Sorted(tab) || Sorted([]Entry[float64, int]{{nan, 1}, {other, 2}}) || Sorted([]Entry[float64, int]{{0, 1}, {nan, 2}}) {
		t.Fatal("expected one NaN before all numeric keys")
	}
	if v, ok := Find(tab, other); !ok || v != 1 {
		t.Fatalf("Find(NaN) = %d, %v", v, ok)
	}
	if v, ok := Find(tab, math.Copysign(0, -1)); !ok || v != 2 {
		t.Fatalf("Find(-0) = %d, %v", v, ok)
	}
	if _, ok := Find(tab[1:], nan); ok {
		t.Fatal("found NaN in a numeric table")
	}
}

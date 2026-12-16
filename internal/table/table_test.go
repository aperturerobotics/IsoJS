package table

import "testing"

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

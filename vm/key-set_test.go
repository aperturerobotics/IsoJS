package vm

import "testing"

func TestKeySetKeepsKeysAsItGrows(t *testing.T) {
	var s keySet
	for n := Atom(1); n <= 40; n++ {
		if s.has(n) {
			t.Fatalf("has %d before it was added", n)
		}
		s.add(n)
		for k := Atom(1); k <= n; k++ {
			if !s.has(k) {
				t.Fatalf("lost %d after adding %d", k, n)
			}
		}
	}
}

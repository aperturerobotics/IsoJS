package vm

import (
	"math/rand/v2"
	"testing"
)

// TestIdSetMatchesMap adds random ids, dense, sparse and repeated, including
// 0 and the largest id below NoID, and checks every Add against a Go map
// across several table doublings.
func TestIdSetMatchesMap(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	var s IdSet
	want := map[Id]bool{}
	for i := range 20000 {
		var id Id
		switch i % 4 {
		case 0:
			id = Id(rng.IntN(512))
		case 1:
			id = Id(rng.Uint32N(uint32(NoID)))
		case 2:
			id = Id(i)
		default:
			id = Id(i * 64)
		}
		if i == 7 {
			id = NoID - 1
		}
		if got := s.Add(id); got != !want[id] {
			t.Fatalf("add %d: got %v, want %v", id, got, !want[id])
		}
		want[id] = true
	}
	if s.n != len(want) || 2*s.n > len(s.slots) {
		t.Fatalf("set holds %d in %d slots, want %d at most half full", s.n, len(s.slots), len(want))
	}
}

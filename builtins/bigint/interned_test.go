package bigint

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

// TestInternedPruneDead checks that pruning drops unreached entries and
// promotes a live collision into a primary slot it frees.
func TestInternedPruneDead(t *testing.T) {
	// A zero-value interner tolerates PruneDead and allocates on Add.
	var in Interned
	in.PruneDead(func(vm.Id) bool { return false })
	in.Add(99, 1)
	in.Add(99, 2)
	in.Add(7, 3)

	// Dropping the primary entry of hash 99 promotes its live collision.
	in.PruneDead(func(id vm.Id) bool { return id != 1 })
	if in.byHash[99] != 2 || in.byHash[7] != 3 || len(in.collided) != 0 {
		t.Fatalf("after pruning id 1: byHash %v collided %v", in.byHash, in.collided)
	}

	// A dead collision is dropped and its live primary kept.
	in.Add(7, 4)
	in.PruneDead(func(id vm.Id) bool { return id != 4 })
	if in.byHash[7] != 3 || len(in.collided) != 0 {
		t.Fatalf("after pruning id 4: byHash %v collided %v", in.byHash, in.collided)
	}

	// Pruning everything empties both tables.
	in.PruneDead(func(vm.Id) bool { return false })
	if len(in.byHash) != 0 || len(in.collided) != 0 {
		t.Fatalf("after pruning all: byHash %v collided %v", in.byHash, in.collided)
	}
}

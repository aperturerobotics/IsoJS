package bigint

import (
	"github.com/aperturerobotics/isojs/vm"
)

// Interned deduplicates live heap BigInt objects by value hash.
type Interned struct {
	byHash   map[uint64]vm.Id
	collided []collidedEntry
}

// NewInterned constructs an empty BigInt interner.
func NewInterned() *Interned {
	return &Interned{byHash: make(map[uint64]vm.Id, 16)}
}

// HeapBytes returns an estimated byte footprint of the interner tables.
func (in *Interned) HeapBytes() int {
	return len(in.byHash)*24 + cap(in.collided)*16
}

// Add inserts id under hash h into the interner.
func (in *Interned) Add(h uint64, id vm.Id) {
	// Store the first entry in byHash and overflow hash collisions to collided.
	if in.byHash == nil {
		in.byHash = make(map[uint64]vm.Id, 16)
	}
	if _, exists := in.byHash[h]; exists {
		in.collided = append(in.collided, collidedEntry{hash: h, id: id})
		return
	}
	in.byHash[h] = id
}

// Forget removes freed BigInt id of value bn from the interner.
func (in *Interned) Forget(id vm.Id, bn *BigNum) {
	// Remove from byHash (promoting any matching collision) or from collided.
	if in.byHash == nil {
		return
	}
	h := hashBigNum(bn)
	if cur, ok := in.byHash[h]; ok && cur == id {
		delete(in.byHash, h)
		for i, c := range in.collided {
			if c.hash == h {
				in.byHash[h] = c.id
				in.collided[i] = in.collided[len(in.collided)-1]
				in.collided = in.collided[:len(in.collided)-1]
				return
			}
		}
		return
	}
	for i, c := range in.collided {
		if c.id == id {
			in.collided[i] = in.collided[len(in.collided)-1]
			in.collided = in.collided[:len(in.collided)-1]
			return
		}
	}
}

// TraceRefs passes the collector every interned BigInt, which the
// interner keeps until Forget.
func (in *Interned) TraceRefs(visit func(vm.Value)) {
	for _, id := range in.byHash {
		visit(vm.BigValue(id))
	}
	for _, e := range in.collided {
		visit(vm.BigValue(e.id))
	}
}

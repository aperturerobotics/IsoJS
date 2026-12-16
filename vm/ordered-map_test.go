package vm

import (
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
)

// TestOrderedMapModel drives OrderedMap with random sets, deletes, clears and
// compactions over mixed key kinds and checks lookups and insertion order
// against a slice model after every step. Keys reappear after deletion so
// probes must pass over tombstones, and the key space is wide enough for the
// index to grow several times.
func TestOrderedMapModel(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	keyOf := func(n int) MapKey {
		switch n % 3 {
		case 0:
			return MapKey{Kind: KindStr, Big: "k" + strconv.Itoa(n)}
		case 1:
			return MapKey{Kind: KindNum, Bits: uint64(n) << 52}
		default:
			return MapKey{Kind: KindObj, Bits: uint64(n)}
		}
	}
	// entryKeyOf is a key value whose MapKey is k, as Set requires; a
	// string's id is arbitrary because entries match strings by text.
	entryKeyOf := func(k MapKey) Value {
		switch k.Kind {
		case KindStr:
			return Value{Kind: KindStr, Str: StrID(len(k.Big))}
		case KindNum:
			return NumValue(math.Float64frombits(k.Bits))
		default:
			return Value{Kind: KindObj, Obj: Id(k.Bits)}
		}
	}

	// The model holds live keys in insertion order with their values.
	type kv struct {
		k MapKey
		v float64
	}
	var model []kv
	var m OrderedMap
	for step := range 20000 {
		// Pick an operation, weighted toward sets and deletes.
		k := keyOf(rng.IntN(600))
		at := slices.IndexFunc(model, func(e kv) bool { return e.k == k })
		switch op := rng.IntN(100); {
		case op < 55:
			v := float64(step)
			m.Set(k, entryKeyOf(k), NumValue(v))
			if at >= 0 {
				model[at].v = v
			} else {
				model = append(model, kv{k, v})
			}
		case op < 97:
			if got := m.Delete(k); got != (at >= 0) {
				t.Fatalf("step %d: Delete(%v) = %v, want %v", step, k, got, at >= 0)
			}
			if at >= 0 {
				model = slices.Delete(model, at, at+1)
			}
		case op < 98:
			m.Clear()
			model = model[:0]
		default:
			m.Compact()
		}

		// Check the size, one lookup, and on some steps the full order.
		if m.Len() != len(model) {
			t.Fatalf("step %d: Len = %d, want %d", step, m.Len(), len(model))
		}
		probe := keyOf(rng.IntN(600))
		pi := slices.IndexFunc(model, func(e kv) bool { return e.k == probe })
		v, ok := m.Get(probe)
		if ok != (pi >= 0) || (ok && v.Num != model[pi].v) {
			t.Fatalf("step %d: Get(%v) = %v, %v; want present %v", step, probe, v, ok, pi >= 0)
		}
		if step%97 == 0 {
			var pos int
			for i := 0; ; i++ {
				_, val, ok := m.NextEntry(&pos)
				if !ok {
					if i != len(model) {
						t.Fatalf("step %d: iteration ended at %d of %d", step, i, len(model))
					}
					break
				}
				if val.Num != model[i].v {
					t.Fatalf("step %d: entry %d = %v, want %v", step, i, val.Num, model[i].v)
				}
			}
		}
	}
}

// TestOrderedMapStorage checks that a small map holds a small first chunk
// rather than a whole one, and that a map grown past one chunk, then
// compacted, keeps every entry in insertion order.
func TestOrderedMapStorage(t *testing.T) {
	// numKey is the MapKey of the number i, matching its entry key value.
	numKey := func(i int) MapKey { return MapKey{Kind: KindNum, Bits: math.Float64bits(float64(i))} }

	// One entry keeps the first chunk at its minimum capacity.
	var small OrderedMap
	small.Set(numKey(1), NumValue(1), NumValue(1))
	if c := cap(small.entries.chunks[0]); c != firstChunkMin {
		t.Fatalf("one entry map holds a chunk of %d, want %d", c, firstChunkMin)
	}

	// Fill three chunks' worth, delete every even key, and compact.
	n := 3*chunkLen + 5
	var m OrderedMap
	for i := range n {
		m.Set(numKey(i), NumValue(float64(i)), NumValue(float64(i)))
	}
	if c := cap(m.entries.chunks[0]); c != chunkLen {
		t.Fatalf("first chunk grew to %d, want %d", c, chunkLen)
	}
	for i := 0; i < n; i += 2 {
		m.Delete(numKey(i))
	}
	m.Compact()

	// The odd keys remain, in order, each found by lookup.
	keys := m.LiveKeys()
	if len(keys) != n/2 {
		t.Fatalf("%d live keys, want %d", len(keys), n/2)
	}
	for j, k := range keys {
		want := float64(2*j + 1)
		if k.Num != want {
			t.Fatalf("key %d is %v, want %v", j, k.Num, want)
		}
		if v, ok := m.Get(numKey(2*j + 1)); !ok || v.Num != want {
			t.Fatalf("Get(%v) = %v, %v", want, v.Num, ok)
		}
	}
}

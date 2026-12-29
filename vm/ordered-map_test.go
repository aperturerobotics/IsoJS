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
// index to grow several times. Cursors step in between, and each must give the
// first live entry inserted after the last one it gave.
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
			return StrValue(StrID(len(k.Big)))
		case KindNum:
			return NumValue(math.Float64frombits(k.Bits))
		default:
			return ObjValue(Id(k.Bits))
		}
	}

	// The model holds live keys in insertion order with their values.
	type kv struct {
		k   MapKey
		v   float64
		seq int
	}
	var model []kv
	var m OrderedMap

	// A cursor's model is the insertion number it goes on from.
	type cursor struct{ pos, seq int }
	var cursors [8]cursor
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
				model = append(model, kv{k, v, step})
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

		// Step one cursor, restarting it at its end.
		c := &cursors[rng.IntN(len(cursors))]
		next := slices.IndexFunc(model, func(e kv) bool { return e.seq >= c.seq })
		_, got, ok := m.NextEntry(&c.pos)
		if ok != (next >= 0) || (ok && got.Num != model[next].v) {
			t.Fatalf("step %d: cursor gave %v, %v; want model entry %d", step, got.Num, ok, next)
		}
		if ok {
			c.seq = model[next].seq + 1
		} else if rng.IntN(4) == 0 {
			*c = cursor{}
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

// TestOrderedMapChurn checks that sets and deletes in turn keep the storage
// near the live entries' size, for a map that empties and for a queue, whose
// survivors run up to the end and so need no table of positions.
func TestOrderedMapChurn(t *testing.T) {
	numKey := func(i int) MapKey { return MapKey{Kind: KindNum, Bits: math.Float64bits(float64(i))} }
	for _, live := range []int{0, 1, 100} {
		var m OrderedMap
		for i := range 10000 {
			m.Set(numKey(i), NumValue(float64(i)), UndefValue())
			if i >= live {
				m.Delete(numKey(i - live))
			}
		}
		if n := m.entries.Len(); n > 2*live+17 || len(m.kept) > 0 {
			t.Fatalf("%d live entries keep %d stored and %d positions", live, n, len(m.kept))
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

// TestOrderedMapCloneLive checks that a clone holds the live entries in
// order without tombstones, finds each by lookup, and grows on its own.
func TestOrderedMapCloneLive(t *testing.T) {
	// numKey is the MapKey of the number i, matching its entry key value.
	numKey := func(i int) MapKey { return MapKey{Kind: KindNum, Bits: math.Float64bits(float64(i))} }

	// Fill a map, delete every third key, and clone it.
	var m OrderedMap
	for i := range 40 {
		m.Set(numKey(i), NumValue(float64(i)), NumValue(float64(-i)))
	}
	for i := 0; i < 40; i += 3 {
		m.Delete(numKey(i))
	}
	c := m.CloneLive()

	// The clone lists the same live entries, holds no tombstone and finds
	// each key with its value.
	want := m.LiveEntries()
	if got := c.LiveEntries(); len(got) != len(want) || c.Len() != m.Len() || c.entries.Len() != m.Len() {
		t.Fatalf("clone has %d entries (%d stored), want %d", len(got), c.entries.Len(), len(want))
	}
	for j, e := range c.LiveEntries() {
		if e.Key != want[j].Key || e.Val != want[j].Val {
			t.Fatalf("entry %d is %v=%v, want %v=%v", j, e.Key.Num, e.Val.Num, want[j].Key.Num, want[j].Val.Num)
		}
		if v, ok := c.Get(numKey(int(e.Key.Num))); !ok || v != e.Val {
			t.Fatalf("Get(%v) = %v, %v", e.Key.Num, v.Num, ok)
		}
	}

	// Writing to the clone leaves the original alone, and the clone grows.
	for i := 40; i < 100; i++ {
		c.Set(numKey(i), NumValue(float64(i)), UndefValue())
	}
	c.Delete(numKey(1))
	if m.Has(numKey(50)) || !m.Has(numKey(1)) || !c.Has(numKey(99)) || c.Has(numKey(1)) || c.Has(numKey(3)) {
		t.Fatal("clone shares state with the original")
	}

	// An empty map clones to an empty map that still accepts keys.
	e := (&OrderedMap{}).CloneLive()
	e.Set(numKey(7), NumValue(7), UndefValue())
	if !e.Has(numKey(7)) || e.Len() != 1 {
		t.Fatal("empty clone did not accept a key")
	}
}

// TestOrderedMapOscillateEmptyZeroAllocs checks that repeatedly inserting and
// deleting the sole entry in an OrderedMap reuses its first chunk and slot
// table without reallocating.
func TestOrderedMapOscillateEmptyZeroAllocs(t *testing.T) {
	var m OrderedMap
	k := MapKey{Kind: KindNum, Bits: math.Float64bits(1)}
	v := NumValue(1)

	// Warm up the first chunk and slot table once.
	m.Set(k, v, v)
	if !m.Delete(k) || m.Len() != 0 {
		t.Fatalf("warmup delete failed: len=%d", m.Len())
	}

	// Oscillating between 0 and 1 live entries must allocate nothing.
	allocs := testing.AllocsPerRun(100, func() {
		m.Set(k, v, v)
		if !m.Delete(k) {
			t.Fatal("delete returned false")
		}
	})
	if allocs != 0 {
		t.Fatalf("oscillating empty OrderedMap allocated %v times per op, want 0", allocs)
	}
}

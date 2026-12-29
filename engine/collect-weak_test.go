package engine_test

import (
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestCollectWeakEntries checks that a WeakMap or WeakSet does not keep its
// keys: entries for dropped keys go even when a value names its own key, while
// each live key keeps its value, through a chain where one entry's value is the
// next entry's key.
func TestCollectWeakEntries(t *testing.T) {
	// Churn dropped keys past several collections, beside a live chain.
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
	val, err := s.Eval(`
const map = new WeakMap(), set = new WeakSet();
const head = {};
let key = head;
for (let i = 0; i < 50; i++) { const next = { i }; map.set(key, next); set.add(key); key = next; }
key = null;
for (let i = 0; i < 300000; i++) { const k = { i }; map.set(k, { k }); set.add(k); }
let steps = 0, sum = 0;
for (let k = head; map.has(k); k = map.get(k)) { steps++; sum += map.get(k).i; if (!set.has(k)) throw new Error("set lost a live key"); }
steps + "," + sum`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.Format(val), `"50,1225"`; got != want {
		t.Fatalf("chain = %s, want %s", got, want)
	}

	// The dropped keys are gone from the heap and from both tables.
	if _, err := s.VM().CollectStats(); err != nil {
		t.Fatal(err)
	}
	if live := s.VM().Heap.Live(); live > 150000 {
		t.Errorf("live objects = %d after dropping 300000 keys", live)
	}
	tables := 0
	for id := range s.VM().Heap.Len() {
		o := s.VM().Heap.Get(vm.Id(id))
		if o.Kind != vm.ObjWeakMap && o.Kind != vm.ObjWeakSet {
			continue
		}
		tables++
		if n := o.WeakTable().Len(); n > 150000 {
			t.Errorf("weak table holds %d entries after dropping 300000 keys", n)
		}
	}
	if tables != 2 {
		t.Fatalf("found %d weak tables, want 2", tables)
	}
}

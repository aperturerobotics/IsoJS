package engine_test

import (
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// cellLeakSource awaits n promises, each settled by a closure that captured
// the resolver and a payload, and keeps none of them, as an RPC client does
// for each call it completes. counter and bump live across every collection.
const cellLeakSource = `
let hits = 0;
const bump = (() => { let count = 0; return () => ++count; })();
async function call(i) {
  const payload = { i, body: [i, i + 1] };
  let finish;
  const done = new Promise((resolve) => { finish = () => resolve(payload); });
  Promise.resolve().then(() => finish());
  const got = await done;
  hits += got.body[1] - got.i;
  bump();
}
async function run(n) { for (let i = 0; i < n; i++) await call(i); }
`

// TestCollectFreesClosureCells checks that a captured variable lives only as
// long as a closure or frame that names it: the live objects and the cell
// table stay flat between n and 10n completed calls.
func TestCollectFreesClosureCells(t *testing.T) {
	// Run rounds calls in a collecting session and read what stays in use.
	use := func(rounds string) (objs, cells int) {
		s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{Collect: true}})
		val, err := s.Eval(cellLeakSource + `await run(` + rounds + `); hits + "," + bump()`)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := s.Format(val), `"`+rounds+","+rounds[:len(rounds)-1]+`1"`; got != want {
			t.Fatalf("calls = %s, want %s", got, want)
		}
		runs, err := s.VM().CollectStats()
		if err != nil {
			t.Fatal(err)
		}
		if runs == 0 {
			t.Fatal("no collection ran")
		}
		return s.VM().Heap.Live(), len(s.VM().Cells)
	}

	// Ten times the calls may leave at most one trigger gap more in use.
	objs, cells := use("20000")
	moreObjs, moreCells := use("200000")
	t.Logf("20000 calls: %d objects, %d cells; 200000 calls: %d objects, %d cells", objs, cells, moreObjs, moreCells)
	if moreObjs > 2*objs+1<<15 {
		t.Errorf("live objects grew from %d to %d", objs, moreObjs)
	}
	if moreCells > 2*cells+1<<15 {
		t.Errorf("closure cells grew from %d to %d", cells, moreCells)
	}
}

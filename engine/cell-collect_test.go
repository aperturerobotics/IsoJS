package engine_test

import (
	"fmt"
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// TestCellCollection models a host comparing an unchanged namespace before
// and after an act. Each case allocates more than the default cap in total.
func TestCellCollection(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		n                       int
		makeItem, inspect, read string
	}{
		{"arrays", 30000, "[i]", "Object.keys(x)", "[0]"},
		{"objects", 50000, "{id:i,a:i,b:i}", "Object.keys(x)", ".id"},
		{"maps", 20000, "new Map([[0,i]])", "Array.from(x.entries())", ".get(0)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Match the cell host: heap metering, no interpreter collection flag.
			limit := uint64(128 << 20)
			s := engine.NewSessionWithConfig(engine.SessionConfig{Stdout: io.Discard, Limits: vm.Limits{MaxHeapBytes: &limit}})
			s.SetGlobal("__env", vm.ObjValue(s.VM().NewObject()))
			setup := fmt.Sprintf("__env.xs = []; for (let i = 0; i < %d; i++) __env.xs.push(%s);", tc.n, tc.makeItem)
			if _, err := s.ExecuteProgram(t.Context(), setup); err != nil {
				t.Fatal(err)
			}

			// Three temporary lists per value push even the smallest array case
			// past two million allocations. Only the namespace survives the cell.
			src := fmt.Sprintf("const xs = __env.xs; for (let i = 0; i < xs.length; i++) {"+
				"const x = xs[i]; %[1]s; %[1]s; %[1]s; } return xs[xs.length - 1]%[2]s;", tc.inspect, tc.read)
			for i := range 24 {
				value, err := s.ExecuteProgram(t.Context(), src)
				if err != nil || value.Kind != vm.KindNum || value.Num != float64(tc.n-1) {
					t.Fatalf("cell %d: %v, %v", i+1, value, err)
				}
			}

			// Check pacing separately from the script result.
			runs, err := s.VM().CollectStats()
			if err != nil || runs == 0 || runs > 24 {
				t.Fatalf("collections: %d, %v", runs, err)
			}
			t.Logf("24 cells, %d collections, %d slots", runs, s.VM().Heap.Len())
		})
	}
}

// TestCellLimitKeepsLiveObjects fills the arena over many small REPL calls.
// A full scan for each of the last few allocations would swamp the work.
func TestCellLimitKeepsLiveObjects(t *testing.T) {
	// Retain every array so the collector cannot make room indefinitely.
	limit := uint64(8192)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{MaxObjects: &limit}})
	if _, err := s.Eval("const keep=[]"); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if _, err := s.Eval("for(let i=0;i<100;i++) keep.push([i]); keep.length"); err != nil {
			break
		}
	}

	// The cap must still stop execution without a scan per cell.
	if f := s.VM().Fatal; f == nil || f.Kind != vm.DiagnosticObjectLimitExceeded {
		t.Fatalf("expected object limit, got %v", f)
	}
	if runs, err := s.VM().CollectStats(); err != nil || runs == 0 || runs > 8 {
		t.Fatalf("collections: %d, %v", runs, err)
	}
}

// TestCellSnapshotReuse checks a collected session restored into a new VM.
func TestCellSnapshotReuse(t *testing.T) {
	// Keep a closure and a Map among the temporary lists.
	limit := uint64(12000)
	fresh := func() *engine.Session {
		return engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{MaxObjects: &limit}})
	}
	s := fresh()
	if _, err := s.Eval("const keep=new Map([[1,42]]); const read=()=>keep.get(1)"); err != nil {
		t.Fatal(err)
	}

	// Leave free slots in the snapshot after collecting the first cell.
	const cell = "for (let i = 0; i < 4000; i++) Object.keys([i]); return read()"
	run := func() {
		t.Helper()
		value, err := s.ExecuteProgram(t.Context(), cell)
		if err != nil || value.Num != 42 {
			t.Fatalf("restored binding: %v, %v", value, err)
		}
	}
	run()
	if _, err := s.Eval("read()"); err != nil {
		t.Fatal(err)
	}
	if s.VM().Heap.Live() >= s.VM().Heap.Len()/2 {
		t.Fatal("expected free slots before saving")
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// A restored arena has slots for garbage but no saved free list.
	s = fresh()
	if err := s.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	run()
}

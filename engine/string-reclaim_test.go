package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// stringCell makes about 60000 temporary strings and almost no objects.
const stringCell = `let n = 0; for (let i = 0; i < 20000; i++) { const s = "k" + i + ":"; n += s.length; } return n`

// TestCellCollectsStrings checks that a session whose cells make strings but
// few objects reuses the slots, so its table stays near one cell's strings.
func TestCellCollectsStrings(t *testing.T) {
	limit := uint64(128 << 20)
	s := engine.NewSessionWithConfig(engine.SessionConfig{Limits: vm.Limits{MaxHeapBytes: &limit}})
	var first int
	for i := range 40 {
		if _, err := s.ExecuteProgram(t.Context(), stringCell); err != nil {
			t.Fatalf("cell %d: %v", i+1, err)
		}
		if i == 0 {
			first = s.VM().Atoms.Len()
		}
	}
	runs, err := s.VM().CollectStats()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d slots after 1 cell, %d after 40, %d collections", first, s.VM().Atoms.Len(), runs)
	if got := s.VM().Atoms.Len(); got > 3*first {
		t.Fatalf("string table grew from %d to %d slots", first, got)
	}
}

// TestRestoreDropsDeadStrings checks that a restore holds the strings a
// session can reach and not a slot for each one it ever made.
func TestRestoreDropsDeadStrings(t *testing.T) {
	// Keep one string made before the garbage and one made after it.
	s := engine.NewSession(io.Discard)
	if _, err := s.Eval(`let one = 1, two = 2; let a = "first" + one; for (let i = 0; i < 300000; i++) { "k" + i; } let b = "last" + two;`); err != nil {
		t.Fatal(err)
	}
	blob, err := s.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	// The restored session reads both and holds few slots.
	r := engine.NewSession(io.Discard)
	if err := r.RestoreSnapshot(blob); err != nil {
		t.Fatal(err)
	}
	value, err := r.ExecuteProgram(t.Context(), `return a + b`)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.VM().Atoms.Get(value.Str()); got != "first1last2" {
		t.Fatalf("restored strings: %q", got)
	}

	// Garbage made after the restore is collected, and the strings survive it.
	for range 8 {
		if _, err := r.ExecuteProgram(t.Context(), stringCell); err != nil {
			t.Fatal(err)
		}
	}
	if value, err = r.ExecuteProgram(t.Context(), `return a + b`); err != nil || r.VM().Atoms.Get(value.Str()) != "first1last2" {
		t.Fatalf("strings after collecting: %v, %v", value, err)
	}
	t.Logf("saved table %d slots, restored %d in use, snapshot %d bytes", s.VM().Atoms.Len(), r.VM().Atoms.Live(), len(blob))
	if live := r.VM().Atoms.Live(); live > 20000 {
		t.Fatalf("restored table has %d slots in use", live)
	}
}

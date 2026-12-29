package vm

import (
	"encoding/binary"
	"errors"
	"reflect"
	"slices"
	"testing"
)

// TestSnapshotRefusesOtherBuilds checks that a snapshot restores only into
// the isojs build that wrote it. Another build numbers opcodes and lays out
// strings differently, so restoring its snapshot would run the wrong code.
func TestSnapshotRefusesOtherBuilds(t *testing.T) {
	// A snapshot of this build restores.
	v := New(RunHost{}, Limits{}, NewStrings())
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := New(RunHost{}, Limits{}, NewStrings()).RestoreSnapshot(blob, nil); err != nil {
		t.Fatalf("same build: %v", err)
	}

	// The same bytes under another build identity are refused.
	build := snapshotBuild()
	other := slices.Clone(blob)
	other[14] ^= 1
	target := New(RunHost{}, Limits{}, NewStrings())
	heap := target.Heap.Len()
	if err := target.RestoreSnapshot(other, nil); !errors.Is(err, ErrSnapshotIncompatible) {
		t.Fatalf("other build %q: got %v", build, err)
	}
	if target.Heap.Len() != heap {
		t.Fatal("a refused snapshot changed the heap")
	}

	// A version 7 blob, which carried no build identity, is refused too.
	old := slices.Clone(blob)
	binary.LittleEndian.PutUint32(old[8:12], 7)
	if err := target.RestoreSnapshot(old, nil); !errors.Is(err, ErrSnapshotIncompatible) {
		t.Fatalf("version 7: got %v", err)
	}

	// A header cut inside the build identity is malformed, not incompatible.
	if err := target.RestoreSnapshot(blob[:14+len(build)-1], nil); err == nil || errors.Is(err, ErrSnapshotIncompatible) {
		t.Fatalf("truncated header: got %v", err)
	}
}

// TestSnapshotKeepsEveryProtoField checks that snapProto stores every
// FuncProto field, so a restored function runs as the saved one did. A field
// added to FuncProto without a snapshot counterpart fails here; ICSlots is
// stored as its length, since cached shapes do not survive a restore, and
// InstProps, a size hint the restored run relearns, restores 0. Body is
// derived from Code by classifyBody on restore.
func TestSnapshotKeepsEveryProtoField(t *testing.T) {
	stored := reflect.TypeFor[snapProto]()
	for f := range reflect.TypeFor[FuncProto]().Fields() {
		name := f.Name
		if name == "ICSlots" {
			name = "ICLen"
		}
		if name == "InstProps" || name == "Body" {
			continue
		}
		if _, ok := stored.FieldByName(name); !ok {
			t.Errorf("snapProto has no field for FuncProto.%s", f.Name)
		}
	}
}

// TestPutSavedClearsSplitsForSnapshot checks that recycling a SavedFrame that
// held nested generator Splits clears Splits before reuse so SaveSnapshot and
// RestoreSnapshot succeed on a fresh suspended generator.
func TestPutSavedClearsSplitsForSnapshot(t *testing.T) {
	// Park a SavedFrame carrying non-empty Above and Splits, then recycle it.
	v := New(RunHost{}, Limits{}, NewStrings())
	proto := &FuncProto{
		Name:  v.Atoms.Intern("g"),
		IsGen: true,
		Code:  []Op{{Code: OpUndef}, {Code: OpReturn}},
	}
	v.Protos = append(v.Protos, proto)
	saved := &SavedFrame{
		Frame:   &Frame{Func: proto},
		Parked:  true,
		Started: true,
		Above:   []*Frame{{Func: proto}},
		Splits:  [][2]uint32{{0, 0}},
	}
	v.putSaved(saved)

	// Take the recycled record for a fresh suspended generator and round-trip a snapshot.
	reused := v.takeSaved()
	if len(reused.Splits) != 0 || len(reused.Above) != 0 {
		t.Fatalf("recycled SavedFrame kept Splits=%v Above=%v", reused.Splits, reused.Above)
	}
	reused.Frame = &Frame{Func: proto, Kind: FrameKind{Tag: FrameKindGenerator}}
	reused.Parked = true
	genObj := NewObj(v.Realm.ObjectProto, ObjGenerator)
	gs := v.Heap.newGenState()
	gs.Status, gs.Saved = GenSuspended, reused
	genObj.SetGen(gs)
	g := v.Alloc(genObj)
	reused.Frame.Kind.GenID = g
	v.Global("gen", ObjValue(g))

	// Save and restore must accept the recycled SavedFrame cleanly.
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatalf("SaveSnapshot failed: %v", err)
	}
	restored := New(RunHost{}, Limits{}, NewStrings())
	if err := restored.RestoreSnapshot(blob, nil); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
}

// TestGlobalReadLeafBindingTDZ checks that globalReadLeaf refuses a bound
// lexical cell holding KindUninit so OpGetGlobal falls back to execOp and
// raises TDZ ReferenceError, and returns the cell once initialized.
func TestGlobalReadLeafBindingTDZ(t *testing.T) {
	// Install a bound lexical global cell in TDZ (KindUninit).
	v := New(RunHost{}, Limits{}, NewStrings())
	cellIdx := uint32(len(v.Cells))
	v.Cells = append(v.Cells, UninitValue())
	v.Globals = append(v.Globals, Value{Kind: kindBinding, ref: cellIdx})
	if got := v.globalReadLeaf(len(v.Globals) - 1); got != nil {
		t.Fatalf("globalReadLeaf returned %+v for uninitialized binding cell, want nil", *got)
	}

	// Initialize the cell and confirm globalReadLeaf returns its pointer.
	v.Cells[cellIdx] = NumValue(42)
	got := v.globalReadLeaf(len(v.Globals) - 1)
	if got == nil || got.Kind != KindNum || got.Num != 42 {
		t.Fatalf("globalReadLeaf after init = %v, want 42", got)
	}
}

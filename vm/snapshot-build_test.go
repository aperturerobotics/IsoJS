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

package vm

import (
	"encoding/binary"
	"errors"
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

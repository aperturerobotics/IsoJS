package iterator

import (
	"errors"
	"math"
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

// TestRestoreHelperSnapshotRejectsCraftedInputs checks that restoreHelperSnapshot
// enforces per-Op invariants on Helper.many, state, slice lengths, buf kind,
// and chunk/window size so crafted snapshots cannot cause nil-deref or OOB panics.
func TestRestoreHelperSnapshotRejectsCraftedInputs(t *testing.T) {
	// Build minimal valid snapshots for single-source and multi-source ops.
	baseVals := []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}
	multiSnap := func(op HelperOp, mode zipMode, at, size, nIters, nNexts, nPad int64, buf vm.Value, vals []vm.Value, atoms []vm.Atom, keyed, partial, ended bool, open []bool) vm.HostSnapshot {
		allVals := append(append([]vm.Value{}, baseVals...), buf)
		allVals = append(allVals, vals...)
		allBools := append([]bool{false, true, keyed, partial, ended}, open...)
		return vm.HostSnapshot{
			Kind:   "iterator.Helper",
			Vals:   allVals,
			Atoms:  atoms,
			Strs:   []string{"test"},
			Ints:   []int64{int64(op), int64(HelperSuspended), int64(mode), at, size, nIters, nNexts, nPad},
			Floats: []float64{0, 0},
			Bools:  allBools,
		}
	}

	// Verify valid multi-source snapshots restore cleanly.
	validCases := map[string]vm.HostSnapshot{
		"concat":  multiSnap(HelperConcat, zipShortest, 1, 0, 2, 2, 0, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}, nil, false, false, false, nil),
		"zip":     multiSnap(HelperZip, zipLongest, 0, 0, 1, 1, 1, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.NumVal(0)}, []vm.Atom{1}, true, false, false, []bool{true}),
		"chunks":  multiSnap(HelperChunks, zipShortest, 0, 3, 0, 0, 0, vm.UndefVal(), nil, nil, false, false, false, nil),
		"windows": multiSnap(HelperWindows, zipShortest, 0, 2, 0, 0, 0, vm.ObjVal(0), nil, nil, false, true, false, nil),
	}
	for name, hs := range validCases {
		if _, err := restoreHelperSnapshot(hs); err != nil {
			t.Fatalf("valid %s snapshot rejected: %v", name, err)
		}
	}

	// Verify every crafted violation returns ErrSnapshotCorrupt.
	badCases := map[string]vm.HostSnapshot{
		"HelperRunning rejected": {
			Kind: "iterator.Helper", Vals: baseVals, Strs: []string{"map"},
			Ints: []int64{int64(HelperMap), int64(HelperRunning)}, Floats: []float64{0, 0}, Bools: []bool{false, false},
		},
		"multi-source op missing many": {
			Kind: "iterator.Helper", Vals: baseVals, Strs: []string{"zip"},
			Ints: []int64{int64(HelperZip), int64(HelperStart)}, Floats: []float64{0, 0}, Bools: []bool{false, false},
		},
		"chunks op missing many": {
			Kind: "iterator.Helper", Vals: baseVals, Strs: []string{"chunks"},
			Ints: []int64{int64(HelperChunks), int64(HelperStart)}, Floats: []float64{0, 0}, Bools: []bool{false, false},
		},
		"single-source op carrying many": multiSnap(HelperMap, zipShortest, 0, 0, 0, 0, 0, vm.UndefVal(), nil, nil, false, false, false, nil),
		"concat nNexts != nIters":        multiSnap(HelperConcat, zipShortest, 0, 0, 2, 1, 0, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}, nil, false, false, false, nil),
		"concat at > nIters":             multiSnap(HelperConcat, zipShortest, 3, 0, 2, 2, 0, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}, nil, false, false, false, nil),
		"zip open len mismatch":          multiSnap(HelperZip, zipShortest, 0, 0, 2, 2, 0, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}, nil, false, false, false, []bool{true}),
		"zip longest pad len mismatch":   multiSnap(HelperZip, zipLongest, 0, 0, 1, 1, 0, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal()}, nil, false, false, false, []bool{true}),
		"zip keyed keys len mismatch":    multiSnap(HelperZip, zipShortest, 0, 0, 2, 2, 0, vm.UndefVal(), []vm.Value{vm.UndefVal(), vm.UndefVal(), vm.UndefVal(), vm.UndefVal()}, []vm.Atom{1}, true, false, false, []bool{true, true}),
		"chunks size zero":               multiSnap(HelperChunks, zipShortest, 0, 0, 0, 0, 0, vm.UndefVal(), nil, nil, false, false, false, nil),
		"windows size past MaxUint32":    multiSnap(HelperWindows, zipShortest, 0, math.MaxUint32+1, 0, 0, 0, vm.UndefVal(), nil, nil, false, false, false, nil),
		"chunks non-object buf":          multiSnap(HelperChunks, zipShortest, 0, 2, 0, 0, 0, vm.NumVal(123), nil, nil, false, false, false, nil),
	}
	for name, hs := range badCases {
		t.Run(name, func(t *testing.T) {
			if _, err := restoreHelperSnapshot(hs); !errors.Is(err, vm.ErrSnapshotCorrupt) {
				t.Fatalf("restoreHelperSnapshot = %v, want ErrSnapshotCorrupt", err)
			}
		})
	}
}

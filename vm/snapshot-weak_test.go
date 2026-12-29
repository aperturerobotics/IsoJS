package vm

import (
	"bytes"
	"encoding/gob"
	"strings"
	"testing"
)

// corruptSnapshot returns blob with its decoded payload changed by change.
func corruptSnapshot(t *testing.T, blob []byte, change func(*vmSnapshot)) []byte {
	t.Helper()
	end := 14 + len(snapshotBuild())
	var snap vmSnapshot
	if err := gob.NewDecoder(bytes.NewReader(blob[end:])).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	change(&snap)
	buf := bytes.NewBuffer(bytes.Clone(blob[:end]))
	if err := gob.NewEncoder(buf).Encode(&snap); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestRestoreSnapshotRefusesBadWeakReferences checks that a restore refuses
// weak references outside the heap and missing or misplaced payloads, before it
// changes the VM, and accepts the references that may be absent.
func TestRestoreSnapshotRefusesBadWeakReferences(t *testing.T) {
	// Save a WeakRef, and a registry with one registration and one cleanup that
	// is due, each with a token.
	v := New(RunHost{}, Limits{}, NewStrings())
	target, token := v.Alloc(NewObj(NoID, ObjPlain)), v.Alloc(NewObj(NoID, ObjPlain))
	ref, registry := v.NewWeakRef(NoID, target), v.NewFinalizationRegistry(NoID, UndefValue())
	v.RegisterFinalization(v.Heap.Get(registry.Obj()).Finalization(), target, NumValue(1), token)
	for _, val := range []Value{ref, registry, ObjValue(target), ObjValue(token)} {
		v.GlobalNames = append(v.GlobalNames, v.Names.Value)
		v.Globals = append(v.Globals, val)
	}
	v.RegisterFinalization(v.Heap.Get(registry.Obj()).Finalization(), v.Alloc(NewObj(NoID, ObjPlain)), NumValue(2), token)
	v.collect()
	blob, err := v.SaveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	past := Id(v.Heap.Len())
	cell := func(s *vmSnapshot) *snapFinalizationCell { return &s.Objs[registry.Obj()].Finalization.Cells[0] }
	due := func(s *vmSnapshot) *snapFinalizationCell { return &s.Objs[registry.Obj()].Finalization.Ready[0] }

	// Each of these is refused and leaves the VM as it was.
	for name, change := range map[string]func(*vmSnapshot){
		"WeakRef target past the heap":  func(s *vmSnapshot) { s.Objs[ref.Obj()].WeakRef.Target = past },
		"WeakRef without data":          func(s *vmSnapshot) { s.Objs[ref.Obj()].WeakRef = nil },
		"WeakRef data on another kind":  func(s *vmSnapshot) { s.Objs[target].WeakRef = &snapWeakRef{Target: NoID} },
		"registration target past heap": func(s *vmSnapshot) { cell(s).Target = past },
		"registration without target":   func(s *vmSnapshot) { cell(s).Target = NoID },
		"registration token past heap":  func(s *vmSnapshot) { cell(s).Token = past },
		"due cleanup with a target":     func(s *vmSnapshot) { due(s).Target = target },
		"due cleanup token past heap":   func(s *vmSnapshot) { due(s).Token = past },
		"registry without data":         func(s *vmSnapshot) { s.Objs[registry.Obj()].Finalization = nil },
		"registry data on another kind": func(s *vmSnapshot) { s.Objs[target].Finalization = &snapFinalization{} },
	} {
		t.Run(name, func(t *testing.T) {
			fresh := New(RunHost{}, Limits{}, NewStrings())
			heap, strs := fresh.Heap.Len(), fresh.Atoms.Len()
			err := fresh.RestoreSnapshot(corruptSnapshot(t, blob, change), nil)
			if err == nil || !strings.Contains(err.Error(), "invalid isojs snapshot") {
				t.Fatalf("restore = %v, want an invalid snapshot", err)
			}
			if fresh.Heap.Len() != heap || fresh.Atoms.Len() != strs {
				t.Error("a refused snapshot changed the VM")
			}
		})
	}

	// A lost WeakRef target and a registration without a token restore, and the
	// next collection reads them.
	fresh := New(RunHost{}, Limits{}, NewStrings())
	if err := fresh.RestoreSnapshot(corruptSnapshot(t, blob, func(s *vmSnapshot) {
		s.Objs[ref.Obj()].WeakRef.Target = NoID
		cell(s).Token = NoID
	}), nil); err != nil {
		t.Fatal(err)
	}
	fresh.collect()
	if _, err := fresh.CollectStats(); err != nil {
		t.Fatal(err)
	}
	if d := fresh.Heap.Get(registry.Obj()).Finalization(); d.registered.live != 1 || d.ready.live != 1 {
		t.Errorf("restored registry has %d registrations and %d due, want 1 and 1", d.registered.live, d.ready.live)
	}

	// The token still unregisters both after an intact restore.
	fresh = New(RunHost{}, Limits{}, NewStrings())
	if err := fresh.RestoreSnapshot(blob, nil); err != nil {
		t.Fatal(err)
	}
	fresh.collect()
	d := fresh.Heap.Get(registry.Obj()).Finalization()
	if !d.Unregister(token) || d.registered.live != 0 || d.ready.live != 0 {
		t.Errorf("after unregister, the restored registry has %d registrations and %d due, want none", d.registered.live, d.ready.live)
	}
}

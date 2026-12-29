package engine

import "github.com/aperturerobotics/isojs/vm"

// SaveSnapshot serializes the session's full VM state (globals, __env,
// closures, upvalue cells, objects, arrays, Maps, Sets, typed arrays, and
// compiled prototypes) into a binary snapshot.
func (s *Session) SaveSnapshot() ([]byte, error) {
	return s.vm.SaveSnapshot()
}

// RestoreSnapshot restores the session's VM state from a snapshot produced by
// SaveSnapshot, rebinding all built-in and registered host native functions.
func (s *Session) RestoreSnapshot(data []byte) error {
	// Replace the VM's state.
	if err := s.vm.RestoreSnapshot(data, s.natives); err != nil {
		return err
	}

	// Forget the modules and pending calls of the old run, which name slots of
	// the heap that the restore replaced.
	s.restores++
	clear(s.pendingAsync)
	clear(s.esmModules)
	clear(s.esmAliases)
	clear(s.esmResolved)

	// Reset reusable compile tables and CommonJS module caches for the new heap.
	s.compileAtoms.Reset()
	s.compileAtomMap = nil
	clear(s.loader.loaded)
	clear(s.loader.namespaces)

	// Resync the names from the restored globals. A globalThis holds the
	// program's vars as enumerable properties.
	clear(s.vars)
	for a := range s.vm.GlobalMap {
		s.vars[s.vm.Atoms.Text(a)] = struct{}{}
	}
	if s.vm.GlobalObj != vm.NoID && int(s.vm.GlobalObj) < s.vm.Heap.Len() {
		for _, p := range s.vm.Heap.Get(s.vm.GlobalObj).Props.List {
			if p.Flags&vm.PropEnumerable != 0 && !s.vm.Atoms.IsSymbol(p.Key) {
				s.vars[s.vm.Atoms.Text(p.Key)] = struct{}{}
			}
		}
	}
	return nil
}

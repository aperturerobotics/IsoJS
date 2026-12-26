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
	clear(s.loader.loaded)
	clear(s.loader.namespaces)

	// Resync session vars map from restored GlobalMap.
	s.vars = make(map[string]vm.Value, len(s.vm.GlobalMap))
	for a, val := range s.vm.GlobalMap {
		s.vars[s.vm.Atoms.Text(a)] = val
	}
	return nil
}

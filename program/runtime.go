package program

// Runtime provides compilation, snapshot capture/restore, and setup configuration
// for Programs.
type Runtime struct {
	setup RuntimeSetup

	// StartFn compiles code and prepares a fresh Running instance or returns a compile-failure Outcome.
	StartFn func(rt *Runtime, code Code, entryProto int, opts *ProgramOptions) (*Running, *Outcome)
	// StartForResumeFn prepares a fresh Running instance from a SnapshotHeader before restoring state.
	StartForResumeFn func(rt *Runtime, header SnapshotHeader) (*Running, error)
	// CaptureFn captures a VM state into a Snapshot or returns a Refusal.
	CaptureFn func(vm *VM, params CaptureParams) (Snapshot, *Refusal)
	// RestoreFn restores snapshot state into a freshly prepared VM.
	RestoreFn func(vm *VM, state *Snapshot) error
	// ToBytesFn encodes a Snapshot to bytes.
	ToBytesFn func(state *Snapshot) []byte
	// FromBytesFn decodes a Snapshot from bytes.
	FromBytesFn func(data []byte) (Snapshot, error)
}

// NewRuntime creates a Runtime with the provided setup configuration.
func NewRuntime(setup RuntimeSetup) *Runtime {
	if setup.CompileStackBytes == 0 {
		setup.CompileStackBytes = DefaultCompileStackBytes
	}
	return &Runtime{setup: setup}
}

// Setup returns a copy of the runtime configuration.
func (rt *Runtime) Setup() RuntimeSetup {
	if rt == nil {
		return RuntimeSetup{CompileStackBytes: DefaultCompileStackBytes}
	}
	s := rt.setup
	if s.CompileStackBytes == 0 {
		s.CompileStackBytes = DefaultCompileStackBytes
	}
	return s
}

func (rt *Runtime) startProgram(code Code, entryProto int, opts *ProgramOptions) (*Running, *Outcome) {
	if rt != nil && rt.StartFn != nil {
		return rt.StartFn(rt, code, entryProto, opts)
	}
	vm, failed := newEngineVM(code, opts)
	if failed != nil {
		return nil, failed
	}
	return NewWithEntry(vm, code.Source, entryProto, code.TypeScript), nil
}

func (rt *Runtime) captureSnapshot(vm *VM, params CaptureParams) (Snapshot, *Refusal) {
	// Honor a custom capture hook when provided.
	if rt != nil && rt.CaptureFn != nil {
		return rt.CaptureFn(vm, params)
	}

	// Snapshot the real engine.Session when present.
	data := []byte(params.Code)
	if vm != nil && vm.EngineSession != nil {
		raw, err := vm.EngineSession.SaveSnapshot()
		if err != nil {
			return Snapshot{}, &Refusal{
				Kind:    RefusalOther,
				Message: err.Error(),
			}
		}
		data = raw
	}
	return Snapshot{
		Header: SnapshotHeader{
			Code:       params.Code,
			TypeScript: params.TypeScript,
			Active:     params.Active,
			Carried:    params.Carried,
			IsSession:  vm.Session != nil,
		},
		Data: data,
	}, nil
}

func (rt *Runtime) snapshotToBytes(state *Snapshot) []byte {
	if rt != nil && rt.ToBytesFn != nil {
		return rt.ToBytesFn(state)
	}
	return state.Data
}

func (rt *Runtime) snapshotFromBytes(data []byte, template SnapshotHeader) (Snapshot, error) {
	if rt != nil && rt.FromBytesFn != nil {
		return rt.FromBytesFn(data)
	}
	copied := make([]byte, len(data))
	copy(copied, data)
	return Snapshot{
		Header: template,
		Data:   copied,
	}, nil
}

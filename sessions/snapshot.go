package sessions

// Snapshot captures a durable session's state for later restoration.
type Snapshot struct {
	buildID      string
	bytecodeHash uint64
	exports      Value
	globals      map[string]Value
	modules      []*CompiledModule
}

// BuildID returns the engine build identifier that created this snapshot.
func (s *Snapshot) BuildID() string {
	if s == nil {
		return ""
	}
	return s.buildID
}

// BytecodeHash returns the hash of the bytecode captured in this snapshot.
func (s *Snapshot) BytecodeHash() uint64 {
	if s == nil {
		return 0
	}
	return s.bytecodeHash
}

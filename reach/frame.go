package reach

// Frame is an active VM call frame.
type Frame struct {
	Extra     []Value
	Upvals    []uint32
	Kind      FrameKind
	Generator Id
	Resume    ResumeKind
	Collect   Id
}

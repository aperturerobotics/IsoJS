package reach

// Frame is an active VM call frame.
type Frame struct {
	// Extra is the values the frame holds beyond its stack slots.
	Extra []Value
	// Upvals is the cells of the variables the frame captured.
	Upvals []uint32
	// Kind says whether the frame runs a generator.
	Kind FrameKind
	// Generator is the generator a FrameGenerator frame runs.
	Generator Id
	// Resume says how a generator frame resumes.
	Resume ResumeKind
	// Collect is the object a ResumeCollect frame collects into.
	Collect Id
}

package snapshot

// CallSite records a source offset and optional loaded module index.
type CallSite struct {
	// Offset is the source offset of the call.
	Offset uint32
	// Source is the index of the source containing the call.
	Source uint32
}

// IsProgram reports whether the call site refers to the main program (source 0).
func (c CallSite) IsProgram() bool { return c.Source == 0 }

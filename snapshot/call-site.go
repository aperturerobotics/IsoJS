package snapshot

// CallSite records a source offset and optional loaded module index.
type CallSite struct {
	Offset uint32
	Source uint32
}

// IsProgram reports whether the call site refers to the main program (source 0).
func (c CallSite) IsProgram() bool { return c.Source == 0 }

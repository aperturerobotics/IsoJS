package object

// Failure is a failure the interpreter or host raised, kept on the error
// object so a rethrow reports the same diagnostic.
type Failure struct {
	// Kind is the diagnostic kind's name.
	Kind string
	// Message is the diagnostic message.
	Message string
	// Offset is the source offset of the raising instruction, set when first
	// thrown.
	Offset *uint32
	// Source is the loaded module source index Offset belongs to.
	Source uint32
	// Site is the part of the raising member expression Offset is taken from.
	Site Site
	// Host marks a host's failure: uncaught, it fails as an Error with its
	// message, its kind kept.
	Host bool
	// Trace is the program's stack where it was first thrown, as stack lines.
	Trace *string
}

// Clone returns a deep copy of f, or nil for nil.
func (f *Failure) Clone() *Failure {
	// Copy the struct, then give the copy its own Offset and Trace.
	if f == nil {
		return nil
	}
	c := *f
	c.Offset = clonePtr(f.Offset)
	c.Trace = clonePtr(f.Trace)
	return &c
}

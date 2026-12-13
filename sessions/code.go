package sessions

// Code represents source or precompiled code used to start a session.
type Code struct {
	// Source is the source text to compile, when Module is nil.
	Source string
	// Name is the name the module is reported under.
	Name string
	// Module is the precompiled module, which takes the place of Source when set.
	Module *CompiledModule
}

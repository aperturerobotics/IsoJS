package sessions

// Code represents source or precompiled code used to start a session.
type Code struct {
	Source string
	Name   string
	Module *CompiledModule
}

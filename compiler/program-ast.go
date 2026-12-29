package compiler

// ProgramAST is the root AST node for a parsed JavaScript or TypeScript source.
type ProgramAST struct {
	// Sp is the source span of the whole program.
	Sp Span
	// Body lists the top-level statements in source order.
	Body []Stmt
	// TypeScript reports that the source parsed as TypeScript, whose
	// redeclaration rules differ.
	TypeScript bool
	// ESM reports that the source parsed as an ES module with exports and
	// live module bindings.
	ESM bool
	// PrivateDup is the first repeated private name in a class body. It is
	// reported after every other parse and semantic error, as the
	// reference's class table reports it once the program is checked.
	PrivateDup *CompileError

	// scopeID is one plus the root program scope ID, or zero when unset.
	scopeID int32
}

// Span returns the source span of the program.
func (p *ProgramAST) Span() Span { return p.Sp }

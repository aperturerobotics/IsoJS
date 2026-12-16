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
}

// Span returns the source span of the program.
func (p *ProgramAST) Span() Span { return p.Sp }

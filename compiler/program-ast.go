package compiler

// ProgramAST is the root AST node for a parsed JavaScript or TypeScript source.
type ProgramAST struct {
	// Sp is the source span of the whole program.
	Sp Span
	// Body lists the top-level statements in source order.
	Body []Stmt
}

// Span returns the source span of the program.
func (p *ProgramAST) Span() Span { return p.Sp }

package compiler

// ProgramAST is the root AST node for a parsed JavaScript or TypeScript source.
type ProgramAST struct {
	Sp   Span
	Body []Stmt
}

// Span returns the source span of the program.
func (p *ProgramAST) Span() Span { return p.Sp }

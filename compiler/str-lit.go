package compiler

// StrLit is the AST node for a str literal.
type StrLit struct {
	// Sp is the source span of the node.
	Sp Span
	// Val is the parsed literal value.
	Val string
}

// Span returns the source span of the node.
func (e *StrLit) Span() Span { return e.Sp }

func (e *StrLit) exprNode() {}

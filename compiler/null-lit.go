package compiler

// NullLit is the AST node for a null literal.
type NullLit struct {
	// Sp is the source span of the node.
	Sp Span
}

// Span returns the source span of the node.
func (e *NullLit) Span() Span { return e.Sp }

func (e *NullLit) exprNode() {}

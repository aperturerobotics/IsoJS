package compiler

// ThisExpr is the AST node for a this expression.
type ThisExpr struct {
	// Sp is the source span of the node.
	Sp Span
}

// Span returns the source span of the node.
func (e *ThisExpr) Span() Span { return e.Sp }

func (e *ThisExpr) exprNode() {}

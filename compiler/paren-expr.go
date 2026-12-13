package compiler

// ParenExpr is the AST node for a paren expression.
type ParenExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Expr is the wrapped expression.
	Expr Expr
}

// Span returns the source span of the node.
func (e *ParenExpr) Span() Span { return e.Sp }

func (e *ParenExpr) exprNode() {}

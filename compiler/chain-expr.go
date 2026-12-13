package compiler

// ChainExpr is the AST node for a chain expression.
type ChainExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Expr is the wrapped expression.
	Expr Expr
}

// Span returns the source span of the node.
func (e *ChainExpr) Span() Span { return e.Sp }

func (e *ChainExpr) exprNode() {}

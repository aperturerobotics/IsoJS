package compiler

// SpreadExpr is the AST node for a spread expression.
type SpreadExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Arg is the operand expression, or nil when absent.
	Arg Expr
}

// Span returns the source span of the node.
func (e *SpreadExpr) Span() Span { return e.Sp }

func (e *SpreadExpr) exprNode() {}

package compiler

// AwaitExpr is the AST node for an await expression.
type AwaitExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Arg is the operand expression, or nil when absent.
	Arg Expr
}

// Span returns the source span of the node.
func (e *AwaitExpr) Span() Span { return e.Sp }

func (e *AwaitExpr) exprNode() {}

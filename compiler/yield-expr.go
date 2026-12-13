package compiler

// YieldExpr is the AST node for a yield expression.
type YieldExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Arg is the operand expression, or nil when absent.
	Arg Expr
	// Delegate reports a yield* expression that delegates to another iterable.
	Delegate bool
}

// Span returns the source span of the node.
func (e *YieldExpr) Span() Span { return e.Sp }

func (e *YieldExpr) exprNode() {}

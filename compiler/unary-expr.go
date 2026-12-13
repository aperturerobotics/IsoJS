package compiler

// UnaryExpr is the AST node for a unary expression.
type UnaryExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Op is the operator token text.
	Op string
	// Arg is the operand expression, or nil when absent.
	Arg Expr
}

// Span returns the source span of the node.
func (e *UnaryExpr) Span() Span { return e.Sp }

func (e *UnaryExpr) exprNode() {}

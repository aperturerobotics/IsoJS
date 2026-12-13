package compiler

// UpdateExpr is the AST node for a update expression.
type UpdateExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Op is the operator token text.
	Op string // "++" or "--"
	// Prefix reports whether the operator precedes its operand.
	Prefix bool
	// Arg is the operand expression, or nil when absent.
	Arg Expr
}

// Span returns the source span of the node.
func (e *UpdateExpr) Span() Span { return e.Sp }

func (e *UpdateExpr) exprNode() {}

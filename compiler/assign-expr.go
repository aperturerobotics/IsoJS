package compiler

// AssignExpr is the AST node for an assign expression.
type AssignExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Op is the operator token text.
	Op string // "=", "+=", "-=", etc.
	// Left is the left operand.
	Left Expr
	// Right is the right operand.
	Right Expr
}

// Span returns the source span of the node.
func (e *AssignExpr) Span() Span { return e.Sp }

func (e *AssignExpr) exprNode() {}

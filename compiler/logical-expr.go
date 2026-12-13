package compiler

// LogicalExpr is the AST node for a logical expression.
type LogicalExpr struct {
	// Sp is the source span of the node.
	Sp Span
	// Op is the operator token text.
	Op string // "&&", "||", "??"
	// Left is the left operand.
	Left Expr
	// Right is the right operand.
	Right Expr
}

// Span returns the source span of the node.
func (e *LogicalExpr) Span() Span { return e.Sp }

func (e *LogicalExpr) exprNode() {}

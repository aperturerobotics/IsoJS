package syntax

// CondExpr represents a ternary conditional expression.
type CondExpr struct {
	// Test is the condition.
	Test Expr
	// Consequent is the value when the test is truthy.
	Consequent Expr
	// Alternate is the value when the test is falsy.
	Alternate Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *CondExpr) GetSpan() Span { return n.Span }

func (n *CondExpr) exprNode() {}

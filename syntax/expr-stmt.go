package syntax

// ExprStmt represents an expression evaluated as a statement.
type ExprStmt struct {
	// Expr is the wrapped expression.
	Expr Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ExprStmt) GetSpan() Span { return n.Span }

func (n *ExprStmt) stmtNode() {}

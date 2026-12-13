package syntax

// WithStmt represents a with statement.
type WithStmt struct {
	// Object is the expression whose properties enter scope.
	Object Expr
	// Body is the statement run with the object in scope.
	Body Stmt
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *WithStmt) GetSpan() Span { return n.Span }

func (n *WithStmt) stmtNode() {}

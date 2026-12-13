package syntax

// ReturnStmt represents a return statement.
type ReturnStmt struct {
	// Arg is the returned expression, or nil for a bare return.
	Arg Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ReturnStmt) GetSpan() Span { return n.Span }

func (n *ReturnStmt) stmtNode() {}

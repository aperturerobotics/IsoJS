package syntax

// ThrowStmt represents a throw statement.
type ThrowStmt struct {
	// Arg is the thrown expression.
	Arg Expr
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ThrowStmt) GetSpan() Span { return n.Span }

func (n *ThrowStmt) stmtNode() {}

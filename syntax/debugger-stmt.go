package syntax

// DebuggerStmt represents a debugger statement.
type DebuggerStmt struct {
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *DebuggerStmt) GetSpan() Span { return n.Span }

func (n *DebuggerStmt) stmtNode() {}

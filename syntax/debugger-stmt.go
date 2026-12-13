package syntax

// DebuggerStmt represents a debugger statement.
type DebuggerStmt struct {
	Span Span
}

func (n *DebuggerStmt) GetSpan() Span { return n.Span }

func (n *DebuggerStmt) stmtNode() {}

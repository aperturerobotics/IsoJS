package compiler

// DebuggerStmt is the AST node for a debugger statement.
type DebuggerStmt struct {
	// Sp is the source span of the node.
	Sp Span
}

// Span returns the source span of the node.
func (s *DebuggerStmt) Span() Span { return s.Sp }

func (s *DebuggerStmt) stmtNode() {}

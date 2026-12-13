package compiler

type DebuggerStmt struct {
	Sp Span
}

func (s *DebuggerStmt) Span() Span { return s.Sp }

func (s *DebuggerStmt) stmtNode() {}

package compiler

type BreakStmt struct {
	Sp    Span
	Label string
}

func (s *BreakStmt) Span() Span { return s.Sp }

func (s *BreakStmt) stmtNode() {}

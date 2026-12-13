package compiler

type ContinueStmt struct {
	Sp    Span
	Label string
}

func (s *ContinueStmt) Span() Span { return s.Sp }

func (s *ContinueStmt) stmtNode() {}

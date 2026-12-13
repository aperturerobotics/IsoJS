package compiler

type LabeledStmt struct {
	Sp    Span
	Label string
	Body  Stmt
}

func (s *LabeledStmt) Span() Span { return s.Sp }

func (s *LabeledStmt) stmtNode() {}

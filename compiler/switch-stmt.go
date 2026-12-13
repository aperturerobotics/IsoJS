package compiler

type SwitchStmt struct {
	Sp    Span
	Disc  Expr
	Cases []SwitchCase
}

func (s *SwitchStmt) Span() Span { return s.Sp }

func (s *SwitchStmt) stmtNode() {}

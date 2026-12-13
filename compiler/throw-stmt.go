package compiler

type ThrowStmt struct {
	Sp  Span
	Arg Expr
}

func (s *ThrowStmt) Span() Span { return s.Sp }

func (s *ThrowStmt) stmtNode() {}

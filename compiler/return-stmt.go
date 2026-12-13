package compiler

type ReturnStmt struct {
	Sp  Span
	Arg Expr
}

func (s *ReturnStmt) Span() Span { return s.Sp }

func (s *ReturnStmt) stmtNode() {}

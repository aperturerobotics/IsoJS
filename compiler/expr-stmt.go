package compiler

type ExprStmt struct {
	Sp   Span
	Expr Expr
}

func (s *ExprStmt) Span() Span { return s.Sp }

func (s *ExprStmt) stmtNode() {}

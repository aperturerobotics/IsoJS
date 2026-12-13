package compiler

type IfStmt struct {
	Sp   Span
	Test Expr
	Cons Stmt
	Alt  Stmt
}

func (s *IfStmt) Span() Span { return s.Sp }

func (s *IfStmt) stmtNode() {}

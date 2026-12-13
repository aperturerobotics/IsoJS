package compiler

type WhileStmt struct {
	Sp   Span
	Test Expr
	Body Stmt
}

func (s *WhileStmt) Span() Span { return s.Sp }

func (s *WhileStmt) stmtNode() {}

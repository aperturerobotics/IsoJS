package compiler

type DoWhileStmt struct {
	Sp   Span
	Body Stmt
	Test Expr
}

func (s *DoWhileStmt) Span() Span { return s.Sp }

func (s *DoWhileStmt) stmtNode() {}

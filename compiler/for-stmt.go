package compiler

type ForStmt struct {
	Sp       Span
	InitDecl *VarDecl
	InitExpr Expr
	Test     Expr
	Update   Expr
	Body     Stmt
}

func (s *ForStmt) Span() Span { return s.Sp }

func (s *ForStmt) stmtNode() {}

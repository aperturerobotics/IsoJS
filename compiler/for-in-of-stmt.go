package compiler

type ForInOfStmt struct {
	Sp       Span
	IsOf     bool
	IsAwait  bool
	LeftDecl *VarDecl
	LeftExpr Expr
	Right    Expr
	Body     Stmt
}

func (s *ForInOfStmt) Span() Span { return s.Sp }

func (s *ForInOfStmt) stmtNode() {}

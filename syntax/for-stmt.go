package syntax

// ForStmt represents a C-style for loop.
type ForStmt struct {
	InitDecl *VarDecl // mutually exclusive with InitExpr
	InitExpr Expr
	Test     Expr
	Update   Expr
	Body     Stmt
	ScopeID  ScopeID
	Span     Span
}

func (n *ForStmt) GetSpan() Span { return n.Span }

func (n *ForStmt) stmtNode() {}

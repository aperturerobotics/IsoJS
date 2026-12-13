package syntax

// ForInStmt represents a for-in loop.
type ForInStmt struct {
	LeftDecl *VarDecl
	LeftPat  Pat
	LeftExpr Expr
	Right    Expr
	Body     Stmt
	ScopeID  ScopeID
	Span     Span
}

func (n *ForInStmt) GetSpan() Span { return n.Span }

func (n *ForInStmt) stmtNode() {}

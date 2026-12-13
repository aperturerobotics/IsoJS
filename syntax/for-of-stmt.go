package syntax

// ForOfStmt represents a for-of or for-await-of loop.
type ForOfStmt struct {
	Await    bool
	LeftDecl *VarDecl
	LeftPat  Pat
	LeftExpr Expr
	Right    Expr
	Body     Stmt
	ScopeID  ScopeID
	Span     Span
}

func (n *ForOfStmt) GetSpan() Span { return n.Span }

func (n *ForOfStmt) stmtNode() {}

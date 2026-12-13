package syntax

// ForStmt represents a C-style for loop.
type ForStmt struct {
	// InitDecl is the declaration in the init clause, or nil. Mutually exclusive with InitExpr.
	InitDecl *VarDecl
	// InitExpr is the expression in the init clause, or nil.
	InitExpr Expr
	// Test is the loop condition, or nil.
	Test Expr
	// Update is the update expression, or nil.
	Update Expr
	// Body is the loop body.
	Body Stmt
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ForStmt) GetSpan() Span { return n.Span }

func (n *ForStmt) stmtNode() {}

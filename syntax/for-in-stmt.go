package syntax

// ForInStmt represents a for-in loop.
type ForInStmt struct {
	// LeftDecl is the declaration in the loop head, or nil.
	LeftDecl *VarDecl
	// LeftPat is the destructuring pattern target, or nil.
	LeftPat Pat
	// LeftExpr is the assignment target in the loop head when it is not a declaration or pattern.
	LeftExpr Expr
	// Right is the expression whose keys are enumerated.
	Right Expr
	// Body is the loop body.
	Body Stmt
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ForInStmt) GetSpan() Span { return n.Span }

func (n *ForInStmt) stmtNode() {}

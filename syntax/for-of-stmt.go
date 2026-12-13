package syntax

// ForOfStmt represents a for-of or for-await-of loop.
type ForOfStmt struct {
	// Await reports whether this is a for-await-of loop.
	Await bool
	// LeftDecl is the declaration in the loop head, or nil.
	LeftDecl *VarDecl
	// LeftPat is the destructuring pattern target, or nil.
	LeftPat Pat
	// LeftExpr is the assignment target in the loop head when it is not a declaration or pattern.
	LeftExpr Expr
	// Right is the iterable expression.
	Right Expr
	// Body is the loop body.
	Body Stmt
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ForOfStmt) GetSpan() Span { return n.Span }

func (n *ForOfStmt) stmtNode() {}

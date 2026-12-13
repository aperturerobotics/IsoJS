package syntax

// CatchClause represents a catch clause of a try statement.
type CatchClause struct {
	// Param is the bound pattern, or nil for an optional catch binding.
	Param Pat
	// Body is the catch block.
	Body *BlockStmt
	// ScopeID is the catch scope.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

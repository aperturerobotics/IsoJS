package syntax

// CatchClause represents a catch clause of a try statement.
type CatchClause struct {
	Param   Pat // nil for optional catch binding
	Body    *BlockStmt
	ScopeID ScopeID
	Span    Span
}

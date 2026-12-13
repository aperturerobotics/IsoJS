package syntax

// FuncNode holds the shared fields of function declarations, expressions, and methods.
type FuncNode struct {
	// ID is the function name, or nil if anonymous.
	ID *IdentPat
	// Params lists the formal parameters in order.
	Params []Param
	// Body is the function body.
	Body *BlockStmt
	// Async reports whether the function is async.
	Async bool
	// Generator reports whether the function is a generator.
	Generator bool
	// Declare reports whether the function is ambient.
	Declare bool
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// BodyScopeID is the scope of the function body, separate from the parameter scope.
	BodyScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *FuncNode) GetSpan() Span { return n.Span }

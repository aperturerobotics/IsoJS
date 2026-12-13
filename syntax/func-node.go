package syntax

// FuncNode holds the shared fields of function declarations, expressions, and methods.
type FuncNode struct {
	ID          *IdentPat // nil if anonymous
	Params      []Param
	Body        *BlockStmt // nil for TS overload signatures
	Async       bool
	Generator   bool
	Declare     bool
	ScopeID     ScopeID
	BodyScopeID ScopeID
	Span        Span
}

func (n *FuncNode) GetSpan() Span { return n.Span }

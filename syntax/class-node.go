package syntax

// ClassNode holds the shared fields of ClassDecl and ClassExpr.
type ClassNode struct {
	// ID is the class name, or nil if anonymous.
	ID *IdentPat
	// Super is the extends expression, or nil when there is none.
	Super Expr
	// Body lists the class elements in source order.
	Body []ClassElem
	// Abstract reports whether the class is abstract.
	Abstract bool
	// Declare reports whether the class is ambient.
	Declare bool
	// Decorated reports whether the class has decorators.
	Decorated bool
	// ParamProperties reports whether the constructor declares TypeScript parameter properties.
	ParamProperties bool
	// ScopeID is the class scope.
	ScopeID ScopeID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *ClassNode) GetSpan() Span { return n.Span }

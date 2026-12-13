package syntax

// ClassNode holds the shared fields of ClassDecl and ClassExpr.
type ClassNode struct {
	ID              *IdentPat
	Super           Expr
	Body            []ClassElem
	Abstract        bool
	Declare         bool
	Decorated       bool
	ParamProperties bool // TypeScript constructor parameter properties
	ScopeID         ScopeID
	Span            Span
}

func (n *ClassNode) GetSpan() Span { return n.Span }

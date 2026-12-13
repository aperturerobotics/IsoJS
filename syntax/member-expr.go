package syntax

// MemberExpr represents object.prop (Computed=false) or object[prop] (Computed=true).
type MemberExpr struct {
	// Object is the expression whose property is read.
	Object Expr
	// Prop is the property expression for computed access.
	Prop Expr
	// PropName is the static property name when the access is not computed.
	PropName string
	// Computed reports whether this is object[prop] rather than object.prop.
	Computed bool
	// Optional reports whether the access uses optional chaining.
	Optional bool
	// Private reports whether the member name is a private name.
	Private bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *MemberExpr) GetSpan() Span { return n.Span }

func (n *MemberExpr) exprNode() {}

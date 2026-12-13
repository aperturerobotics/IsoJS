package syntax

// MemberExpr represents object.prop (Computed=false) or object[prop] (Computed=true).
type MemberExpr struct {
	Object   Expr
	Prop     Expr
	PropName string
	Computed bool
	Optional bool
	Private  bool
	Span     Span
}

func (n *MemberExpr) GetSpan() Span { return n.Span }

func (n *MemberExpr) exprNode() {}

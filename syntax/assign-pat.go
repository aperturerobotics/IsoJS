package syntax

// AssignPat represents "left = right" (default value in a destructuring pattern or parameter).
type AssignPat struct {
	Left  Pat
	Right Expr
	Span  Span
}

func (n *AssignPat) GetSpan() Span { return n.Span }

func (n *AssignPat) patNode() {}

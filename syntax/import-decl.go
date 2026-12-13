package syntax

// ImportDecl represents an ES/TS import statement.
type ImportDecl struct {
	TypeOnly bool
	Span     Span
}

func (n *ImportDecl) GetSpan() Span { return n.Span }

func (n *ImportDecl) stmtNode() {}

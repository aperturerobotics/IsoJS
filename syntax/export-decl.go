package syntax

// ExportDecl represents an ES/TS export statement.
type ExportDecl struct {
	TypeOnly bool
	Decl     Stmt // optional wrapped declaration
	Span     Span
}

func (n *ExportDecl) GetSpan() Span { return n.Span }

func (n *ExportDecl) stmtNode() {}

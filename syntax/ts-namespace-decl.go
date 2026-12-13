package syntax

// TSNamespaceDecl represents a TypeScript namespace or module declaration.
type TSNamespaceDecl struct {
	Declare  bool
	TypeOnly bool
	Span     Span
}

func (n *TSNamespaceDecl) GetSpan() Span { return n.Span }

func (n *TSNamespaceDecl) stmtNode() {}

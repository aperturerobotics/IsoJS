package syntax

// TSNamespaceDecl represents a TypeScript namespace or module declaration.
type TSNamespaceDecl struct {
	// Declare reports whether the namespace is ambient.
	Declare bool
	// TypeOnly reports whether the namespace has only types and emits no code.
	TypeOnly bool
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSNamespaceDecl) GetSpan() Span { return n.Span }

func (n *TSNamespaceDecl) stmtNode() {}

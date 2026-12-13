package syntax

// TSErasedStmt represents an erasable TypeScript declaration (type alias, interface, declare).
type TSErasedStmt struct {
	// Kind is the erased construct: type, interface or declare. "type", "interface", "declare".
	Kind string
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *TSErasedStmt) GetSpan() Span { return n.Span }

func (n *TSErasedStmt) stmtNode() {}

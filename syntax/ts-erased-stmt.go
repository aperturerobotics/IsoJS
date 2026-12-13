package syntax

// TSErasedStmt represents an erasable TypeScript declaration (type alias, interface, declare).
type TSErasedStmt struct {
	Kind string // "type", "interface", "declare"
	Span Span
}

func (n *TSErasedStmt) GetSpan() Span { return n.Span }

func (n *TSErasedStmt) stmtNode() {}

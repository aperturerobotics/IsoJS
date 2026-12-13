package syntax

// ClassDecl represents a class declaration statement.
type ClassDecl struct {
	// Class is the declared class.
	Class *ClassNode
}

// GetSpan returns the source range covered by the node.
func (n *ClassDecl) GetSpan() Span { return n.Class.Span }

func (n *ClassDecl) stmtNode() {}

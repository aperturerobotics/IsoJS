package syntax

// ClassDecl represents a class declaration statement.
type ClassDecl struct {
	Class *ClassNode
}

func (n *ClassDecl) GetSpan() Span { return n.Class.Span }

func (n *ClassDecl) stmtNode() {}

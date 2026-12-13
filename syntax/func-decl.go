package syntax

// FuncDecl represents a function declaration statement.
type FuncDecl struct {
	// Func is the declared function.
	Func *FuncNode
}

// GetSpan returns the source range covered by the node.
func (n *FuncDecl) GetSpan() Span { return n.Func.Span }

func (n *FuncDecl) stmtNode() {}

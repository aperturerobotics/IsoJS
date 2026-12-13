package syntax

// FuncDecl represents a function declaration statement.
type FuncDecl struct {
	Func *FuncNode
}

func (n *FuncDecl) GetSpan() Span { return n.Func.Span }

func (n *FuncDecl) stmtNode() {}

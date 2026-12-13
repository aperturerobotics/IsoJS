package compiler

// BoolLit is the AST node for a bool literal.
type BoolLit struct {
	// Sp is the source span of the node.
	Sp Span
	// Val is the parsed literal value.
	Val bool
}

// Span returns the source span of the node.
func (e *BoolLit) Span() Span { return e.Sp }

func (e *BoolLit) exprNode() {}

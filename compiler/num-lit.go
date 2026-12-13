package compiler

// NumLit is the AST node for a num literal.
type NumLit struct {
	// Sp is the source span of the node.
	Sp Span
	// Val is the parsed literal value.
	Val float64
	// Raw is the literal's source text.
	Raw string
}

// Span returns the source span of the node.
func (e *NumLit) Span() Span { return e.Sp }

func (e *NumLit) exprNode() {}

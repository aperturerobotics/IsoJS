package compiler

// RegExpLit is the AST node for a regular expression literal.
type RegExpLit struct {
	// Sp is the source span of the node.
	Sp Span
	// Pattern is the regular expression source text between the slashes.
	Pattern string
	// Flags is the flag letters following the closing slash.
	Flags string
}

// Span returns the source span of the node.
func (e *RegExpLit) Span() Span { return e.Sp }

func (e *RegExpLit) exprNode() {}

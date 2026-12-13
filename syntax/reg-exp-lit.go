package syntax

// RegExpLit represents a regular expression literal /pattern/flags.
type RegExpLit struct {
	Pattern string
	Flags   string
	Span    Span
}

func (n *RegExpLit) GetSpan() Span { return n.Span }

func (n *RegExpLit) exprNode() {}

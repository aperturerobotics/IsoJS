package syntax

// IdentPat represents a bound identifier in a declaration or destructuring pattern.
type IdentPat struct {
	Name     string
	SymbolID SymbolID
	Span     Span
}

func (n *IdentPat) GetSpan() Span { return n.Span }

func (n *IdentPat) patNode() {}

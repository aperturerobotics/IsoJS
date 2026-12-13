package syntax

// IdentPat represents a bound identifier in a declaration or destructuring pattern.
type IdentPat struct {
	// Name is the identifier text.
	Name string
	// SymbolID is the resolved binding, or NoSymbol for a global reference.
	SymbolID SymbolID
	// Span is the source range covered by the node.
	Span Span
}

// GetSpan returns the source range covered by the node.
func (n *IdentPat) GetSpan() Span { return n.Span }

func (n *IdentPat) patNode() {}

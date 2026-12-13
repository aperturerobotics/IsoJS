package syntax

// Symbol describes a single declared variable, parameter, function, or class binding.
type Symbol struct {
	// ID is the index of the symbol in the Scoping table.
	ID SymbolID
	// Name is the bound identifier.
	Name string
	// ScopeID is the lexical scope the node introduces.
	ScopeID ScopeID
	// Flags describes the declaration kind of the binding.
	Flags SymbolFlags
	// Span is the source range covered by the node.
	Span Span
	// Captured reports whether an inner function reads or writes the binding.
	Captured bool
	// Written reports whether the binding is assigned after its declaration.
	Written bool
}

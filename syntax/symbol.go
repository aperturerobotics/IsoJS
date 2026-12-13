package syntax

// Symbol describes a single declared variable, parameter, function, or class binding.
type Symbol struct {
	ID       SymbolID
	Name     string
	ScopeID  ScopeID
	Flags    SymbolFlags
	Span     Span
	Captured bool
	Written  bool
}

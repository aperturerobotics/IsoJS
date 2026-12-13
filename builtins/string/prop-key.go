package strbuiltin

// PropKey is a property key: a string name or a symbol.
type PropKey struct {
	// Name is the string name of a string key.
	Name string
	// Sym is the symbol of a symbol key, and nil for a string key.
	Sym *Symbol
}

package modules

// EdgeKey names one import: the importing module (empty for the entry), the specifier, and the import kind.
type EdgeKey struct {
	// Referrer is the importing module, empty for the entry.
	Referrer string
	// Specifier is the specifier that is imported.
	Specifier string
	// Kind is how the specifier is imported.
	Kind ImportKind
}

package modules

// EdgeKey names one import: the importing module (empty for the entry), the specifier, and the import kind.
type EdgeKey struct {
	Referrer  string
	Specifier string
	Kind      ImportKind
}

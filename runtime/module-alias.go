package runtime

// ModuleAlias maps an import specifier to a host global name.
type ModuleAlias struct {
	// Specifier is the import specifier that resolves to the global.
	Specifier string
	// Global is the name of the global that backs the specifier.
	Global string
}

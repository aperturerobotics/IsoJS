package core

// ModuleAlias maps a module specifier (such as "std:fs") to a global name (such as "fs").
type ModuleAlias struct {
	// Specifier is the module specifier.
	Specifier string
	// Global is the name of the global the specifier resolves to.
	Global string
}

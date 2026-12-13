package compiler

// ImportSpecKind classifies an import specifier by the %import kind the
// host hook takes.
type ImportSpecKind uint8

const (
	// ImportSpecDefault binds the module's default export.
	ImportSpecDefault ImportSpecKind = iota
	// ImportSpecNamespace binds the module's namespace object.
	ImportSpecNamespace
	// ImportSpecNamed binds one named export.
	ImportSpecNamed
)

// ImportSpec is one binding an import declaration introduces.
type ImportSpec struct {
	// Sp is the source span of the specifier.
	Sp Span
	// Kind is the import kind.
	Kind ImportSpecKind
	// Imported is the export name of a named import.
	Imported string
	// Local is the binding the specifier declares.
	Local *IdentPattern
}

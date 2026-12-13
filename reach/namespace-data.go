package reach

// NamespaceData holds references owned by a module or host namespace object.
type NamespaceData struct {
	Name   Atom
	IsRoot bool
	Parent Id
}

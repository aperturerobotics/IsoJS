package reach

// NamespaceData holds references owned by a module or host namespace object.
type NamespaceData struct {
	// Name is the name of the namespace.
	Name Atom
	// IsRoot is set for a namespace with no parent.
	IsRoot bool
	// Parent is the namespace that contains this one.
	Parent Id
}

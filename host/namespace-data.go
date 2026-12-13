package host

// NamespaceData is a module namespace object's payload.
type NamespaceData struct {
	// Path names the module or host namespace, as in "fs.promises".
	Path string
	// Exports lists the namespace's export names in order.
	Exports []Atom
}

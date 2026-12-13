package object

// KindNamespace is a path into a host namespace among the globals.
type KindNamespace struct {
	// Path locates the namespace.
	Path NsPath
}

func (*KindNamespace) isKind() {}

package vm

// NsPath identifies a host namespace path.
type NsPath struct {
	// Name is the name of the namespace member.
	Name Atom
	// Parent is the namespace object the member belongs to.
	Parent Id
	// Root reports whether the path is a root namespace, which cannot be called.
	Root bool
}

package object

// NsPath is a path into a host namespace among the globals: the path it was
// read from (Parent) and the name read (Name). A namespace global has no
// parent, and its name is the global's label.
type NsPath struct {
	// Parent is the path the name was read from, or NsPathRoot.
	Parent uint32
	// Name is the atom of the name read.
	Name Atom
}

// IsRoot reports whether p is a namespace global itself.
func (p NsPath) IsRoot() bool { return p.Parent == NsPathRoot }

package vm

// NsPath identifies a host namespace path.
type NsPath struct {
	Name   Atom
	Parent Id
	Root   bool
}

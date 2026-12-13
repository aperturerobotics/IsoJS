package vm

// NsRef describes a resolved namespace reference.
type NsRef struct {
	Name Atom
	Path []Atom
}

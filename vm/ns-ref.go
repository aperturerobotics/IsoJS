package vm

// NsRef describes a resolved namespace reference.
type NsRef struct {
	// Name is the namespace member's name.
	Name Atom
	// Path is the names of the path leading to the member.
	Path []Atom
}

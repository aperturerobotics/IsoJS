package object

// NsRef is a namespace path spelled out: the global it is under, by its
// label's atom, and the names below it.
type NsRef struct {
	// Root is the atom of the global's label.
	Root Atom
	// Keys holds the names below the global, outermost first.
	Keys []HostString
}

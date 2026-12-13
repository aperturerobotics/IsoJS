package object

// NsRef is a namespace path spelled out: the global it is under, by its
// label's atom, and the names below it.
type NsRef struct {
	Root Atom
	Keys []HostString
}

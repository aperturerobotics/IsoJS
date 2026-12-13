package host

// MemberSite gives the source offsets of the object and the key of the member
// instruction at PC.
type MemberSite struct {
	PC      uint32
	Offsets [2]uint32
}

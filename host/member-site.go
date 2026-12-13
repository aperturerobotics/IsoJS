package host

// MemberSite gives the source offsets of the object and the key of the member
// instruction at PC.
type MemberSite struct {
	// PC is the instruction index of the member access.
	PC uint32
	// Offsets are the source offsets of the object and the key.
	Offsets [2]uint32
}

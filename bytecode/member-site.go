package bytecode

// MemberSite records the object and key source offsets for a member access instruction.
type MemberSite struct {
	// PC is the code offset of the member access.
	PC uint32
	// Object is the source offset of the object expression.
	Object uint32
	// Key is the source offset of the key expression.
	Key uint32
}

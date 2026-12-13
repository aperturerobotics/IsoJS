package bytecode

// MemberSite records the object and key source offsets for a member access instruction.
type MemberSite struct {
	PC     uint32
	Object uint32
	Key    uint32
}

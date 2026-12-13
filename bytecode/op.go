package bytecode

// Op is a compact bytecode instruction with up to three scalar operands.
// Field meanings depend on Kind:
//   - Jump targets are stored in A (or B/C when preceding operands exist).
//   - Signed immediates (Int, AddI, SubI, MulI, DivI, ArithI, JumpUnlessI, AddLocalI, SubLocalI,
//     GetElemLocalOff, PrepElemLocalOff, SetElemLocalOff) use Imm (int32).
//   - Arith / flags / sub-opcodes use Tag (uint8) and Flag (bool).
//   - Atoms, slot indices, and counts use A, B, C (uint32).
type Op struct {
	// Kind selects the instruction.
	Kind OpKind
	// Tag is the arithmetic, sub-operation or mode selector.
	Tag uint8
	// Flag is a boolean option of the instruction.
	Flag bool
	// Imm is the signed immediate operand.
	Imm int32
	// A is the first operand.
	A uint32
	// B is the second operand.
	B uint32
	// C is the third operand.
	C uint32
}

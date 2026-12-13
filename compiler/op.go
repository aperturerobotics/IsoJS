package compiler

// Op is a single bytecode instruction with its operands.
type Op struct {
	// Code selects the instruction.
	Code OpCode
	// A is the first operand; its meaning depends on Code.
	A uint32
	// B is the second operand; its meaning depends on Code.
	B uint32
	// C is the third operand; its meaning depends on Code.
	C uint32
	// I is the signed immediate operand.
	I int32
	// Arith selects the fused arithmetic or comparison for arithmetic-immediate instructions.
	Arith Arith
	// Flags holds small per-instruction options such as the LocalOp kind or the accessor kind.
	Flags uint8
}

package vm

import "math/big"

// BigIntConst pairs a constant-pool index with its BigInt value.
type BigIntConst struct {
	// Index is the constant pool index to fill.
	Index uint32
	// Value is the BigInt to intern there.
	Value *big.Int
}

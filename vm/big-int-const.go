package vm

import "math/big"

// BigIntConst pairs a constant-pool index with its BigInt value.
type BigIntConst struct {
	Index uint32
	Value *big.Int
}

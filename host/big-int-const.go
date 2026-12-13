package host

import (
	"math/big"
)

// BigIntConst is a BigInt constant: the Program.Consts index that holds it
// once the program loads, and its value.
type BigIntConst struct {
	// Index is the constant pool index of the BigInt.
	Index uint32
	// Value is the BigInt value.
	Value *big.Int
}

package bytecode

import (
	"math/big"
)

// BigIntConst binds a constant pool index to its parsed arbitrary-precision integer value.
type BigIntConst struct {
	// Index is the constant pool index the value is bound to.
	Index uint32
	// Value is the parsed value.
	Value *big.Int
}

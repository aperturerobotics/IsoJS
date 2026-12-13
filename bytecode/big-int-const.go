package bytecode

import (
	"math/big"
)

// BigIntConst binds a constant pool index to its parsed arbitrary-precision integer value.
type BigIntConst struct {
	Index uint32
	Value *big.Int
}

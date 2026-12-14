package rt

import (
	"math/big"
)

// BigNum represents an arbitrary-precision integer value (BigInt).
type BigNum struct {
	// Value holds the integer.
	Value *big.Int
}

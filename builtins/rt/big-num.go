package rt

import (
	"math/big"
)

// BigNum represents an arbitrary-precision integer value (BigInt).
type BigNum struct {
	// Value holds the integer.
	Value *big.Int
}

// NewBigNum constructs a BigNum from an int64.
func NewBigNum(v int64) BigNum {
	return BigNum{Value: big.NewInt(v)}
}

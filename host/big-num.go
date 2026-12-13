package host

import (
	"math/big"
)

// BigNum is one entry of the VM's BigInt table.
type BigNum struct {
	// Int is the BigInt magnitude and sign.
	Int *big.Int
}

// String returns the decimal digits of the BigInt.
func (b BigNum) String() string {
	if b.Int == nil {
		return "0"
	}
	return b.Int.String()
}

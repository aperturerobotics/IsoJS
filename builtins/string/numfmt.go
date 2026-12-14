package strbuiltin

import (
	"github.com/aperturerobotics/isojs/value"
)

// ECMAScript numeric limits and formatting ranges.
const (
	minRadix     = 2
	maxRadix     = 36
	decimalRadix = 10
	hexRadix     = 16
)

// toUint32 implements ECMAScript ToUint32.
func toUint32(n float64) uint32 {
	return value.ToUint32(n)
}

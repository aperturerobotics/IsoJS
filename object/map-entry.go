package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// MapEntry is one storage slot of an OrderedMap; Live is false for a
// deleted entry's tombstone.
type MapEntry struct {
	Key  value.Value
	Val  value.Value
	Live bool
}

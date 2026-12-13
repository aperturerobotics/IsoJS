package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// MapEntry is one storage slot of an OrderedMap; Live is false for a
// deleted entry's tombstone.
type MapEntry struct {
	// Key is the entry's key.
	Key value.Value
	// Val is the entry's value, unused by a Set.
	Val value.Value
	// Live is false for a tombstone.
	Live bool
}

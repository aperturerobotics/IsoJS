package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// PositionedEntry is a live entry with its logical position.
type PositionedEntry struct {
	Pos uint64
	Key value.Value
	Val value.Value
}

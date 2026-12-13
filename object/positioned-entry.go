package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// PositionedEntry is a live entry with its logical position.
type PositionedEntry struct {
	// Pos is the entry's logical position.
	Pos uint64
	// Key is the entry's key.
	Key value.Value
	// Val is the entry's value.
	Val value.Value
}

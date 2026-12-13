package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// ReadsOutcome is what WithReads gives: the body's value or error, or, when
// Missing is non-empty, the program getters to read before the body runs
// again (its value and error are then placeholders and dropped).
type ReadsOutcome struct {
	// Value is the body's value, a placeholder while getters are missing.
	Value value.Value
	// Err is the body's error, a placeholder while getters are missing.
	Err error
	// Missing are the program getters to read before the body runs again.
	Missing []MissingRead
}

// Done reports whether the body ran with every getter it met read ahead.
func (o ReadsOutcome) Done() bool { return len(o.Missing) == 0 }

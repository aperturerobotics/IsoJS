package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Result is the outcome of running code a program can observe: a value, or,
// when Threw is set, the value thrown.
type Result struct {
	Value value.Value
	Threw bool
}

// IsErr reports whether r is a throw.
func (r Result) IsErr() bool { return r.Threw }

// Err returns r's thrown value as an error, or nil when r succeeded.
func (r Result) Err() error {
	if !r.Threw {
		return nil
	}
	return &Thrown{Value: r.Value}
}

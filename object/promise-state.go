package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// PromiseState is a promise's state and, once settled, its value or reason.
type PromiseState struct {
	// Kind is whether the promise is pending, fulfilled or rejected.
	Kind PromiseStateKind
	// Value is the value or reason, once settled.
	Value value.Value
}

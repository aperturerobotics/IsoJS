package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// PromiseState is a promise's state and, once settled, its value or reason.
type PromiseState struct {
	Kind  PromiseStateKind
	Value value.Value
}

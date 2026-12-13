package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// AsyncRequest is a next, throw, or return request (Kind 0, 1, 2) and the
// promise it answers.
type AsyncRequest struct {
	// Kind is 0 for next, 1 for throw, or 2 for return.
	Kind uint8
	// Value is the argument of the request.
	Value value.Value
	// Promise is the promise the request answers.
	Promise value.Id
}

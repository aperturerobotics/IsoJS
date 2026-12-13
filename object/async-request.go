package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// AsyncRequest is a next, throw, or return request (Kind 0, 1, 2) and the
// promise it answers.
type AsyncRequest struct {
	Kind    uint8
	Value   value.Value
	Promise value.Id
}

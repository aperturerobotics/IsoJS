package vmcore

import (
	"github.com/aperturerobotics/isojs/object"
)

// Names holds atoms the core uses often.
type Names struct {
	Message, Name, Stack, Then, ToJSON, Value, Done, Next, Return, Throw object.Atom
	Size, Length, Description, Get, Set, Writable, Enumerable            object.Atom
	Configurable, Proto, Constructor, Prototype, Status, Reason          object.Atom
	// AsyncIterator and Iterator are the well-known symbol keys.
	AsyncIterator, Iterator object.Atom
}

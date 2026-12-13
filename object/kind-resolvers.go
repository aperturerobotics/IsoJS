package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindResolvers is the shared state of a promise's resolve/reject pair.
type KindResolvers struct {
	// Promise is the promise the pair settles.
	Promise value.Id
	// Done reports whether either function has already run.
	Done bool
}

func (*KindResolvers) isKind() {}

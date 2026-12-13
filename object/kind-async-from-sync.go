package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// KindAsyncFromSync is an async iterator over a sync one.
type KindAsyncFromSync struct {
	// Sync is the sync iterator being adapted.
	Sync value.Id
	// Next is the sync iterator next method.
	Next value.Value
}

func (*KindAsyncFromSync) isKind() {}

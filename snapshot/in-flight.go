package snapshot

import (
	"sync"
)

// InFlight tracks an active host call.
type InFlight struct {
	// Call is the call sequence number.
	Call uint64
	// Label is the call label.
	Label string
	// Kind is the call kind.
	Kind CallKind
	// HoldsFunctions reports that the arguments contain function references.
	HoldsFunctions bool
	// Promise is the promise that settles with the call result.
	Promise ID
	// Args are the call arguments.
	Args []HostValue
	// Key is the call key recorded for the call.
	Key string
	// DurableMu guards DurableData.
	DurableMu sync.Mutex
	// DurableData holds the recorded durable state; nil means not yet started/settled.
	DurableData *Data
}

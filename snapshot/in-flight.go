package snapshot

import (
	"sync"
)

// InFlight tracks an active host call.
type InFlight struct {
	Call           uint64
	Label          string
	Kind           CallKind
	HoldsFunctions bool
	Promise        ID
	Args           []HostValue
	Key            string
	// DurableData holds the recorded durable state; nil means not yet started/settled.
	DurableMu   sync.Mutex
	DurableData *Data
}

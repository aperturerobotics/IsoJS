package host

import (
	"sync/atomic"
)

// InFlight is a host call in flight, as a suspend sees it.
type InFlight struct {
	Promise ID
	Call    uint64
	Label   string
	// Path is where the function is among the globals, to find it on resume.
	Path []HostString
	// Args are the arguments as they crossed, for a call that starts again.
	Args  []HostValue
	Owner string
	Site  *CallSite
	Kind  CallKind
	Raw   []HostString
	// HoldsFunctions marks a call that host functions crossed back to.
	HoldsFunctions bool
	// Detached is set when a suspend detaches the call, so its durable work
	// is not cancelled.
	Detached *atomic.Bool
}

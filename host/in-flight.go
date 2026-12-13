package host

import (
	"sync/atomic"
)

// InFlight is a host call in flight, as a suspend sees it.
type InFlight struct {
	// Promise is the promise the call settles.
	Promise ID
	// Call is the call sequence number.
	Call uint64
	// Label is the call label.
	Label string
	// Path is where the function is among the globals, to find it on resume.
	Path []HostString
	// Args are the arguments as they crossed, for a call that starts again.
	Args []HostValue
	// Owner names the module that registered the function.
	Owner string
	// Site is where the call was made.
	Site *CallSite
	// Kind is how the call behaves on suspend.
	Kind CallKind
	// Raw holds the unconverted path of the callee.
	Raw []HostString
	// HoldsFunctions marks a call that host functions crossed back to.
	HoldsFunctions bool
	// Detached is set when a suspend detaches the call, so its durable work
	// is not cancelled.
	Detached *atomic.Bool
}

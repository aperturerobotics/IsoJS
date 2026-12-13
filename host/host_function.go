package host

import "sync/atomic"

// HostCall is what one call of a host function gets: the key that names it
// across suspends, its id within the run, where the program made it, and a
// tagged template's raw strings.
type HostCall struct {
	// Key is "<runId>:<callId>", stable across a suspend and resume.
	Key string
	// ID is the call's id within the run.
	ID uint64
	// Site is the source site of the call, when known.
	Site *CallSite
	// Raw holds a tagged template's raw strings, when the call is one.
	Raw []HostString

	suspending *atomic.Bool
}

// Suspending reports whether the run is being suspended, so a long-running
// call may wind down and let it detach.
func (c *HostCall) Suspending() bool { return c != nil && c.suspending != nil && c.suspending.Load() }

// SyncBody runs a synchronous host function. A result with Pending set gives
// the program a promise the pending work settles.
type SyncBody func(args []HostValue, call *HostCall) HostResult

// AsyncBody runs an async host function on its own goroutine; the program
// gets a promise its result settles.
type AsyncBody func(args []HostValue, call *HostCall) HostResult

// NativeBody runs in place on the VM, with the program's own values: nothing
// crosses and no call is recorded.
type NativeBody func(vm *VM, args []Value) (Value, error)

// TranslateFunctions selects what a program function among a host call's
// arguments becomes.
type TranslateFunctions uint8

// Function translations.
const (
	// FunctionsError fails the call.
	FunctionsError TranslateFunctions = iota
	// FunctionsDrop leaves it out: an object's key is skipped, an array's item
	// is null, and a Map's or Set's is undefined.
	FunctionsDrop
)

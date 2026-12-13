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

// SnapshotHooks save the functions in a host function's results across a
// suspend and bring them back on resume.
type SnapshotHooks struct {
	Save    func(v HostValue) (HostValue, error)
	Restore func(saved HostValue) (HostValue, error)
}

// HostFunction is a host-provided function the program may call. Exactly one
// of Sync, Async or Native is its body; a function with none (or with Lost
// set) throws when called.
type HostFunction struct {
	Name   string
	Length uint32
	// OwnName keeps an empty Name as the function's name instead of naming it
	// by where it is.
	OwnName bool

	Sync   SyncBody
	Async  AsyncBody
	Native NativeBody
	// Lost, when set, is the message a call of a function lost on resume throws.
	Lost string

	// Idempotent marks an async function whose calls start again on resume.
	Idempotent bool
	// Thenable makes a synchronous function's object results promise-like.
	Thenable bool
	// Constructible lets the program call it with new.
	Constructible bool
	// TakesFunctions lets host functions from results cross back as themselves.
	TakesFunctions bool
	// Properties are the function's own properties, crossed as values are.
	Properties []HostEntry
	// Snapshot saves the functions in its results across a suspend.
	Snapshot *SnapshotHooks
}

// IsAsync reports whether calls of f run concurrently with the program.
func (f *HostFunction) IsAsync() bool { return f != nil && f.Async != nil }

// DurableCall is what a durable function's Wait and Cancel get: the call and
// the arguments it was started with.
type DurableCall struct {
	Call *HostCall
	Args []HostValue
}

// DurableFunction is a host function whose started work survives a suspend:
// Start begins it and returns its data, which Wait turns into the result and
// Cancel stops.
type DurableFunction struct {
	Name   string
	Length uint32

	Start  func(args []HostValue, call *HostCall) HostResult
	Wait   func(data HostValue, call *DurableCall) HostResult
	Cancel func(data HostValue, call *DurableCall)

	// Properties are the function's own properties, crossed as values are.
	Properties []HostEntry
}

// Resolved is what a namespace finds at a path: a function, a durable
// function, or the failure a call of a missing one throws.
type Resolved struct {
	Function *HostFunction
	Durable  *DurableFunction
	Missing  *Failed
}

// Namespace is a host namespace: its functions are found by path when the
// program calls them, rather than crossing up front.
type Namespace struct {
	Name string
	// Resolve finds the function at a path under the namespace.
	Resolve func(path []HostString) Resolved
	// Keys lists the names directly under a path, or what listing them threw.
	Keys func(path []HostString) ([]HostString, *HostValue)
}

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

// Translate configures how program values cross to the host.
type Translate struct {
	Functions TranslateFunctions
}

package host

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/aperturerobotics/isojs/providers"
)

// RunHost carries the host state of one run: the services backing Date.now
// and Math.random, the run's host globals, and its host calls.
type RunHost struct {
	// Clock supplies the current time; nil means the system clock.
	Clock providers.ClockProvider
	// Random supplies uniform random numbers; nil means the VM's own generator.
	Random providers.RandomProvider

	// Globals are the run's host globals.
	Globals Globals
	// Modules maps module names to the global they load, beyond its own name.
	Modules map[string]string
	// Translate configures how values cross to the host.
	Translate Translate
	// CallLocal calls a live session's single-thread closure; nil fails such calls.
	CallLocal func(vm *VM, c Callee, this Value, args []Value) (Value, error)

	// Functions are the host functions the program holds.
	Functions []FnEntry
	// Calls are the host calls in flight.
	Calls []InFlight
	// Results are results whose functions survive a suspend through hooks.
	Results []ResultRoot
	// Restarts are calls a resumed run starts again when it begins.
	Restarts []Restart
	// Suggestions are attached to failure values, by error object.
	Suggestions map[ID][]HostString
	// Interrupted records whether a call interrupted the run.
	Interrupted bool
	// Unhandled are rejected promises nothing handled yet.
	Unhandled []Rejection

	idMu     sync.Mutex
	runID    string
	nextCall uint64
	epoch    atomic.Uint64
	// suspending is set once the run is being suspended.
	suspending atomic.Bool
	// partial marks a host value copied in without parts it couldn't take.
	partial bool
	queued  []queued

	promiseLike    ID
	hasPromiseLike bool
	modulesLoaded  map[string]Value
	namespaces     map[string]Value
	hostNamespaces map[Atom]hostNamespace
	nsRefs         map[ID]nsPath

	mu      sync.Mutex
	pending int
	ready   []delivery
	signal  chan struct{}
}

// NewRunHost returns a RunHost with the given host globals and module names.
func NewRunHost(globals Globals, modules map[string]string) *RunHost {
	return &RunHost{Globals: globals, Modules: modules}
}

// NowMillis returns the current time in Unix milliseconds from the host
// clock, falling back to the system clock when none is configured.
func (h *RunHost) NowMillis() (int64, error) {
	if h == nil || h.Clock == nil {
		return providers.SystemClock{}.NowMillis()
	}
	return h.Clock.NowMillis()
}

// RunID returns the run's id, made the first time it is read.
func (h *RunHost) RunID() string {
	h.idMu.Lock()
	defer h.idMu.Unlock()
	if h.runID == "" {
		h.runID = RandomRunID()
	}
	return h.runID
}

// SetRunID gives the run the id the host chose for it.
func (h *RunHost) SetRunID(id string) {
	h.idMu.Lock()
	defer h.idMu.Unlock()
	h.runID = id
}

// NextEpoch marks a handover point, where the calls queued so far start.
func (h *RunHost) NextEpoch() { h.epoch.Add(1) }

// Epoch returns how many handover points the run has passed.
func (h *RunHost) Epoch() uint64 { return h.epoch.Load() }

// Waiting reports whether host work is still in flight or waiting to settle,
// so an idle program is waiting rather than stuck.
func (h *RunHost) Waiting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pending > 0 || len(h.ready) > 0
}

// Queued returns how many calls wait for the next Launch.
func (h *RunHost) Queued() int { return len(h.queued) }

// takeCall returns the next call id.
func (h *RunHost) takeCall() uint64 {
	id := h.nextCall
	h.nextCall++
	return id
}

// Key returns the key of the call with this id, "<runId>:<callId>".
func (h *RunHost) Key(call uint64) string { return fmt.Sprintf("%s:%d", h.RunID(), call) }

// newCall returns what a host function's call gets.
func (h *RunHost) newCall(call uint64, site *CallSite, raw []HostString) *HostCall {
	return &HostCall{Key: h.Key(call), ID: call, Site: site, Raw: raw, suspending: &h.suspending}
}

// Settled records that the call settling promise is no longer in flight.
func (h *RunHost) Settled(promise ID) {
	for i := range h.Calls {
		if h.Calls[i].Promise == promise {
			last := len(h.Calls) - 1
			h.Calls[i] = h.Calls[last]
			h.Calls[last] = InFlight{}
			h.Calls = h.Calls[:last]
			return
		}
	}
}

// Detach marks the run as suspending and detaches its calls in flight, so
// their durable work is not cancelled.
func (h *RunHost) Detach() {
	h.suspending.Store(true)
	for i := range h.Calls {
		if h.Calls[i].Detached != nil {
			h.Calls[i].Detached.Store(true)
		}
	}
}

// CancelDurable stops durable work still running when the run ends or is
// interrupted for real; a call a suspend detached is left running.
func (h *RunHost) CancelDurable() {
	calls := h.Calls
	h.Calls = nil
	for _, call := range calls {
		k := call.Kind
		if k.Kind != CallDurable || (call.Detached != nil && call.Detached.Load()) {
			continue
		}
		if k.Data == nil || k.Durable == nil || k.Durable.Cancel == nil {
			continue
		}
		if data := k.Data.Take(); data != nil {
			k.Durable.Cancel(*data, k.Call)
		}
	}
}

// Hooks returns the snapshot hooks of the global host function labelled owner.
func (h *RunHost) Hooks(owner string) *SnapshotHooks {
	var found *SnapshotHooks
	for i := range h.Globals {
		labeledFunctions(&h.Globals[i].Value, h.Globals[i].Name, func(label string, f *HostFunction) {
			if found == nil && label == owner {
				found = f.Snapshot
			}
		})
	}
	return found
}

// Resolve finds the function at path among the globals now, through
// objects, function properties and namespaces, as a resumed call needs.
func (h *RunHost) Resolve(path []HostString) (Callee, bool) {
	// An empty path resolves nothing; otherwise its first element names a global.
	if len(path) == 0 {
		return Callee{}, false
	}
	at, ok := h.Globals.Find(path[0].String())
	if !ok {
		return Callee{}, false
	}
	rest := path[1:]
	for i, key := range rest {
		var entries []HostEntry
		switch at.Kind {
		case HostNamespace:
			if at.Namespace == nil || at.Namespace.Resolve == nil {
				return Callee{}, false
			}
			return calleeOf(at.Namespace.Resolve(rest[i:]))
		case HostObject:
			entries = at.Entries
		case HostFunc:
			if at.Func == nil {
				return Callee{}, false
			}
			entries = at.Func.Properties
		case HostDurable:
			if at.Durable == nil {
				return Callee{}, false
			}
			entries = at.Durable.Properties
		default:
			return Callee{}, false
		}
		next, ok := findEntry(entries, key.String())
		if !ok {
			return Callee{}, false
		}
		at = next
	}
	switch {
	case at.Kind == HostFunc && at.Func != nil:
		return FnCallee(at.Func), true
	case at.Kind == HostDurable && at.Durable != nil:
		return DurableCallee(at.Durable), true
	}
	return Callee{}, false
}

// begin records host work that will deliver a settlement.
func (h *RunHost) begin() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending++
}

// finish delivers a settlement from host work begun with begin.
func (h *RunHost) finish(p ID, s Settlement) {
	// Count the call as done, queue its settlement and wake the delivery loop.
	h.mu.Lock()
	h.pending--
	h.ready = append(h.ready, delivery{p, s})
	ch := h.signalLocked()
	h.mu.Unlock()
	select {
	case ch <- struct{}{}:
	default:
	}
}

// post queues a settlement that is ready now.
func (h *RunHost) post(p ID, s Settlement) {
	h.mu.Lock()
	h.ready = append(h.ready, delivery{p, s})
	h.mu.Unlock()
}

// signalLocked returns the channel finished work signals; h.mu is held.
func (h *RunHost) signalLocked() chan struct{} {
	if h.signal == nil {
		h.signal = make(chan struct{}, 1)
	}
	return h.signal
}

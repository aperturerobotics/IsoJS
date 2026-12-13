package host

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aperturerobotics/isojs/providers"
)

// GlobalNames are the names bound in every program before its host globals.
var GlobalNames = []string{
	"require", "undefined", "NaN", "Infinity", "Object", "Function", "Array", "Math", "JSON", "console",
	"Promise", "Symbol", "Iterator", "Number", "BigInt", "String", "Boolean", "parseInt", "parseFloat",
	"isFinite", "isNaN", "Date", "RegExp", "Map", "Set", "WeakMap", "WeakSet", "URL", "URLSearchParams",
	"Headers", "ArrayBuffer", "DataView", "Uint8Array", "Buffer",
	// The typed arrays besides Uint8Array.
	"Uint16Array", "Uint32Array", "Int32Array", "Float32Array", "Float64Array", "Int8Array",
	"Uint8ClampedArray", "Int16Array", "Float16Array", "BigInt64Array", "BigUint64Array",
	"TextEncoder", "TextDecoder", "encodeURI", "encodeURIComponent", "decodeURI", "decodeURIComponent",
	"atob", "btoa", "crypto", "structuredClone", "Error", "TypeError", "RangeError", "SyntaxError",
	"ReferenceError", "EvalError", "URIError", "AggregateError",
}

// ImportGlobal is the hidden global the compiler loads modules through. It is
// not an identifier, so programs cannot name it.
const ImportGlobal = "%import"

// InterruptedMessage is the message of a run a host call interrupted.
const InterruptedMessage = "The run was interrupted."

// ---------------------------------------------------------------------------
// Settlements

// SettlementKind discriminates a Settlement.
type SettlementKind uint8

// Settlement kinds.
const (
	// SettleUndefined fulfills the call's promise with undefined.
	SettleUndefined SettlementKind = iota
	// SettleFailure rejects it with a host failure (Failure).
	SettleFailure
	// SettleHost settles it with a host call's value, or what it threw (Host).
	SettleHost
	// SettleLost rejects it with a TypeError: a value a snapshot couldn't keep
	// (Lost), located at LostSite.
	SettleLost
	// SettleInterrupted interrupts the whole run.
	SettleInterrupted
)

// Settlement is how a host call settles its promise.
type Settlement struct {
	Kind     SettlementKind
	Failure  *Failed
	Host     *Settled
	Lost     string
	LostSite *CallSite
}

// SettlementUndefined fulfills with undefined.
func SettlementUndefined() Settlement { return Settlement{Kind: SettleUndefined} }

// SettlementFailure rejects with a host failure.
func SettlementFailure(f *Failed) Settlement { return Settlement{Kind: SettleFailure, Failure: f} }

// SettlementLost rejects with a TypeError located at site.
func SettlementLost(message string, site *CallSite) Settlement {
	return Settlement{Kind: SettleLost, Lost: message, LostSite: site}
}

// SettlementInterrupted interrupts the run.
func SettlementInterrupted() Settlement { return Settlement{Kind: SettleInterrupted} }

// SettlementHost settles with a host call's outcome: label names the call in
// conversion errors, owner (or "") is the global whose snapshot hooks save
// functions in the value, and site is where conversion errors point.
func SettlementHost(result HostResult, label, owner string, site *CallSite) Settlement {
	return Settlement{Kind: SettleHost, Host: &Settled{Result: Held{result: result}, Label: label, Owner: owner, Site: site}}
}

// Settled is a host call's outcome, with what converting it needs.
type Settled struct {
	Result Held
	// Label names the call in conversion errors.
	Label string
	// Owner is the global host function whose snapshot hooks save functions
	// in the value, or "".
	Owner string
	// Site is the call's source site, where an error converting its value points.
	Site *CallSite
}

// Held is a host call's outcome, and whether the program took it.
type Held struct {
	result HostResult
	taken  bool
}

// Result returns the outcome.
func (h *Held) Result() HostResult { return h.result }

// Taken reports whether the program took the value.
func (h *Held) Taken() bool { return h.taken }

// Failed is a host call's failure: its kind, message and suggestions.
type Failed struct {
	kind        DiagnosticKind
	message     HostString
	suggestions []HostString
}

// Parts returns the failure's kind, message and suggestions.
func (f *Failed) Parts() (DiagnosticKind, HostString, []HostString) {
	return f.kind, f.message, f.suggestions
}

// FailedFromParts makes a failure.
func FailedFromParts(kind DiagnosticKind, message HostString, suggestions []HostString) *Failed {
	return &Failed{kind: kind, message: message, suggestions: suggestions}
}

// failedFromDiagnostic is the failure a host result's Err describes.
func failedFromDiagnostic(d *Diagnostic) *Failed {
	suggestions := make([]HostString, len(d.Suggestions))
	for i, s := range d.Suggestions {
		suggestions[i] = NewHostString(s)
	}
	return FailedFromParts(d.Kind, NewHostString(d.Message), suggestions)
}

// ---------------------------------------------------------------------------
// Functions and calls

// CalleeKind discriminates a Callee.
type CalleeKind uint8

// Callee kinds.
const (
	// CalleeFn is a host function.
	CalleeFn CalleeKind = iota
	// CalleeDurable is a durable host function.
	CalleeDurable
	// CalleeLocal is a single-thread closure of a live session.
	CalleeLocal
	// CalleeReclaimed is a reclaimed slot awaiting reuse.
	CalleeReclaimed
)

// Callee is what a program function made from the host calls.
type Callee struct {
	Kind    CalleeKind
	Fn      *HostFunction
	Durable *DurableFunction
	// LiveID, Slot and Generation name a CalleeLocal closure.
	LiveID     uint64
	Slot       uint32
	Generation uint32
}

// FnCallee wraps a host function.
func FnCallee(f *HostFunction) Callee { return Callee{Kind: CalleeFn, Fn: f} }

// DurableCallee wraps a durable host function.
func DurableCallee(f *DurableFunction) Callee { return Callee{Kind: CalleeDurable, Durable: f} }

// Name returns the callee's own name, or false when it is to be named by
// where it is.
func (c Callee) Name() (string, bool) {
	if c.Kind == CalleeFn && c.Fn != nil && (c.Fn.OwnName || c.Fn.Name != "") {
		return c.Fn.Name, true
	}
	return "", false
}

// Length returns the callee's length.
func (c Callee) Length() uint32 {
	if c.Kind == CalleeFn && c.Fn != nil {
		return c.Fn.Length
	}
	return 0
}

// FnEntry is a host function the program holds: what it calls, and where it is.
type FnEntry struct {
	Callee Callee
	// Label names it in errors: "fetch", "fs.readFile", "api.issues.list".
	Label string
	// Path is where it is among the run's host globals; nil inside a result.
	Path []HostString
	// Owner is the global whose snapshot hooks save the values it returns.
	Owner string
	// Installed marks a function among the globals, even where no path leads.
	Installed bool
	// Reclaimable lets GC reclaim the slot when its function object is swept.
	Reclaimable bool
}

// CallKindType discriminates a CallKind.
type CallKindType uint8

// Call kinds.
const (
	// CallBlocking refuses a suspend while it runs.
	CallBlocking CallKindType = iota
	// CallIdempotent is interrupted on suspend and run again on resume.
	CallIdempotent
	// CallDurable is a durable call: its data once started, and what cancels it.
	CallDurable
)

// DurableData holds a durable call's data once Start returned it, until it
// finishes.
type DurableData struct {
	mu   sync.Mutex
	data *HostValue
}

// Set records the call's data.
func (d *DurableData) Set(v *HostValue) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.data = v
}

// Get returns the call's data, or nil before it started or once it finished.
func (d *DurableData) Get() *HostValue {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.data
}

// Take removes and returns the call's data.
func (d *DurableData) Take() *HostValue {
	d.mu.Lock()
	defer d.mu.Unlock()
	v := d.data
	d.data = nil
	return v
}

// CallKind is how a call in flight behaves on suspend.
type CallKind struct {
	Kind CallKindType
	// Data, Durable and Call are set for a CallDurable.
	Data    *DurableData
	Durable *DurableFunction
	Call    *DurableCall
}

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

// ResultRoot is a host result whose functions its owner's snapshot hooks can
// bring back: the value as the host returned it, and the range [Start, End)
// of RunHost.Functions made from it.
type ResultRoot struct {
	Owner      string
	Value      HostValue
	Start, End int
}

// StartKind discriminates a Start.
type StartKind uint8

// Start kinds.
const (
	// StartCall is a new call.
	StartCall StartKind = iota
	// StartAgain runs an idempotent call again on resume.
	StartAgain
	// StartWait reconnects a started durable call to its work through Data.
	StartWait
)

// Start is how a call's work begins.
type Start struct {
	Kind StartKind
	Data *HostValue
}

// Restart is a call in flight a resumed run starts again.
type Restart struct {
	Promise ID
	Call    uint64
	Label   string
	Path    []HostString
	Args    []HostValue
	Owner   string
	Site    *CallSite
	Start   Start
	Raw     []HostString
}

// ArgsKind discriminates Args.
type ArgsKind uint8

// Argument shapes.
const (
	// ArgsNone is a call with no arguments.
	ArgsNone ArgsKind = iota
	// ArgsOne is a call with one argument.
	ArgsOne
	// ArgsValues is a call with several arguments.
	ArgsValues
	// ArgsBytes is a call whose only argument is bytes.
	ArgsBytes
)

// Args are a host call's arguments as they crossed.
type Args struct {
	Kind   ArgsKind
	Values []HostValue
	Bytes  []byte
}

// ArgsOf classifies crossed arguments.
func ArgsOf(values []HostValue) Args {
	switch {
	case len(values) == 0:
		return Args{Kind: ArgsNone}
	case len(values) == 1 && values[0].Kind == HostBytes:
		return Args{Kind: ArgsBytes, Values: values, Bytes: values[0].Bytes}
	case len(values) == 1:
		return Args{Kind: ArgsOne, Values: values}
	default:
		return Args{Kind: ArgsValues, Values: values}
	}
}

// List returns the arguments as a list.
func (a Args) List() []HostValue { return a.Values }

// Len returns how many arguments there are.
func (a Args) Len() int { return len(a.Values) }

// RandomRunID returns a random run id in the form of a version 4 UUID.
func RandomRunID() string {
	seed := uint64(time.Now().UnixNano()) ^ runIDCounter.Add(0x9e3779b97f4a7c15)
	mix := func(z uint64) uint64 {
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		return z ^ (z >> 31)
	}
	a, b := mix(seed), mix(seed+0x9e3779b97f4a7c15)
	return fmt.Sprintf("%08x-%04x-4%03x-%04x-%012x", a>>32, (a>>16)&0xffff, a&0x0fff, ((b>>48)&0x3fff)|0x8000, b&0xffffffffffff)
}

var runIDCounter atomic.Uint64

// GlobalEntry is one host global: its name and value.
type GlobalEntry struct {
	Name  string
	Value HostValue
}

// Globals are the host globals a run gets.
type Globals []GlobalEntry

// Find returns the global named name.
func (g Globals) Find(name string) (*HostValue, bool) {
	for i := range g {
		if g[i].Name == name {
			return &g[i].Value, true
		}
	}
	return nil, false
}

// Rejection is a rejected promise nothing handled yet, with its reason.
type Rejection struct {
	Promise ID
	Reason  Value
}

// hostNamespace is a host namespace among the globals, with where it is.
type hostNamespace struct {
	ns     *Namespace
	global []HostString
}

// nsPath names a namespace reference: the root namespace's label atom and
// the keys under it.
type nsPath struct {
	root Atom
	keys []HostString
}

// queued is a call that starts at the next handover: an async or durable
// function's call (callee set), or work a synchronous function left pending.
type queued struct {
	promise ID
	callee  *Callee
	restart Restart
	holds   bool
	work    func() Settlement
	flight  *InFlight
}

// delivery is a settlement waiting to settle its promise.
type delivery struct {
	promise ID
	s       Settlement
}

// ---------------------------------------------------------------------------
// The run host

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

// BareRunHost returns a RunHost with no host services or globals.
func BareRunHost() *RunHost { return &RunHost{} }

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

// labeledFunctions visits the functions of a global value with their
// labels, through plain objects and function properties only.
func labeledFunctions(v *HostValue, label string, visit func(string, *HostFunction)) {
	switch v.Kind {
	case HostFunc:
		if v.Func == nil {
			return
		}
		visit(label, v.Func)
		for i := range v.Func.Properties {
			labeledFunctions(&v.Func.Properties[i].Value, label+"."+v.Func.Properties[i].Key, visit)
		}
	case HostDurable:
		if v.Durable == nil {
			return
		}
		for i := range v.Durable.Properties {
			labeledFunctions(&v.Durable.Properties[i].Value, label+"."+v.Durable.Properties[i].Key, visit)
		}
	case HostObject:
		for i := range v.Entries {
			labeledFunctions(&v.Entries[i].Value, label+"."+v.Entries[i].Key, visit)
		}
	}
}

// Resolve finds the function at path among the globals now, through
// objects, function properties and namespaces, as a resumed call needs.
func (h *RunHost) Resolve(path []HostString) (Callee, bool) {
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

// calleeOf is what a namespace resolved, as a callee.
func calleeOf(r Resolved) (Callee, bool) {
	switch {
	case r.Function != nil:
		return FnCallee(r.Function), true
	case r.Durable != nil:
		return DurableCallee(r.Durable), true
	}
	return Callee{}, false
}

// findEntry returns the value of key among entries.
func findEntry(entries []HostEntry, key string) (*HostValue, bool) {
	for i := range entries {
		if entries[i].Key == key {
			return &entries[i].Value, true
		}
	}
	return nil, false
}

// ---------------------------------------------------------------------------
// Delivering settlements

// begin records host work that will deliver a settlement.
func (h *RunHost) begin() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending++
}

// finish delivers a settlement from host work begun with begin.
func (h *RunHost) finish(p ID, s Settlement) {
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

// Deliver settles the promises of host calls that completed, in the order
// they completed, and returns how many it settled. With wait, it first
// waits up to timeout (forever when timeout <= 0) for one to complete when
// none has yet but some are in flight.
func Deliver(vm *VM, wait bool, timeout time.Duration) int {
	h := vm.Host
	h.mu.Lock()
	if wait {
		var deadline time.Time
		if timeout > 0 {
			deadline = time.Now().Add(timeout)
		}
		for len(h.ready) == 0 && h.pending > 0 {
			ch := h.signalLocked()
			h.mu.Unlock()
			if timeout > 0 {
				left := time.Until(deadline)
				if left <= 0 {
					h.mu.Lock()
					break
				}
				timer := time.NewTimer(left)
				select {
				case <-ch:
					timer.Stop()
				case <-timer.C:
				}
			} else {
				<-ch
			}
			h.mu.Lock()
		}
	}
	ready := h.ready
	h.ready = nil
	h.mu.Unlock()
	for _, d := range ready {
		h.Settled(d.promise)
		Settle(vm, d.promise, d.s)
	}
	return len(ready)
}

// Drive runs the program's host work to its end: it starts queued calls,
// runs promise jobs and settles completed calls until nothing is left or the
// run failed. A positive timeout bounds the whole drive; past it the run
// fails with a Timeout diagnostic.
func Drive(vm *VM, timeout time.Duration) error {
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	for {
		Launch(vm)
		if err := vm.RunJobs(); err != nil {
			return err
		}
		if vm.Fatal != nil {
			return vm.Fatal
		}
		if len(vm.Host.queued) > 0 {
			continue
		}
		if !vm.Host.Waiting() {
			return nil
		}
		left := time.Duration(0)
		if timeout > 0 {
			left = time.Until(deadline)
			if left <= 0 {
				vm.Fatal = &Diagnostic{Kind: DiagTimeout, Message: "The run timed out waiting for host calls."}
				return vm.Fatal
			}
		}
		Deliver(vm, true, left)
	}
}

// ---------------------------------------------------------------------------
// Setup

// Install defines the host globals the program refers to: require, the
// import hook, and the run's host globals. The rest are made only if a
// module import asks for them.
func Install(vm *VM, referenced []Atom) {
	for _, a := range referenced {
		DefineHostGlobal(vm, vm.Atoms.AtomStr(a))
	}
}

// HasHostGlobal reports whether the run's host globals have one named name,
// which wins over a built-in of the same name.
func HasHostGlobal(vm *VM, name string) bool {
	_, ok := vm.Host.Globals.Find(name)
	return ok
}

// DefineHostGlobal defines one host global by name, reporting whether there
// is one.
func DefineHostGlobal(vm *VM, name string) bool {
	var v Value
	switch {
	case name == "require" && !HasHostGlobal(vm, name):
		v = ObjValue(vm.NewNative("require", 1, requireNative))
	case name == ImportGlobal:
		v = ObjValue(vm.NewNative("import", 2, importNative))
	default:
		hv, ok := vm.Host.Globals.Find(name)
		if !ok {
			return false
		}
		pl := place{global: []HostString{NewHostString(name)}, installed: true}
		made, err := fromHost(vm, hv, name, pl, 0)
		if err != nil {
			made = UndefValue()
		}
		// The runtime keeps its globals, whole or not.
		vm.Host.partial = false
		v = made
	}
	vm.Globals[vm.Atoms.Intern(name)] = v
	return true
}

// ---------------------------------------------------------------------------
// Rejections and interruption

// Unhandled records a promise rejected with nothing to handle it: a warning,
// unless something handles it before the run ends.
func Unhandled(vm *VM, p ID, reason Value) {
	if vm.Fatal == nil {
		vm.Host.Unhandled = append(vm.Host.Unhandled, Rejection{Promise: p, Reason: reason})
	}
}

// Handled records that a reaction was attached to the rejected promise p.
func Handled(vm *VM, p ID) {
	list := vm.Host.Unhandled
	if len(list) == 0 {
		return
	}
	kept := list[:0]
	for _, r := range list {
		if r.Promise != p {
			kept = append(kept, r)
		}
	}
	vm.Host.Unhandled = kept
}

// Interrupt stops the run at once: it ends interrupted, and calls still
// running are interrupted with it.
func Interrupt(vm *VM) {
	vm.Host.Interrupted = true
	if vm.Fatal == nil {
		vm.Fatal = &Diagnostic{Kind: DiagInterrupted, Message: InterruptedMessage}
	}
}

// interrupted interrupts the run and returns the failure that ends it.
func interrupted(vm *VM) error {
	Interrupt(vm)
	return vm.Fatal
}

// ---------------------------------------------------------------------------
// Settling

// Settle settles a host call's promise p with what it ended with.
func Settle(vm *VM, p ID, s Settlement) {
	switch s.Kind {
	case SettleInterrupted:
		Interrupt(vm)
	case SettleUndefined:
		vm.settle(p, PromiseFulfilled, UndefValue())
	case SettleFailure:
		if s.Failure == nil {
			vm.settle(p, PromiseFulfilled, UndefValue())
			return
		}
		reject(vm, p, failureValue(vm, s.Failure))
	case SettleLost:
		e := typeError(vm, s.Lost)
		locateSettled(vm, e, s.LostSite, p)
		reject(vm, p, e)
	case SettleHost:
		settleHost(vm, p, s.Host)
	}
}

// settleHost settles p with a host call's outcome.
func settleHost(vm *VM, p ID, st *Settled) {
	if st == nil {
		vm.settle(p, PromiseFulfilled, UndefValue())
		return
	}
	r := st.Result.result
	switch {
	case r.Pending != nil:
		// Work still pending settles the promise once it completes.
		trackWork(vm, p, func() Settlement {
			return SettlementHost(awaitResult(r), st.Label, st.Owner, st.Site)
		}, &InFlight{Promise: p, Label: st.Label, Site: st.Site})
	case r.Err != nil:
		e := failureValue(vm, failedFromDiagnostic(r.Err))
		if id, ok := e.AsObj(); ok && st.Site != nil {
			vm.LocateHostFailure(id, st.Site.Offset(), st.Site.Source(), p)
		}
		reject(vm, p, e)
	case r.Thrown != nil && r.Thrown.Kind == HostInterrupt:
		Interrupt(vm)
	case r.Thrown != nil:
		reject(vm, p, thrownValue(vm, *r.Thrown, st.Label, st.Site, p))
	default:
		v, err := resultFromHost(vm, r.Value, st.Label, st.Owner)
		if err != nil {
			e := thrownOf(err)
			locateSettled(vm, e, st.Site, p)
			reject(vm, p, e)
			return
		}
		st.Result.taken = true
		vm.settle(p, PromiseFulfilled, v)
	}
}

// reject rejects p with e, recording it unhandled when nothing handles p.
func reject(vm *VM, p ID, e Value) {
	pr := vm.promiseOf(p)
	if pr == nil || pr.State != PromisePending {
		return
	}
	handled := pr.Handled
	vm.settle(p, PromiseRejected, e)
	if !handled {
		Unhandled(vm, p, e)
	}
}

// awaitResult waits out a result's pending work, however deep it chains.
func awaitResult(r HostResult) HostResult {
	for r.Pending != nil {
		next, ok := <-r.Pending
		if !ok {
			return HostOK(HostValue{})
		}
		r = next
	}
	return r
}

// thrownValue is what a host function threw, as the program sees it: a
// HostLocated is an error of its class located at site, with its own fields.
func thrownValue(vm *VM, thrown HostValue, label string, site *CallSite, settled ID) Value {
	var e Value
	if thrown.Kind == HostLocated {
		e = makeFailure(vm, errorProto(vm, thrown.ErrName), thrown.Str.String(), DiagUncaught)
		if id, ok := e.AsObj(); ok {
			errorFields(vm, id, &thrown, label, 0)
		}
		locateSettled(vm, e, site, settled)
	} else {
		v, err := fromHost(vm, &thrown, label, place{}, 0)
		if err != nil {
			v = thrownOf(err)
		}
		e = v
	}
	// The caller discards what was thrown, whole or not.
	vm.Host.partial = false
	return e
}

// locateAt points an error the VM made, not yet located, at a call's site.
func locateAt(vm *VM, e Value, site *CallSite) { locateSettled(vm, e, site, NoID) }

// locateSettled is locateAt for a call that settles settled.
func locateSettled(vm *VM, e Value, site *CallSite, settled ID) {
	id, ok := e.AsObj()
	if !ok || site == nil {
		return
	}
	o := vm.errorObj(id)
	if o == nil || o.Failure == nil || o.Failure.HasOffset {
		return
	}
	o.Failure.Offset, o.Failure.HasOffset = site.Offset(), true
	o.Failure.Source = site.Source()
	vm.LocateStackSettled(id, site.Offset(), site.Source(), settled)
}

// failureValue is a host failure as an error the program can catch: its
// stack names where a handler catches it, and its suggestions are kept.
func failureValue(vm *VM, f *Failed) Value {
	e := makeFailure(vm, vm.Realm.ErrorProto, f.message.String(), f.kind)
	id, _ := e.AsObj()
	if o := vm.errorObj(id); o != nil {
		o.Failure.Host = true
	}
	vm.StackAtHandler(id)
	if len(f.suggestions) > 0 {
		if vm.Host.Suggestions == nil {
			vm.Host.Suggestions = make(map[ID][]HostString)
		}
		vm.Host.Suggestions[id] = f.suggestions
	}
	return e
}

// makeFailure makes an error inheriting from proto with message, recording
// the failure's kind and leaving its stack to be located.
func makeFailure(vm *VM, proto ID, message string, kind DiagnosticKind) Value {
	id := vm.Alloc(NewObj(KindError, proto))
	vm.DefineProp(id, vm.Names.Message, vm.NewString(message), PropHidden)
	vm.GetObj(id).Failure = &ErrorInfo{Kind: kind}
	vm.AddStack(id, "")
	return ObjValue(id)
}

// typeError makes a TypeError failure.
func typeError(vm *VM, message string) Value {
	return makeFailure(vm, errorProto(vm, "TypeError"), message, DiagTypeError)
}

// rangeError makes a RangeError failure.
func rangeError(vm *VM, message string) Value {
	return makeFailure(vm, errorProto(vm, "RangeError"), message, DiagRangeError)
}

// syntaxError makes a SyntaxError failure.
func syntaxError(vm *VM, message string) Value {
	return makeFailure(vm, errorProto(vm, "SyntaxError"), message, DiagSyntaxError)
}

// throwValue returns e thrown as a Go error.
func throwValue(e Value) error { return &Thrown{Value: e} }

// thrownOf returns the value a Go error throws: a *Thrown's value, or a new
// error describing any other failure.
func thrownOf(err error) Value {
	if t, ok := err.(*Thrown); ok {
		return t.Value
	}
	return UndefValue()
}

// errorProto returns the prototype of the standard error class name, or
// Error's.
func errorProto(vm *VM, name string) ID {
	if p, ok := vm.Realm.ErrorProtos[name]; ok {
		return p
	}
	if p, ok := globalProto(vm, name); ok && name != "" && strings.HasSuffix(name, "Error") {
		return p
	}
	return vm.Realm.ErrorProto
}

// globalProto returns the prototype property of the global constructor name.
func globalProto(vm *VM, name string) (ID, bool) {
	a, ok := vm.Atoms.Lookup(name)
	if !ok {
		return NoID, false
	}
	ctor, ok := vm.Globals[a].AsObj()
	if !ok {
		return NoID, false
	}
	p, ok := vm.Lookup(ctor, vm.Names.Prototype)
	if !ok || p.Flags&PropAccessor != 0 {
		return NoID, false
	}
	return p.Value.AsObj()
}

// callSite is where the program makes the current call, if known.
func callSite(vm *VM) *CallSite {
	if s, ok := vm.CallLocation(); ok {
		return &s
	}
	return nil
}

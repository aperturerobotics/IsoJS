package sessions

import (
	"math"
	"reflect"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

var nextLiveIDCounter atomic.Uint64

func nextLiveID() uint64 {
	for {
		id := nextLiveIDCounter.Add(1)
		if id != 0 {
			return id
		}
	}
}

func nextGen(g uint32) uint32 {
	n := g + 1
	if n == 0 {
		return 1
	}
	return n
}

// ---------- Live store for local closures and typed host data ----------

// LocalFn is the signature of a single-session host closure registered via HostCtx.LocalFn.
type LocalFn func(ctx *HostCtx, args Args) (Val, error)

type localFnSlot struct {
	generation uint32
	fn         LocalFn
}

type reclaimedLocalFn struct {
	liveID     uint64
	slot       uint32
	generation uint32
}

type liveStore struct {
	mu     sync.RWMutex
	fns    []localFnSlot
	fnFree []uint32
	data   map[reflect.Type]any
}

var (
	liveStoresMu sync.RWMutex
	liveStores   = make(map[uint64]*liveStore)
)

func registerLiveStore(liveID uint64) {
	// Allocate and register an empty liveStore for liveID.
	store := &liveStore{data: make(map[reflect.Type]any)}
	liveStoresMu.Lock()
	liveStores[liveID] = store
	liveStoresMu.Unlock()
}

func unregisterLiveStore(liveID uint64) {
	liveStoresMu.Lock()
	delete(liveStores, liveID)
	liveStoresMu.Unlock()
}

func getLiveStore(liveID uint64) *liveStore {
	// Look up the liveStore for liveID under a shared read lock.
	liveStoresMu.RLock()
	store := liveStores[liveID]
	liveStoresMu.RUnlock()
	return store
}

func insertLocalFn(liveID uint64, fn LocalFn) (uint32, uint32, bool) {
	// Allocate from the free list when available, otherwise append a fresh slot.
	store := getLiveStore(liveID)
	if store == nil {
		return 0, 0, false
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if n := len(store.fnFree); n > 0 {
		slot := store.fnFree[n-1]
		store.fnFree = store.fnFree[:n-1]
		store.fns[slot].fn = fn
		return slot, store.fns[slot].generation, true
	}

	// Append a fresh slot with initial generation 1 when the free list is empty.
	if len(store.fns) >= math.MaxUint32 {
		return 0, 0, false
	}
	slot := uint32(len(store.fns))
	store.fns = append(store.fns, localFnSlot{generation: 1, fn: fn})
	return slot, 1, true
}

func lookupLocalFn(liveID uint64, slot uint32, generation uint32) LocalFn {
	// Verify generation matches before returning the stored closure.
	if generation == 0 {
		return nil
	}
	store := getLiveStore(liveID)
	if store == nil {
		return nil
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	if int(slot) >= len(store.fns) {
		return nil
	}
	entry := &store.fns[slot]
	if entry.generation != generation {
		return nil
	}
	return entry.fn
}

// reclaimLocalFns releases GC-swept local closures and bumps their slot generations.
func reclaimLocalFns(reclaimed []reclaimedLocalFn) {
	for _, r := range reclaimed {
		store := getLiveStore(r.liveID)
		if store == nil {
			continue
		}
		store.mu.Lock()
		if int(r.slot) < len(store.fns) {
			entry := &store.fns[r.slot]
			if entry.generation == r.generation && entry.fn != nil {
				entry.fn = nil
				entry.generation = nextGen(entry.generation)
				store.fnFree = append(store.fnFree, r.slot)
			}
		}
		store.mu.Unlock()
	}
}

// CallLocal invokes a local_fn registered in the live store, rejecting cross-session or reclaimed calls.
func CallLocal(vm *VM, liveID uint64, slot uint32, generation uint32, this Value, args []Value, label string) (Value, *Value) {
	// Ensure the closure belongs to this LiveSession and has not been reclaimed by GC.
	if vm.Live == nil || vm.Live.liveID != liveID {
		ev := vm.TypeErrorVal("Local host function does not belong to this LiveSession.")
		return ValueUndef(), &ev
	}
	fn := lookupLocalFn(liveID, slot, generation)
	if fn == nil {
		ev := vm.TypeErrorVal("Local host function has been reclaimed.")
		return ValueUndef(), &ev
	}

	// Track watched sync call and host span while executing fn.
	watched := label != ""
	if watched {
		callID := vm.Host.NextCall()
		vm.Host.EnterSync(callID, label)
	}
	span := vm.HostSpan()
	ctx := NewHostCtx(vm, span)
	res, err := fn(ctx, NewArgs(this, args))
	vm.EndHostSpan(ctx.span)
	if watched {
		vm.Host.LeaveSync()
	}
	if err != nil {
		if tv, ok := ThrownVal(err); ok {
			ev := tv.v
			return ValueUndef(), &ev
		}
		ev := vm.MakeError(vm.ErrorProto, err.Error())
		return ValueUndef(), &ev
	}
	return res.v, nil
}

func storeSetData(liveID uint64, val any) {
	// Store val keyed by its concrete reflect.Type, ignoring nil values.
	if val == nil {
		return
	}
	store := getLiveStore(liveID)
	if store == nil {
		return
	}
	typ := reflect.TypeOf(val)
	store.mu.Lock()
	store.data[typ] = val
	store.mu.Unlock()
}

func storeWithData(liveID uint64, typ reflect.Type, f func(any)) bool {
	// Read the stored value under a shared lock, then invoke f outside the lock.
	store := getLiveStore(liveID)
	if store == nil || typ == nil {
		return false
	}
	store.mu.RLock()
	val, ok := store.data[typ]
	store.mu.RUnlock()
	if !ok {
		return false
	}
	f(val)
	return true
}

func storeWithDataMut(liveID uint64, typ reflect.Type, f func(*any)) bool {
	// Mutate the stored value in place while holding the store lock.
	store := getLiveStore(liveID)
	if store == nil || typ == nil {
		return false
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	val, ok := store.data[typ]
	if !ok {
		return false
	}
	f(&val)
	store.data[typ] = val
	return true
}

// liveDataEntryBytes approximates the per-entry cost of the typed host data map
// (reflect.Type key, interface value, and map bucket overhead).
const liveDataEntryBytes = 48

// objIDEntryBytes approximates the per-entry cost of the ObjIds map (ObjID key, uint64
// value, and map bucket overhead).
const objIDEntryBytes = 24

func liveStoreBytesFor(liveID uint64) int {
	// Estimate memory owned by the live store's closure table and typed host data map.
	store := getLiveStore(liveID)
	if store == nil {
		return 0
	}
	store.mu.RLock()
	defer store.mu.RUnlock()

	// Sum struct header, closure table capacities, and typed host data entries.
	bytes := int(unsafe.Sizeof(*store))
	bytes += cap(store.fns) * int(unsafe.Sizeof(localFnSlot{}))
	bytes += cap(store.fnFree) * int(unsafe.Sizeof(uint32(0)))
	bytes += len(store.data) * liveDataEntryBytes
	return bytes
}

// ---------- VM-side root and object-ID tables ----------

// Root is a pinned handle to a JavaScript value held by a LiveSession.
// The referenced value stays alive across GC cycles until unpinned via Unroot.
type Root struct {
	liveID     uint64
	slot       uint32
	generation uint32
}

type rootSlot struct {
	generation uint32
	occupied   bool
	val        Value
}

// LiveRoots holds the pinned root table and recycled host function indices for a LiveSession.
type LiveRoots struct {
	liveID uint64
	pinned []rootSlot
	free   []uint32
	fnFree []int
}

// NewLiveRoots allocates a LiveRoots table and registers its backing liveStore.
func NewLiveRoots() *LiveRoots {
	id := nextLiveID()
	registerLiveStore(id)
	return &LiveRoots{liveID: id}
}

// Values returns all currently pinned Values for GC root marking.
func (lr *LiveRoots) Values() []Value {
	out := make([]Value, 0, len(lr.pinned))
	for _, s := range lr.pinned {
		if s.occupied {
			out = append(out, s.val)
		}
	}
	return out
}

// Insert pins v and returns its ABA-safe Root handle.
func (lr *LiveRoots) Insert(v Value) (Root, bool) {
	// Reuse a freed slot if available, preserving its incremented generation.
	if n := len(lr.free); n > 0 {
		slot := lr.free[n-1]
		lr.free = lr.free[:n-1]
		entry := &lr.pinned[slot]
		entry.occupied = true
		entry.val = v
		return Root{liveID: lr.liveID, slot: slot, generation: entry.generation}, true
	}
	if len(lr.pinned) >= math.MaxUint32 {
		return Root{}, false
	}
	slot := uint32(len(lr.pinned))
	lr.pinned = append(lr.pinned, rootSlot{generation: 1, occupied: true, val: v})
	return Root{liveID: lr.liveID, slot: slot, generation: 1}, true
}

// Get resolves root to its pinned Value, returning false if stale or from another session.
func (lr *LiveRoots) Get(root Root) (Value, bool) {
	if root.liveID != lr.liveID || root.generation == 0 || int(root.slot) >= len(lr.pinned) {
		return ValueUndef(), false
	}
	entry := &lr.pinned[root.slot]
	if !entry.occupied || entry.generation != root.generation {
		return ValueUndef(), false
	}
	return entry.val, true
}

// Remove unpins root in O(1), advancing its slot generation to invalidate stale copies.
func (lr *LiveRoots) Remove(root Root) {
	if root.liveID != lr.liveID || root.generation == 0 || int(root.slot) >= len(lr.pinned) {
		return
	}
	entry := &lr.pinned[root.slot]
	if entry.occupied && entry.generation == root.generation {
		entry.occupied = false
		entry.val = ValueUndef()
		entry.generation = nextGen(entry.generation)
		lr.free = append(lr.free, root.slot)
	}
}

// TableBytes returns approximate bytes used by the root and free-list tables.
func (lr *LiveRoots) TableBytes() int {
	return int(unsafe.Sizeof(*lr)) +
		cap(lr.pinned)*int(unsafe.Sizeof(rootSlot{})) +
		cap(lr.free)*int(unsafe.Sizeof(uint32(0))) +
		cap(lr.fnFree)*int(unsafe.Sizeof(int(0)))
}

// ObjIds assigns ABA-safe monotonic identities to live heap objects within a VM.
type ObjIds struct {
	next uint64
	m    map[ObjID]uint64
}

// NewObjIds initializes an ObjIds map starting at ID 1.
func NewObjIds() *ObjIds {
	return &ObjIds{next: 1, m: make(map[ObjID]uint64)}
}

// GetOrAssign returns the existing identity for id or assigns the next non-zero ID.
func (o *ObjIds) GetOrAssign(id ObjID) uint64 {
	if assigned, ok := o.m[id]; ok {
		return assigned
	}
	assigned := o.next
	o.next++
	if o.next == 0 {
		o.next = 1
	}
	o.m[id] = assigned
	return assigned
}

// Forget removes a swept heap slot's identity so future reuse gets a fresh ID.
func (o *ObjIds) Forget(id ObjID) {
	delete(o.m, id)
}

// TableBytes returns approximate bytes used by the ObjIds map.
func (o *ObjIds) TableBytes() int {
	return int(unsafe.Sizeof(*o)) + len(o.m)*objIDEntryBytes
}

// ---------- LiveSession ----------

// LiveSession is a non-snapshotable live VM session designed for high-frequency direct
// host-to-JS calls with pinned Root handles, GC-reclaimed local closures, and typed host data.
type LiveSession struct {
	program *Program
}

// StartLiveSession initializes a new LiveSession by executing code under rt and options.
func (rt *Runtime) StartLiveSession(code Code, opts ProgramOptions) (*LiveSession, *Diagnostic) {
	// Run startup code, drop durable SessionState exports so top-level values are not pinned.
	program := NewProgram(rt, code, opts, true)
	vm := program.sessionVM()
	if vm.Fatal != nil {
		if vm.Live != nil {
			unregisterLiveStore(vm.Live.liveID)
		}
		return nil, vm.Fatal
	}
	vm.Session = nil
	return &LiveSession{program: program}, nil
}

func (s *LiveSession) vm() *VM {
	return s.program.sessionVM()
}

func (s *LiveSession) liveID() uint64 {
	return s.vm().Live.liveID
}

// Close releases the LiveSession's backing liveStore (local closures and typed host data).
func (s *LiveSession) Close() {
	if vm := s.vm(); vm != nil && vm.Live != nil {
		unregisterLiveStore(vm.Live.liveID)
	}
}

// Enter runs f directly inside the live VM under the session's configured limits.
func (s *LiveSession) Enter(f func(*HostCtx)) *Diagnostic {
	limits := s.vm().Limits
	return s.EnterWith(limits, f)
}

// EnterWith runs f inside the live VM under temporary limits, restoring the session's
// own limits afterwards even on panic. Invalid limits are rejected without poisoning the session.
func (s *LiveSession) EnterWith(limits Limits, f func(*HostCtx)) (diag *Diagnostic) {
	// Validate override limits and check for an existing sticky fatal error.
	if err := limits.Validate(); err != nil {
		return &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}
	}
	vm := s.vm()
	if vm.Fatal != nil {
		return vm.Fatal
	}

	// Save previous limits, heap meter, CPU/slice meters, and step counter, restoring on exit.
	previous := vm.Limits
	previousSteps := vm.Host.Steps
	savedHeap := vm.EnterHeapLimit(limits.MaxHeapBytes)
	var savedCPU *CPUMeter
	if limits.Clock == ClockWall {
		savedCPU = vm.CPU
		vm.CPU = nil
	}
	previousHadSlice := vm.Slice != nil
	var savedSlice *SliceMeter
	if limits.SliceMs == nil {
		savedSlice = vm.Slice
		vm.Slice = nil
	}
	vm.Limits = limits

	defer func() {
		// Restore all saved execution meters and limits regardless of normal return or panic.
		vm.Limits = previous
		vm.RestoreHeapLimit(savedHeap)
		if previous.Clock == ClockWall {
			vm.CPU = nil
		} else if savedCPU != nil {
			savedCPU.Reset()
			vm.CPU = savedCPU
		} else if vm.CPU != nil {
			vm.CPU.Reset()
		}
		if previous.SliceMs == nil {
			vm.Slice = nil
		} else if savedSlice != nil {
			vm.Slice = savedSlice
		} else if !previousHadSlice {
			vm.Slice = nil
		}
		vm.Host.Steps = previousSteps
	}()

	// Initialize per-entry timers, step budget, and heap usage baseline.
	now := time.Now()
	vm.Start = now
	if limits.Clock == ClockThreadCPU && vm.CPU == nil {
		vm.CPU = &CPUMeter{}
	}
	if limits.TimeoutMs != nil && vm.CPU != nil {
		vm.CPU.EnterAt(now)
	}
	if limits.SliceMs != nil {
		vm.Slice = &SliceMeter{StartedAt: now}
	}
	vm.StackBudget = RunStackBudget
	vm.Host.Steps = 0
	usedBefore := vm.Heap.Used

	// Execute f and drain any queued microtasks, converting panics into a sticky fatal failure.
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		ctx := NewHostCtx(vm, &now)
		f(ctx)
		vm.EndHostSpan(ctx.span)
		if vm.Fatal == nil && len(vm.PendingJobs) > 0 {
			vm.DrainJobs()
		}
	}()
	if panicked {
		const msg = "The host panicked during a live session call."
		if vm.Fatal == nil {
			vm.Fatal = &Diagnostic{Kind: DiagnosticExecutionFailure, Message: msg}
		}
		return vm.Fatal
	}

	// Run bounded exit GC when not fatal, then surface any fatal diagnostic.
	if vm.Fatal == nil {
		vm.GCLiveExit(usedBefore)
	}
	return vm.Fatal
}

// EnterVal runs f inside s and returns its typed result alongside any fatal Diagnostic.
func EnterVal[R any](s *LiveSession, f func(*HostCtx) R) (R, *Diagnostic) {
	var out R
	diag := s.Enter(func(ctx *HostCtx) {
		out = f(ctx)
	})
	if diag != nil {
		var zero R
		return zero, diag
	}
	return out, nil
}

// EnterValWith runs f inside s under temporary limits and returns its typed result.
func EnterValWith[R any](s *LiveSession, limits Limits, f func(*HostCtx) R) (R, *Diagnostic) {
	var out R
	diag := s.EnterWith(limits, func(ctx *HostCtx) {
		out = f(ctx)
	})
	if diag != nil {
		var zero R
		return zero, diag
	}
	return out, nil
}

// TakeLogs drains and returns all lines logged via console.* since the last call.
func (s *LiveSession) TakeLogs() []string {
	raw := s.vm().TakeLogs()
	out := make([]string, len(raw))
	for i, l := range raw {
		out[i] = HostText(l)
	}
	return out
}

// TakeUnhandledRejections drains all queued unhandled promise rejections and returns
// their formatted reasons without invoking JavaScript.
func (s *LiveSession) TakeUnhandledRejections() []string {
	vm := s.vm()
	unhandled := vm.Host.Unhandled
	vm.Host.Unhandled = nil
	out := make([]string, len(unhandled))
	for i, u := range unhandled {
		out[i] = FormatValReadonly(vm, u.Reason)
	}
	return out
}

// Unroot unpins a slice of Root handles in O(1) per root without entering JS.
func (s *LiveSession) Unroot(roots []Root) {
	if live := s.vm().Live; live != nil {
		for _, r := range roots {
			live.Remove(r)
		}
	}
}

// SetData stores a typed host value on this LiveSession, replacing any previous value of the same type.
func (s *LiveSession) SetData(val any) {
	storeSetData(s.liveID(), val)
}

// WithData passes the stored host value of type typ to f, returning false if absent.
func (s *LiveSession) WithData(typ reflect.Type, f func(any)) bool {
	return storeWithData(s.liveID(), typ, f)
}

// WithDataMut passes a pointer to the stored host value of type typ to f for in-place mutation.
func (s *LiveSession) WithDataMut(typ reflect.Type, f func(*any)) bool {
	return storeWithDataMut(s.liveID(), typ, f)
}

// SetSessionData stores a typed value T on s.
func SetSessionData[T any](s *LiveSession, val T) {
	storeSetData(s.liveID(), val)
}

// WithSessionData borrows the stored value of type T on s and returns f's result.
func WithSessionData[T any, R any](s *LiveSession, f func(*T) R) (R, bool) {
	var res R
	ok := storeWithData(s.liveID(), reflect.TypeFor[T](), func(v any) {
		typed := v.(T)
		res = f(&typed)
	})
	return res, ok
}

// WithSessionDataMut mutably borrows the stored value of type T on s and writes back changes.
func WithSessionDataMut[T any, R any](s *LiveSession, f func(*T) R) (R, bool) {
	var res R
	ok := storeWithDataMut(s.liveID(), reflect.TypeFor[T](), func(p *any) {
		typed := (*p).(T)
		res = f(&typed)
		*p = typed
	})
	return res, ok
}

// HeapBytes measures and returns the live reachable heap bytes of this session.
func (s *LiveSession) HeapBytes() int {
	vm := s.vm()
	bytes := vm.MeasureHeapBytes()
	vm.Host.HeapBytes = bytes
	return int(bytes)
}

// AllocatedBytes returns a breakdown of approximate heap and VM-table bytes for this session.
func (s *LiveSession) AllocatedBytes() AllocatedBytes {
	return s.vm().AllocatedBytes()
}

// AllocatedBytesDedup returns approximate bytes, deduplicating shared structures against seenShared.
func (s *LiveSession) AllocatedBytesDedup(seenShared map[uintptr]struct{}) AllocatedBytes {
	return s.vm().AllocatedBytesDedup(seenShared)
}

// GCStep runs one bounded incremental GC step when a cycle is active or due.
func (s *LiveSession) GCStep() {
	s.vm().GCStepBounded()
}

// CollectGarbage finishes any active GC cycle and runs one complete collection cycle to Idle.
func (s *LiveSession) CollectGarbage() {
	s.vm().GCCollectFull()
}

// EvalCompiled merges a precompiled module into this session and executes it synchronously.
func (s *LiveSession) EvalCompiled(module *CompiledModule) Outcome {
	return s.program.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return evalCompiledInSession(vm, module)
	})
}

// EvalModule compiles source as a named module and executes it in this session.
func (s *LiveSession) EvalModule(source, name string) Outcome {
	return s.program.evalModule(source, name)
}

// IsFatal reports whether this LiveSession has terminated with a fatal error.
func (s *LiveSession) IsFatal() bool {
	return s.vm().Fatal != nil
}

// ---------- HostCtx live-session methods ----------

// Root pins v in the enclosing LiveSession's root table so it survives GC across Enter calls.
// Returns (Root{}, false) outside a LiveSession or if v is doomed.
func (c *HostCtx) Root(v Val) (Root, bool) {
	if c.vm.Live == nil || c.vm.GCIsDoomed(v.v) {
		return Root{}, false
	}
	// SATB write barrier: keep newly rooted values alive when incremental marking is active.
	if c.vm.Heap.Marking {
		c.vm.GCShadeValue(v.v)
	}
	return c.vm.Live.Insert(v.v)
}

// GetRoot resolves a pinned Root back to a Val in O(1), returning false if stale, foreign, or doomed.
func (c *HostCtx) GetRoot(root Root) (Val, bool) {
	if c.vm.Live == nil {
		return Val{}, false
	}
	v, ok := c.vm.Live.Get(root)
	if !ok || c.vm.GCIsDoomed(v) {
		return Val{}, false
	}
	return ValOf(v), true
}

// Unroot unpins root in O(1). Safe no-op for stale/foreign roots or outside a LiveSession.
func (c *HostCtx) Unroot(root Root) {
	if c.vm.Live != nil {
		c.vm.Live.Remove(root)
	}
}

// LocalFn creates a JS function backed by a single-session closure that is automatically
// reclaimed when GC sweeps the JS function object. Returns a TypeError outside a LiveSession.
func (c *HostCtx) LocalFn(name string, f LocalFn) (Val, error) {
	// Ensure we are inside a LiveSession and register the closure in the liveStore.
	if c.vm.Live == nil {
		return Val{}, &ThrownError{Val: c.TypeError("HostCtx::local_fn can only be called inside a LiveSession.")}
	}
	liveID := c.vm.Live.liveID
	slot, gen, ok := insertLocalFn(liveID, f)
	if !ok {
		return Val{}, &ThrownError{Val: c.TypeError("Failed to register local host function.")}
	}

	// Allocate or reuse a host function entry and wrap it in a JS Native function object.
	entry := FnEntry{
		Kind:        CalleeLocal,
		LiveID:      liveID,
		Slot:        slot,
		Generation:  gen,
		Label:       name,
		Reclaimable: true,
	}
	var fnIdx int
	if n := len(c.vm.Live.fnFree); n > 0 {
		fnIdx = c.vm.Live.fnFree[n-1]
		c.vm.Live.fnFree = c.vm.Live.fnFree[:n-1]
		c.vm.Host.Functions[fnIdx] = entry
	} else {
		fnIdx = len(c.vm.Host.Functions)
		c.vm.Host.Functions = append(c.vm.Host.Functions, entry)
	}

	// Allocate the callable JS function object pointing to fnIdx.
	fp := c.vm.FunctionProto
	atom := c.vm.Atoms.Intern(ExternalText(name))
	id := c.vm.Alloc(Obj{
		Proto:  &fp,
		Kind:   ObjNative,
		Native: &NativeData{Name: atom, FnIndex: fnIdx},
	})
	return ValOf(ValueObj(id)), nil
}

// SetData stores a typed host value on the enclosing LiveSession (no-op outside a LiveSession).
func (c *HostCtx) SetData(val any) {
	if c.vm.Live != nil {
		storeSetData(c.vm.Live.liveID, val)
	}
}

// WithData borrows the stored host value of type typ on the enclosing LiveSession.
func (c *HostCtx) WithData(typ reflect.Type, f func(any)) bool {
	if c.vm.Live == nil {
		return false
	}
	return storeWithData(c.vm.Live.liveID, typ, f)
}

// WithDataMut mutably borrows the stored host value of type typ on the enclosing LiveSession.
func (c *HostCtx) WithDataMut(typ reflect.Type, f func(*any)) bool {
	if c.vm.Live == nil {
		return false
	}
	return storeWithDataMut(c.vm.Live.liveID, typ, f)
}

// SetCtxData stores a typed value T on the enclosing LiveSession.
func SetCtxData[T any](c *HostCtx, val T) {
	if c.vm.Live != nil {
		storeSetData(c.vm.Live.liveID, val)
	}
}

// WithCtxData borrows the stored value of type T on the enclosing LiveSession.
func WithCtxData[T any, R any](c *HostCtx, f func(*T) R) (R, bool) {
	// Look up the typed host value on the enclosing LiveSession if present.
	if c.vm.Live == nil {
		var zero R
		return zero, false
	}
	var res R
	ok := storeWithData(c.vm.Live.liveID, reflect.TypeFor[T](), func(v any) {
		typed := v.(T)
		res = f(&typed)
	})
	return res, ok
}

// WithCtxDataMut mutably borrows the stored value of type T on the enclosing LiveSession.
func WithCtxDataMut[T any, R any](c *HostCtx, f func(*T) R) (R, bool) {
	// Mutably borrow and write back the typed host value on the enclosing LiveSession.
	if c.vm.Live == nil {
		var zero R
		return zero, false
	}
	var res R
	ok := storeWithDataMut(c.vm.Live.liveID, reflect.TypeFor[T](), func(p *any) {
		typed := (*p).(T)
		res = f(&typed)
		*p = typed
	})
	return res, ok
}

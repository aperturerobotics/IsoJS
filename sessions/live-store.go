package sessions

import (
	"math"
	"reflect"
	"sync"
	"sync/atomic"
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

// liveStores maps a live session's id to its store. It is a sync.Map because
// sessions register and unregister concurrently while closures look stores up.
var liveStores sync.Map

func registerLiveStore(liveID uint64) {
	// Allocate and register an empty liveStore for liveID.
	liveStores.Store(liveID, &liveStore{})
}

func unregisterLiveStore(liveID uint64) {
	liveStores.Delete(liveID)
}

func getLiveStore(liveID uint64) *liveStore {
	// Look up the liveStore for liveID, or nil when it is not registered.
	v, ok := liveStores.Load(liveID)
	if !ok {
		return nil
	}
	return v.(*liveStore)
}

func insertLocalFn(liveID uint64, fn LocalFn) (uint32, uint32, bool) {
	// Allocate from the free list when available, otherwise append a fresh slot.
	store := getLiveStore(liveID)
	if store == nil {
		return 0, 0, false
	}
	store.mu.Lock()
	if n := len(store.fnFree); n > 0 {
		slot := store.fnFree[n-1]
		store.fnFree = store.fnFree[:n-1]
		store.fns[slot].fn = fn
		gen := store.fns[slot].generation
		store.mu.Unlock()
		return slot, gen, true
	}

	// Append a fresh slot with initial generation 1 when the free list is empty.
	if len(store.fns) >= math.MaxUint32 {
		store.mu.Unlock()
		return 0, 0, false
	}
	slot := uint32(len(store.fns))
	store.fns = append(store.fns, localFnSlot{generation: 1, fn: fn})
	store.mu.Unlock()
	return slot, 1, true
}

func lookupLocalFn(liveID uint64, slot uint32, generation uint32) LocalFn {
	// Generation zero is never issued, and an unknown session has no store.
	if generation == 0 {
		return nil
	}
	store := getLiveStore(liveID)
	if store == nil {
		return nil
	}

	// Under the read lock, reject slots past the table.
	store.mu.RLock()
	if int(slot) >= len(store.fns) {
		store.mu.RUnlock()
		return nil
	}

	// Verify generation matches before returning the stored closure.
	entry := &store.fns[slot]
	var fn LocalFn
	if entry.generation == generation {
		fn = entry.fn
	}
	store.mu.RUnlock()
	return fn
}

// reclaimLocalFns releases GC-swept local closures and bumps their slot generations.
func reclaimLocalFns(reclaimed []reclaimedLocalFn) {
	// Batch consecutive reclaimed closures for the same live session under one
	// store lookup and lock acquisition.
	for i := 0; i < len(reclaimed); {
		liveID := reclaimed[i].liveID
		end := i + 1
		for end < len(reclaimed) && reclaimed[end].liveID == liveID {
			end++
		}
		store := getLiveStore(liveID)
		if store != nil {
			store.mu.Lock()
			for j := i; j < end; j++ {
				r := reclaimed[j]
				if int(r.slot) < len(store.fns) {
					entry := &store.fns[r.slot]
					if entry.generation == r.generation && entry.fn != nil {
						entry.fn = nil
						entry.generation = nextGen(entry.generation)
						store.fnFree = append(store.fnFree, r.slot)
					}
				}
			}
			store.mu.Unlock()
		}
		i = end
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

	// A thrown value passes through as the JS exception, and any other error becomes an Error object.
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
	if store.data == nil {
		store.data = make(map[reflect.Type]any)
	}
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
	// A missing store or type has nothing to mutate.
	store := getLiveStore(liveID)
	if store == nil || typ == nil {
		return false
	}

	// Mutate the stored value in place while holding the store lock.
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

// ---------- LiveSession ----------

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

package sessions

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
	"unsafe"
)

// VM is the execution engine instance owned by a Session or LiveSession.
type VM struct {
	// Heap is the object heap and its collector state.
	Heap Heap
	// Atoms is the table of interned strings.
	Atoms *AtomTable
	// BigInts is the decimal text of each BigInt, indexed by id.
	BigInts []string
	// Names is the atoms of the keys the VM looks up by name.
	Names WellKnownNames
	// Globals is the values of the global slots compiled code reads.
	Globals []Value
	// GlobalNames is the atom of each global slot.
	GlobalNames []Atom
	// GlobalMap is the value of each global by name.
	GlobalMap map[Atom]Value
	// ResolvedGlobals is the globals whose values the host has set or resolved.
	ResolvedGlobals map[Atom]struct{}
	// Host is the host-side tables, meters and logs.
	Host HostState
	// Limits is the limits the VM runs under.
	Limits Limits
	// Fatal is the failure that ended the session, or nil while it is usable.
	Fatal *Diagnostic
	// Session is the state of a durable session, or nil for a live session.
	Session *SessionState
	// Live is the pinned roots of a live session, or nil for a durable session.
	Live *LiveRoots
	// ObjectIDs is the stable ids handed out for objects, or nil until the first
	// is requested.
	ObjectIDs *ObjIds
	// CPU is the CPU time meter, or nil when none is in force.
	CPU *CPUMeter
	// Slice is the slice time meter, or nil when none is in force.
	Slice *SliceMeter
	// HeapMeter is the heap usage meter, or nil when there is no heap limit.
	HeapMeter *HeapMeter
	// PendingJobs is the microtasks waiting to run.
	PendingJobs []func(*VM)
	// Suspended is set while the run is parked and cannot be driven.
	Suspended bool
	// Protos is the compiled function prototypes.
	Protos []*FuncProto
	// LoadedModules is the modules merged into the VM.
	LoadedModules []*CompiledModule
	// LazyLoaded is the bits of the lazily initialized builtins that have been
	// loaded.
	LazyLoaded uint32
	// HostGlobals is the constructors of the globals the host supplies.
	HostGlobals map[string]func(*VM) Value
	// BuiltinGlobals is the constructors of the built-in globals.
	BuiltinGlobals map[string]func(*VM) Value
	// Start is when the current entry began.
	Start time.Time
	// StackBudget is the native stack bytes the run may still use.
	StackBudget int
	// ErrorProto is the prototype of Error.
	ErrorProto ObjID
	// TypeErrorProto is the prototype of TypeError.
	TypeErrorProto ObjID
	// SyntaxErrProto is the prototype of SyntaxError.
	SyntaxErrProto ObjID
	// RangeErrProto is the prototype of RangeError.
	RangeErrProto ObjID
	// FunctionProto is the prototype of functions.
	FunctionProto ObjID
	// ObjectProto is the prototype of plain objects.
	ObjectProto ObjID
	// ArrayProto is the prototype of arrays.
	ArrayProto ObjID
	// BuildID names the build whose snapshots the VM can restore.
	BuildID string
	// BytecodeHash is the hash of the bytecode the VM runs.
	BytecodeHash uint64
	// OnContinue is called to continue a run that was parked, or nil when there is
	// none.
	OnContinue func(*VM)
	// OnDrive is called to drive the run's pending work, or nil when there is
	// none.
	OnDrive func(*VM)
}

// NewVM initializes a fresh VM with core prototypes and tables.
func NewVM(limits Limits) *VM {
	// Build the empty VM with its tables and limits, and no objects yet.
	atoms := NewAtomTable()
	vm := &VM{
		Atoms:           atoms,
		GlobalMap:       make(map[Atom]Value),
		ResolvedGlobals: make(map[Atom]struct{}),
		Limits:          limits,
		Host: HostState{
			Metadata: make(map[string]string),
		},
		HostGlobals:    make(map[string]func(*VM) Value),
		BuiltinGlobals: make(map[string]func(*VM) Value),
		StackBudget:    RunStackBudget,
		BuildID:        "isojs-go-1",
	}

	// Intern the atoms that error and array machinery look up by name.
	vm.Names = WellKnownNames{
		Name:    atoms.Intern("name"),
		Message: atoms.Intern("message"),
		Length:  atoms.Intern("length"),
	}

	// Allocate the core prototypes. Array and Function prototypes chain to Object, and the error
	// prototypes come from allocErrorProto.
	vm.ObjectProto = vm.Alloc(Obj{Kind: ObjOrdinary})
	vm.ArrayProto = vm.Alloc(Obj{Proto: &vm.ObjectProto, Kind: ObjOrdinary})
	vm.FunctionProto = vm.Alloc(Obj{Proto: &vm.ObjectProto, Kind: ObjOrdinary})
	vm.ErrorProto = vm.allocErrorProto("Error")
	vm.TypeErrorProto = vm.allocErrorProto("TypeError")
	vm.SyntaxErrProto = vm.allocErrorProto("SyntaxError")
	vm.RangeErrProto = vm.allocErrorProto("RangeError")

	// Create only the meters that the limits ask for.
	if limits.MaxHeapBytes != nil {
		vm.HeapMeter = &HeapMeter{Limit: *limits.MaxHeapBytes}
	}
	if limits.Clock == ClockThreadCPU {
		vm.CPU = &CPUMeter{}
	}
	if limits.SliceMs != nil {
		vm.Slice = &SliceMeter{}
	}
	return vm
}

func (vm *VM) allocErrorProto(name string) ObjID {
	id := vm.Alloc(Obj{Proto: &vm.ObjectProto, Kind: ObjOrdinary})
	vm.Heap.Objs[id].Props = append(vm.Heap.Objs[id].Props, Prop{
		Key:   vm.Names.Name,
		Flags: PropWritable | PropConfigurable,
		Val:   vm.StringOfStr(name),
	})
	return id
}

// Alloc allocates a new object on the VM heap and returns its ObjID.
func (vm *VM) Alloc(o Obj) ObjID {
	// Objects born during marking start marked, so this cycle cannot sweep them.
	if vm.Heap.Marking {
		o.Marked = true
	}

	// Append the object and update the live, used, and debt counters, charging the heap meter if any.
	id := ObjID(len(vm.Heap.Objs))
	vm.Heap.Objs = append(vm.Heap.Objs, o)
	vm.Heap.LiveCount++
	vm.Heap.Used++
	vm.Heap.Debt++
	if vm.HeapMeter != nil {
		vm.ChargeHeap(objHeaderBytes)
	}
	return id
}

// NewObject allocates an empty ordinary object.
func (vm *VM) NewObject() ObjID {
	p := vm.ObjectProto
	return vm.Alloc(Obj{Proto: &p, Kind: ObjOrdinary})
}

// NewArray allocates a dense array containing items.
func (vm *VM) NewArray(items []Value) Value {
	// Copy items so the array owns its backing slice, then allocate it with the Array prototype.
	p := vm.ArrayProto
	copied := make([]Value, len(items))
	copy(copied, items)
	id := vm.Alloc(Obj{Proto: &p, Kind: ObjArray, Items: copied})
	return ValueObj(id)
}

// StringOfStr interns s and returns a string Value.
func (vm *VM) StringOfStr(s string) Value {
	a := vm.Atoms.Intern(s)
	return ValueStr(StrID(a))
}

// Text returns the raw text of string s.
func (vm *VM) Text(s StrID) string {
	return vm.Atoms.Text(Atom(s))
}

// BigText returns the decimal text of BigInt id.
func (vm *VM) BigText(id BigID) string {
	if int(id) < len(vm.BigInts) {
		return vm.BigInts[id]
	}
	return "0"
}

// AtomVal converts an Atom into a string Value.
func (vm *VM) AtomVal(a Atom) Value {
	return ValueStr(StrID(a))
}

// TypeOf returns the JavaScript typeof result for v.
func (vm *VM) TypeOf(v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "object"
	case KindBool:
		return "boolean"
	case KindNum:
		return "number"
	case KindStr:
		return "string"
	case KindSym:
		return "symbol"
	case KindBig:
		return "bigint"
	case KindObj:
		if vm.IsCallable(v) {
			return "function"
		}
		return "object"
	default:
		return "undefined"
	}
}

// IsCallable reports whether v is a callable function object.
func (vm *VM) IsCallable(v Value) bool {
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		return false
	}
	o := &vm.Heap.Objs[v.ID]
	if o.Freed {
		return false
	}
	return o.Kind == ObjClosure || o.Kind == ObjNative || o.Kind == ObjBound
}

// IsNamespace reports whether id refers to a module namespace object.
func (vm *VM) IsNamespace(id ObjID) bool {
	if int(id) >= len(vm.Heap.Objs) {
		return false
	}
	return vm.Heap.Objs[id].Flags&FlagNamespace != 0
}

// MakeError creates an Error object with the given prototype and message.
func (vm *VM) MakeError(proto ObjID, message string) Value {
	p := proto
	id := vm.Alloc(Obj{Proto: &p, Kind: ObjError})
	if message != "" {
		vm.Heap.Objs[id].Props = append(vm.Heap.Objs[id].Props, Prop{
			Key:   vm.Names.Message,
			Flags: PropWritable | PropConfigurable,
			Val:   vm.StringOfStr(message),
		})
	}
	return ValueObj(id)
}

// TypeErrorVal creates a TypeError object.
func (vm *VM) TypeErrorVal(message string) Value {
	return vm.MakeError(vm.TypeErrorProto, message)
}

// SyntaxErrorVal creates a SyntaxError object.
func (vm *VM) SyntaxErrorVal(message string) Value {
	return vm.MakeError(vm.SyntaxErrProto, message)
}

// RangeErrorVal creates a RangeError object.
func (vm *VM) RangeErrorVal(message string) Value {
	return vm.MakeError(vm.RangeErrProto, message)
}

// ChargeHeap adds bytes to the active heap meter, setting a fatal MemoryLimit if exceeded.
func (vm *VM) ChargeHeap(bytes uint64) {
	if vm.HeapMeter == nil {
		return
	}
	vm.HeapMeter.Charged += bytes
	if vm.HeapMeter.Limit > 0 && vm.HeapMeter.Charged > vm.HeapMeter.Limit {
		if vm.Fatal == nil {
			vm.Fatal = &Diagnostic{
				Kind:    DiagnosticMemoryLimit,
				Message: "Memory limit exceeded.",
			}
		}
	}
}

// ChargeProps charges for newly added object properties.
func (vm *VM) ChargeProps(id ObjID, beforeLen int) {
	if vm.HeapMeter == nil || int(id) >= len(vm.Heap.Objs) {
		return
	}
	afterLen := len(vm.Heap.Objs[id].Props)
	if afterLen > beforeLen {
		vm.ChargeHeap(uint64(afterLen-beforeLen) * propSlotBytes)
	}
}

// ChargeElements charges for newly appended array elements.
func (vm *VM) ChargeElements(count int) {
	if vm.HeapMeter != nil && count > 0 {
		vm.ChargeHeap(uint64(count) * elemSlotBytes)
	}
}

// GCShadeValue marks v as reachable when incremental marking is active (SATB barrier).
func (vm *VM) GCShadeValue(v Value) {
	if !vm.Heap.Marking || v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		return
	}
	vm.Heap.Objs[v.ID].Marked = true
}

// GCIsDoomed reports whether v points to a freed or un-marked object during sweep phases.
func (vm *VM) GCIsDoomed(v Value) bool {
	// Non-objects are never collected, and an out of range or freed object is already gone.
	if v.Kind != KindObj {
		return false
	}
	if int(v.ID) >= len(vm.Heap.Objs) {
		return true
	}
	o := &vm.Heap.Objs[v.ID]
	if o.Freed {
		return true
	}

	// A live object is doomed only in the sweep phases and only while it is unmarked.
	if (vm.Heap.Phase == GCSweepWeak || vm.Heap.Phase == GCSweep) && !o.Marked {
		return true
	}
	return false
}

// GCInSweepPast reports whether GC is in the Sweep phase and has already passed id.
func (vm *VM) GCInSweepPast(id ObjID) bool {
	return vm.Heap.Phase == GCSweep && int(id) < vm.Heap.SweepCursor
}

// GCPending reports whether an incremental GC cycle is currently in progress.
func (vm *VM) GCPending() bool {
	return vm.Heap.Phase != GCIdle
}

// GCStart begins an incremental mark-sweep GC cycle.
func (vm *VM) GCStart() {
	// Only an idle collector can start a cycle.
	if vm.Heap.Phase != GCIdle {
		return
	}

	// Clear every mark, enter the mark phase with the sweep cursor at zero, and mark the roots.
	for i := range vm.Heap.Objs {
		vm.Heap.Objs[i].Marked = false
	}
	vm.Heap.Marking = true
	vm.Heap.Phase = GCMark
	vm.Heap.SweepCursor = 0
	vm.markRoots()
}

func (vm *VM) markRoots() {
	// The core prototypes and the global tables are always roots.
	coreProtos := []ObjID{
		vm.ObjectProto, vm.ArrayProto, vm.FunctionProto,
		vm.ErrorProto, vm.TypeErrorProto, vm.SyntaxErrProto, vm.RangeErrProto,
	}
	for _, id := range coreProtos {
		vm.markObj(id)
	}
	for _, v := range vm.GlobalMap {
		vm.markVal(v)
	}
	for _, v := range vm.Globals {
		vm.markVal(v)
	}

	// The session exports, the live roots, and the unhandled rejections keep their values alive.
	if vm.Session != nil && vm.Session.Exports != nil {
		vm.markVal(*vm.Session.Exports)
	}
	if vm.Live != nil {
		for _, v := range vm.Live.Values() {
			vm.markVal(v)
		}
	}
	for _, u := range vm.Host.Unhandled {
		vm.markObj(u.Promise)
		vm.markVal(u.Reason)
	}
}

func (vm *VM) markVal(v Value) {
	if v.Kind == KindObj {
		vm.markObj(ObjID(v.ID))
	}
}

func (vm *VM) markObj(root ObjID) {
	// Walk reachable heap objects iteratively so deep object graphs cannot overflow the stack.
	work := []ObjID{root}
	pushVal := func(v Value) {
		if v.Kind == KindObj {
			work = append(work, ObjID(v.ID))
		}
	}
	for len(work) > 0 {
		id := work[len(work)-1]
		work = work[:len(work)-1]
		if int(id) >= len(vm.Heap.Objs) {
			continue
		}
		o := &vm.Heap.Objs[id]
		if o.Freed || o.Marked {
			continue
		}
		o.Marked = true
		if o.Proto != nil {
			work = append(work, *o.Proto)
		}
		for _, p := range o.Props {
			pushVal(p.Val)
			pushVal(p.Getter)
			pushVal(p.Setter)
		}
		for _, item := range o.Items {
			pushVal(item)
		}
		if o.Kind == ObjHostItems {
			for _, h := range o.HostHooks {
				pushVal(h)
			}
		}
		if o.Kind == ObjClosure && o.Closure != nil {
			pushVal(o.Closure.This)
		}
	}
}

// GCStepOne advances the incremental GC by one bounded step and reports whether it returned to Idle.
func (vm *VM) GCStepOne() bool {
	const sweepChunk = 256
	switch vm.Heap.Phase {
	case GCIdle:
		return true
	case GCMark:
		vm.markRoots()
		vm.Heap.Marking = false
		vm.Heap.Phase = GCSweepWeak
		return false
	case GCSweepWeak:
		vm.Heap.Phase = GCSweep
		vm.Heap.SweepCursor = 0
		return false
	case GCSweep:
		end := vm.Heap.SweepCursor + sweepChunk
		if end > len(vm.Heap.Objs) {
			end = len(vm.Heap.Objs)
		}
		var reclaimed []reclaimedLocalFn
		for i := vm.Heap.SweepCursor; i < end; i++ {
			o := &vm.Heap.Objs[i]
			if o.Freed || o.Marked {
				continue
			}
			o.Freed = true
			if vm.Heap.LiveCount > 0 {
				vm.Heap.LiveCount--
			}
			if vm.ObjectIDs != nil {
				vm.ObjectIDs.Forget(ObjID(i))
			}
			if o.Kind == ObjNative && o.Native != nil && o.Native.FnIndex >= 0 && o.Native.FnIndex < len(vm.Host.Functions) {
				entry := &vm.Host.Functions[o.Native.FnIndex]
				if entry.Reclaimable && entry.Kind == CalleeLocal {
					reclaimed = append(reclaimed, reclaimedLocalFn{
						liveID:     entry.LiveID,
						slot:       entry.Slot,
						generation: entry.Generation,
					})
					entry.Reclaimable = false
					if vm.Live != nil {
						vm.Live.fnFree = append(vm.Live.fnFree, o.Native.FnIndex)
					}
				}
			}
			// Release payload references so swept slots do not pin Go heap memory.
			o.Proto = nil
			o.Props = nil
			o.Items = nil
			o.Bytes = nil
			o.Closure = nil
			o.Native = nil
			o.RegExp = nil
			o.HostHooks = [3]Value{}
		}
		if len(reclaimed) > 0 {
			reclaimLocalFns(reclaimed)
		}
		vm.Heap.SweepCursor = end
		if vm.Heap.SweepCursor >= len(vm.Heap.Objs) {
			vm.Heap.Phase = GCTrim
		}
		return false
	case GCTrim:
		vm.Heap.Phase = GCIdle
		vm.Heap.Debt = 0
		return true
	default:
		vm.Heap.Phase = GCIdle
		return true
	}
}

// GCStepBounded runs at most one bounded incremental GC step when a cycle is running or due.
func (vm *VM) GCStepBounded() {
	if vm.Heap.Phase == GCIdle {
		if vm.Heap.Debt >= gcDebtThreshold {
			vm.GCStart()
		} else {
			return
		}
	}
	vm.GCStepOne()
}

// GCCollectFull finishes any active cycle and runs one complete collection cycle to Idle.
func (vm *VM) GCCollectFull() {
	if vm.Heap.Phase != GCIdle {
		for !vm.GCStepOne() {
		}
	}
	vm.GCStart()
	for !vm.GCStepOne() {
	}
}

// GCLiveExit performs bounded exit GC after a LiveSession.Enter call.
func (vm *VM) GCLiveExit(usedBefore int) {
	allocated := vm.Heap.Used - usedBefore
	if vm.Heap.Phase == GCIdle && allocated < gcDebtThreshold {
		return
	}
	vm.GCStepBounded()
}

// ObjectID returns an ABA-safe unique identity for a live heap object.
func (vm *VM) ObjectID(id ObjID) (uint64, bool) {
	if int(id) >= len(vm.Heap.Objs) || vm.GCIsDoomed(ValueObj(id)) {
		return 0, false
	}
	if vm.ObjectIDs == nil {
		vm.ObjectIDs = NewObjIds()
	}
	return vm.ObjectIDs.GetOrAssign(id), true
}

// OpRead reads property key from target v, walking the prototype chain and handling getters / HostItems.
func (vm *VM) OpRead(v Value, key Atom) (ReadResult, *Value) {
	// Reading from undefined or null throws a TypeError, and any other non-object reads as undefined.
	if v.Kind == KindUndef || v.Kind == KindUninit || v.Kind == KindNull {
		errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot read properties of %s (reading '%s')", vm.TypeOf(v), vm.Atoms.Text(key)))
		return ReadResult{}, &errVal
	}
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		return ReadResult{Val: ValueUndef()}, nil
	}
	id := ObjID(v.ID)
	o := &vm.Heap.Objs[id]

	// Handle dense array length and integer element reads directly.
	if o.Kind == ObjArray && key == vm.Names.Length {
		return ReadResult{Val: ValueNum(float64(len(o.Items)))}, nil
	}
	if o.Kind == ObjArray {
		if idx, ok := vm.Atoms.Index(key); ok {
			if uint(idx) < uint(len(o.Items)) && o.Items[idx].Kind != KindUninit {
				return ReadResult{Val: o.Items[idx]}, nil
			}
			return ReadResult{Val: ValueUndef()}, nil
		}
	}

	// Walk the prototype chain for the key, reporting a getter for the caller to invoke.
	cur := &id
	for hops := 0; cur != nil && hops < maxProtoHops; hops++ {
		if int(*cur) >= len(vm.Heap.Objs) {
			break
		}
		obj := &vm.Heap.Objs[*cur]
		if p := obj.PropFind(key); p != nil {
			if p.Flags&PropAccessor != 0 {
				if p.Getter.Kind == KindUndef || p.Getter.Kind == KindUninit {
					return ReadResult{Val: ValueUndef()}, nil
				}
				return ReadResult{IsGetter: true, Val: p.Getter}, nil
			}
			return ReadResult{Val: p.Val}, nil
		}
		cur = obj.Proto
	}

	// A host items object that has no such property asks its read hook, and anything else reads undefined.
	if o.Kind == ObjHostItems && key > SymLast && vm.IsCallable(o.HostHooks[0]) {
		res, errVal := vm.Call(o.HostHooks[0], v, []Value{vm.AtomVal(key), ValueBool(false)})
		if errVal != nil {
			return ReadResult{}, errVal
		}
		return ReadResult{Val: res}, nil
	}
	return ReadResult{Val: ValueUndef()}, nil
}

// OpWrite writes property key on target v, checking extensibility/writability and returning any setter to invoke.
func (vm *VM) OpWrite(v Value, key Atom, val Value) (*Value, *Value) {
	// Only objects have properties to set.
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot set properties of %s", vm.TypeOf(v)))
		return nil, &errVal
	}
	id := ObjID(v.ID)
	o := &vm.Heap.Objs[id]

	// An own property is either an accessor, whose setter is returned for the caller to invoke, or a
	// data slot that must be writable on an unfrozen object.
	if p := o.PropFind(key); p != nil {
		if p.Flags&PropAccessor != 0 {
			if p.Setter.Kind == KindUndef || p.Setter.Kind == KindUninit {
				errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot set property %s which has only a getter", vm.Atoms.Text(key)))
				return nil, &errVal
			}
			s := p.Setter
			return &s, nil
		}
		if p.Flags&PropWritable == 0 || o.Flags&FlagFrozen != 0 {
			errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot assign to read only property '%s'", vm.Atoms.Text(key)))
			return nil, &errVal
		}
		vm.GCShadeValue(val)
		p.Val = val
		return nil, nil
	}

	// A host items object forwards a missing property to its write hook.
	if o.Kind == ObjHostItems && key > SymLast && vm.IsCallable(o.HostHooks[1]) {
		_, errVal := vm.Call(o.HostHooks[1], v, []Value{vm.AtomVal(key), val, ValueBool(false)})
		if errVal != nil {
			return nil, errVal
		}
		return nil, nil
	}

	// Otherwise add a new enumerable, writable, configurable property unless the object is not extensible.
	if o.Flags&(FlagFrozen|FlagSealed|FlagNonExtensible) != 0 {
		errVal := vm.TypeErrorVal(fmt.Sprintf("Cannot add property %s, object is not extensible", vm.Atoms.Text(key)))
		return nil, &errVal
	}
	vm.GCShadeValue(val)
	o.Props = append(o.Props, Prop{
		Key:   key,
		Flags: PropEnumerable | PropWritable | PropConfigurable,
		Val:   val,
	})
	return nil, nil
}

// OpReadElem reads an indexed element from v.
func (vm *VM) OpReadElem(v Value, key Value) (ReadResult, *Value) {
	// Element reads only work on objects.
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		errVal := vm.TypeErrorVal("Cannot read element of non-object")
		return ReadResult{}, &errVal
	}

	// An integer key reads straight from an array, a Uint8 byte buffer, or a host items read hook.
	o := &vm.Heap.Objs[v.ID]
	if key.Kind == KindNum && key.Num >= 0 && key.Num <= MaxArrayLen && key.Num == math.Trunc(key.Num) {
		idx := uint32(key.Num)
		switch o.Kind {
		case ObjArray:
			if uint(idx) < uint(len(o.Items)) && o.Items[idx].Kind != KindUninit {
				return ReadResult{Val: o.Items[idx]}, nil
			}
			return ReadResult{Val: ValueUndef()}, nil
		case ObjBytes:
			if o.Bytes != nil && o.Bytes.Elem == ElemUint8 && uint(idx) < uint(len(o.Bytes.Buf)) {
				return ReadResult{Val: ValueNum(float64(o.Bytes.Buf[idx]))}, nil
			}
			return ReadResult{Val: ValueUndef()}, nil
		case ObjHostItems:
			if vm.IsCallable(o.HostHooks[0]) {
				res, errVal := vm.Call(o.HostHooks[0], v, []Value{vm.StringOfStr(strconv.FormatUint(uint64(idx), 10)), ValueBool(true)})
				if errVal != nil {
					return ReadResult{}, errVal
				}
				return ReadResult{Val: res}, nil
			}
		}
	}

	// Any other key is converted to text and read as a named property.
	atom := vm.Atoms.Intern(FormatValReadonly(vm, key))
	return vm.OpRead(v, atom)
}

// OpWriteElem writes an indexed element on v.
func (vm *VM) OpWriteElem(v Value, key Value, val Value) (*Value, *Value) {
	// Element writes only work on objects.
	if v.Kind != KindObj || int(v.ID) >= len(vm.Heap.Objs) {
		errVal := vm.TypeErrorVal("Cannot write element of non-object")
		return nil, &errVal
	}

	// An integer key writes straight into an array (growing it unless sealed), a Uint8 byte buffer,
	// or a host items write hook.
	o := &vm.Heap.Objs[v.ID]
	if key.Kind == KindNum && key.Num >= 0 && key.Num <= MaxArrayLen && key.Num == math.Trunc(key.Num) {
		idx := uint32(key.Num)
		switch o.Kind {
		case ObjArray:
			if o.Flags&FlagFrozen != 0 {
				errVal := vm.TypeErrorVal("Cannot assign to frozen array")
				return nil, &errVal
			}
			if int(idx) >= len(o.Items) {
				if o.Flags&(FlagSealed|FlagNonExtensible) != 0 {
					errVal := vm.TypeErrorVal("Cannot add element to non-extensible array")
					return nil, &errVal
				}
				oldLen := len(o.Items)
				newLen := int(idx) + 1
				o.Items = slices.Grow(o.Items, newLen-oldLen)[:newLen]
				for i := oldLen; i < newLen; i++ {
					o.Items[i] = ValueUninit()
				}
				vm.ChargeElements(newLen - oldLen)
			}
			vm.GCShadeValue(val)
			o.Items[idx] = val
			return nil, nil
		case ObjBytes:
			if o.Bytes != nil && o.Bytes.Elem == ElemUint8 && uint(idx) < uint(len(o.Bytes.Buf)) {
				var b byte
				if val.Kind == KindNum {
					b = byte(int64(val.Num))
				}
				o.Bytes.Buf[idx] = b
				return nil, nil
			}
			return nil, nil
		case ObjHostItems:
			if vm.IsCallable(o.HostHooks[1]) {
				_, errVal := vm.Call(o.HostHooks[1], v, []Value{vm.StringOfStr(strconv.FormatUint(uint64(idx), 10)), val, ValueBool(true)})
				if errVal != nil {
					return nil, errVal
				}
				return nil, nil
			}
		}
	}

	// Any other key is converted to text and written as a named property.
	atom := vm.Atoms.Intern(FormatValReadonly(vm, key))
	return vm.OpWrite(v, atom, val)
}

// RejectCircular rejects creating a direct reference cycle from container id to val.
func (vm *VM) RejectCircular(id ObjID, val Value, context string) *Value {
	if val.Kind != KindObj {
		return nil
	}
	if ObjID(val.ID) == id {
		errVal := vm.TypeErrorVal("Circular reference in " + context)
		return &errVal
	}
	return nil
}

// OwnKeys returns the own enumerable string keys of obj in JS property order.
func (vm *VM) OwnKeys(id ObjID) []Atom {
	// Stale or freed ids have no keys.
	if int(id) >= len(vm.Heap.Objs) {
		return nil
	}
	o := &vm.Heap.Objs[id]
	if o.Freed {
		return nil
	}

	// Array indexes that hold a value come first, followed by the enumerable named properties.
	var keys []Atom
	if o.Kind == ObjArray {
		for i, item := range o.Items {
			if item.Kind != KindUninit {
				keys = append(keys, vm.Atoms.Intern(strconv.Itoa(i)))
			}
		}
	}
	for _, p := range o.Props {
		if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
			continue
		}
		keys = append(keys, p.Key)
	}
	return keys
}

// Call invokes a callable Value synchronously.
func (vm *VM) Call(fn Value, this Value, args []Value) (Value, *Value) {
	// A fatal VM fails the call, and the step budget turns an overrun into a fatal timeout.
	if vm.Fatal != nil {
		u := ValueUndef()
		return ValueUndef(), &u
	}
	vm.Host.Steps++
	if vm.Limits.MaxSteps != nil && vm.Host.Steps > *vm.Limits.MaxSteps {
		vm.Fatal = &Diagnostic{Kind: DiagnosticTimeout, Message: "Step limit exceeded."}
		u := ValueUndef()
		return ValueUndef(), &u
	}

	// Dispatch on the callee kind. A closure runs its prototype's entry, and a native runs its direct
	// function or the host function table entry.
	if !vm.IsCallable(fn) {
		errVal := vm.TypeErrorVal("Value is not a function")
		return ValueUndef(), &errVal
	}
	o := &vm.Heap.Objs[fn.ID]
	switch o.Kind {
	case ObjClosure:
		if o.Closure != nil && o.Closure.Proto != nil && o.Closure.Proto.Entry != nil {
			return o.Closure.Proto.Entry(vm, this, args)
		}
		return ValueUndef(), nil
	case ObjNative:
		if o.Native != nil {
			if o.Native.Direct != nil {
				return o.Native.Direct(vm, this, args)
			}
			if o.Native.FnIndex >= 0 && o.Native.FnIndex < len(vm.Host.Functions) {
				entry := vm.Host.Functions[o.Native.FnIndex]
				switch entry.Kind {
				case CalleeDirect:
					return CallDirect(vm, entry.Direct, this, args, entry.Label)
				case CalleeLocal:
					return CallLocal(vm, entry.LiveID, entry.Slot, entry.Generation, this, args, entry.Label)
				}
			}
		}
		return ValueUndef(), nil
	default:
		return ValueUndef(), nil
	}
}

// LoadModule registers a compiled module's entry prototype and returns its index.
func (vm *VM) LoadModule(m *CompiledModule) (int, *Value) {
	// A nil module is a TypeError.
	if m == nil {
		errVal := vm.TypeErrorVal("nil module")
		return 0, &errVal
	}

	// Keep the module alive for memory accounting and register a prototype whose entry runs the module.
	vm.LoadedModules = append(vm.LoadedModules, m)
	idx := len(vm.Protos)
	vm.Protos = append(vm.Protos, &FuncProto{
		Name: vm.Atoms.Intern(m.Name),
		Entry: func(vm *VM, _ Value, _ []Value) (Value, *Value) {
			if m.Entry != nil {
				return m.Entry(vm)
			}
			return ValueUndef(), nil
		},
	})
	return idx, nil
}

// EnterHeapLimit installs a temporary heap limit for an EnterWith call.
func (vm *VM) EnterHeapLimit(limit *uint64) SavedHeapMeter {
	saved := SavedHeapMeter{Prev: vm.HeapMeter}
	if limit != nil {
		charged := uint64(0)
		if vm.HeapMeter != nil {
			charged = vm.HeapMeter.Charged
		}
		vm.HeapMeter = &HeapMeter{Limit: *limit, Charged: charged}
	} else {
		vm.HeapMeter = nil
	}
	return saved
}

// RestoreHeapLimit restores the previous heap meter after EnterWith.
func (vm *VM) RestoreHeapLimit(saved SavedHeapMeter) {
	vm.HeapMeter = saved.Prev
}

// DrainJobs runs all queued microtask/job callbacks until none remain or a fatal error occurs.
func (vm *VM) DrainJobs() {
	for len(vm.PendingJobs) > 0 && vm.Fatal == nil {
		job := vm.PendingJobs[0]
		vm.PendingJobs = vm.PendingJobs[1:]
		job(vm)
	}
}

// MeasureHeapBytes estimates live reachable heap bytes in the max_heap_bytes model.
func (vm *VM) MeasureHeapBytes() uint64 {
	var total uint64
	for i := range vm.Heap.Objs {
		o := &vm.Heap.Objs[i]
		if o.Freed {
			continue
		}
		total += objHeaderBytes + uint64(len(o.Props)*propSlotBytes) + uint64(len(o.Items)*elemSlotBytes)
		if o.Bytes != nil {
			total += uint64(len(o.Bytes.Buf))
		}
	}
	return total
}

// AllocatedBytes computes approximate heap and VM-table bytes for this VM.
func (vm *VM) AllocatedBytes() AllocatedBytes {
	seen := make(map[uintptr]struct{})
	return vm.AllocatedBytesDedup(seen)
}

// AllocatedBytesDedup computes approximate bytes, deduplicating shared structures via seenShared.
func (vm *VM) AllocatedBytesDedup(seenShared map[uintptr]struct{}) AllocatedBytes {
	// Measure the heap, then the atom, global, live root, and object id tables.
	heapBytes := int(vm.MeasureHeapBytes())
	tableBytes := len(vm.Atoms.Bufs)*atomBufEntryBytes + len(vm.GlobalMap)*globalMapEntryBytes + len(vm.Globals)*globalSlotBytes
	if vm.Live != nil {
		tableBytes += vm.Live.TableBytes()
	}
	if vm.ObjectIDs != nil {
		tableBytes += vm.ObjectIDs.TableBytes()
	}

	// Deduplicate loaded module memory across sessions sharing the same compiled modules.
	sharedBytes := 0
	for _, m := range vm.LoadedModules {
		if m == nil {
			continue
		}
		ptr := uintptr(unsafe.Pointer(m))
		if _, dup := seenShared[ptr]; !dup {
			seenShared[ptr] = struct{}{}
			sharedBytes += int(unsafe.Sizeof(*m)) + len(m.Name) + len(m.Source)
		}
	}

	// Add the live store, if any, and total the four parts.
	liveStoreBytes := 0
	if vm.Live != nil {
		liveStoreBytes = liveStoreBytesFor(vm.Live.liveID)
	}
	return AllocatedBytes{
		HeapBytes:      heapBytes,
		TableBytes:     tableBytes,
		SharedBytes:    sharedBytes,
		LiveStoreBytes: liveStoreBytes,
		TotalBytes:     heapBytes + tableBytes + sharedBytes + liveStoreBytes,
	}
}

// TakeLogs drains and returns buffered console logs.
func (vm *VM) TakeLogs() []string {
	logs := vm.Host.Logs
	vm.Host.Logs = nil
	return logs
}

// HostSpan captures the start timestamp of a host call when wall/CPU accounting is active.
func (vm *VM) HostSpan() *time.Time {
	now := time.Now()
	return &now
}

// EndHostSpan ends a host call span.
func (vm *VM) EndHostSpan(_ *time.Time) {}

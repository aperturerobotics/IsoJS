package sessions

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	formatMaxDepth = 16
	formatMaxLen   = 4096
	maxProtoHops   = 64
)

// SessionState stores the value returned by a durable session's top-level evaluation.
type SessionState struct {
	Exports *Value
}

// ThrownError wraps a JavaScript exception value thrown during a HostCtx operation.
type ThrownError struct {
	Val Val
}

// Error implements the error interface; the thrown value is available via Val or ThrownVal.
func (e *ThrownError) Error() string {
	return "javascript exception"
}

// ThrownVal extracts the thrown JavaScript Val from err if it is a *ThrownError.
func ThrownVal(err error) (Val, bool) {
	var te *ThrownError
	if errors.As(err, &te) {
		return te.Val, true
	}
	return Val{}, false
}

// Session is a durable run kept alive to call exported functions across invocations
// and save/restore its state via snapshots.
type Session struct {
	program *Program
}

// StartSession creates a new durable Session by running code under rt and options.
func (rt *Runtime) StartSession(code Code, opts ProgramOptions) (*Session, Outcome) {
	// Initialize the program and promote any startup error to a sticky fatal failure.
	program := NewProgram(rt, code, opts, false)
	vm := program.sessionVM()
	if vm.Fatal != nil {
		return &Session{program: program}, Outcome{
			Err:      vm.Fatal,
			Logs:     vm.TakeLogs(),
			Metadata: cloneMetadata(vm.Host.Metadata),
		}
	}

	// Return the session along with its initial exported outcome.
	exports := ValueUndef()
	if vm.Session != nil && vm.Session.Exports != nil {
		exports = *vm.Session.Exports
	}
	return &Session{program: program}, Outcome{
		Value:    ValueToData(vm, exports),
		Logs:     vm.TakeLogs(),
		Metadata: cloneMetadata(vm.Host.Metadata),
	}
}

// RestoreSession rebuilds a durable Session from a previously captured Snapshot.
func (rt *Runtime) RestoreSession(state *Snapshot) (*Session, error) {
	// Validate snapshot presence and build compatibility before reconstructing VM state.
	if state == nil {
		return nil, &SnapshotError{Message: "snapshot is nil"}
	}
	program := NewProgram(rt, Code{}, ProgramOptions{}, false)
	vm := program.sessionVM()
	if state.buildID != "" && state.buildID != vm.BuildID {
		return nil, &SnapshotError{Message: fmt.Sprintf("build_id mismatch: got %q, want %q", state.buildID, vm.BuildID)}
	}

	// Restore exports, bytecode hash, loaded modules, and globals.
	exp := state.exports
	vm.Session.Exports = &exp
	vm.BytecodeHash = state.bytecodeHash
	vm.LoadedModules = append([]*CompiledModule(nil), state.modules...)
	for k, v := range state.globals {
		atom := vm.Atoms.Intern(k)
		vm.GlobalMap[atom] = v
	}
	return &Session{program: program}, nil
}

// Call invokes the exported function named name with args and the exports object as this.
func (s *Session) Call(name string, args []Data) Outcome {
	return s.program.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return callSessionExport(vm, name, args)
	})
}

// EvalCompiled merges a precompiled module into this session and executes it synchronously.
func (s *Session) EvalCompiled(module *CompiledModule) Outcome {
	return s.program.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return evalCompiledInSession(vm, module)
	})
}

// EvalModule compiles source as a named module and executes it in this session.
func (s *Session) EvalModule(source, name string) Outcome {
	return s.program.evalModule(source, name)
}

// Save captures the session's current state as a Snapshot for later restoration.
func (s *Session) Save() (*Snapshot, error) {
	vm := s.program.sessionVM()
	if vm == nil {
		return nil, &SuspendError{Refusal: RefusalSessionFailed, Message: "session has no active VM"}
	}
	return Capture(vm, vm.BuildID, vm.BytecodeHash)
}

// IsFatal reports whether the session has terminated with a fatal error.
func (s *Session) IsFatal() bool {
	vm := s.program.sessionVM()
	return vm == nil || vm.Fatal != nil
}

// AllocatedBytes returns a breakdown of approximate heap and VM-table bytes for this session.
func (s *Session) AllocatedBytes() AllocatedBytes {
	seen := make(map[uintptr]struct{})
	return s.AllocatedBytesDedup(seen)
}

// AllocatedBytesDedup returns approximate bytes, deduplicating shared structures against seenShared.
func (s *Session) AllocatedBytesDedup(seenShared map[uintptr]struct{}) AllocatedBytes {
	vm := s.program.sessionVM()
	if vm == nil {
		return AllocatedBytes{}
	}
	return vm.AllocatedBytesDedup(seenShared)
}

func callSessionExport(vm *VM, name string, args []Data) (Value, *Value) {
	// Resolve the exported function (handling getters) on the session's exports object.
	exports := ValueUndef()
	if vm.Session != nil && vm.Session.Exports != nil {
		exports = *vm.Session.Exports
	}
	key := vm.Atoms.Intern(ExternalText(name))
	var read ReadResult
	if exports.Kind == KindObj {
		var errVal *Value
		read, errVal = vm.OpRead(exports, key)
		if errVal != nil {
			return ValueUndef(), errVal
		}
	} else {
		read = ReadResult{Val: ValueUndef()}
	}

	// Evaluate getter if needed, then verify the resolved target is callable.
	target := read.Val
	if read.IsGetter {
		var errVal *Value
		target, errVal = vm.Call(read.Val, exports, nil)
		if errVal != nil {
			return ValueUndef(), errVal
		}
	}
	if !vm.IsCallable(target) {
		errVal := vm.TypeErrorVal(fmt.Sprintf("The session has no function %s.", name))
		return ValueUndef(), &errVal
	}

	// Convert host arguments and invoke the target with exports as receiver.
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = DataToValue(vm, a)
	}
	return vm.Call(target, exports, vals)
}

func evalCompiledInSession(vm *VM, module *CompiledModule) (Value, *Value) {
	// Load the module's entry prototype and execute its closure synchronously.
	idx, errVal := vm.LoadModule(module)
	if errVal != nil {
		return ValueUndef(), errVal
	}
	entry := makeModuleEntry(vm, idx)
	return vm.Call(entry, ValueUndef(), nil)
}

func makeModuleEntry(vm *VM, entryIdx int) Value {
	// Wrap the compiled entry prototype in a closure object with no receiver.
	proto := vm.Protos[entryIdx]
	fp := vm.FunctionProto
	id := vm.Alloc(Obj{
		Proto:   &fp,
		Kind:    ObjClosure,
		Closure: &ClosureData{Proto: proto, This: ValueUndef()},
	})
	return ValueObj(id)
}

// ---------- Direct host functions ----------

// Val represents a VM value scoped to a direct host function or LiveSession.Enter call.
type Val struct {
	v Value
}

// ValOf wraps an internal Value, normalizing uninitialized slots to undefined.
func ValOf(v Value) Val {
	if v.Kind == KindUninit {
		v = ValueUndef()
	}
	return Val{v: v}
}

// Undefined returns the JavaScript undefined value.
func Undefined() Val { return ValOf(ValueUndef()) }

// Null returns the JavaScript null value.
func Null() Val { return ValOf(ValueNull()) }

// Bool returns a JavaScript boolean value.
func Bool(b bool) Val { return ValOf(ValueBool(b)) }

// Num returns a JavaScript number value.
func Num(n float64) Val { return ValOf(ValueNum(n)) }

// IsUndefined reports whether v is JavaScript undefined.
func (v Val) IsUndefined() bool { return v.v.Kind == KindUndef }

// IsNull reports whether v is JavaScript null.
func (v Val) IsNull() bool { return v.v.Kind == KindNull }

// AsBool extracts the boolean value if v is a boolean.
func (v Val) AsBool() (bool, bool) {
	if v.v.Kind == KindBool {
		return v.v.Bool, true
	}
	return false, false
}

// AsFloat64 extracts the float64 value if v is a number.
func (v Val) AsFloat64() (float64, bool) {
	if v.v.Kind == KindNum {
		return v.v.Num, true
	}
	return 0, false
}

// Args holds the receiver and positional arguments passed to a direct or local host function.
type Args struct {
	this Value
	args []Value
}

// NewArgs constructs an Args view over this and args.
func NewArgs(this Value, args []Value) Args {
	return Args{this: this, args: args}
}

// This returns the receiver value for the call.
func (a Args) This() Val { return ValOf(a.this) }

// Len returns the number of positional arguments passed.
func (a Args) Len() int { return len(a.args) }

// IsEmpty reports whether zero positional arguments were passed.
func (a Args) IsEmpty() bool { return len(a.args) == 0 }

// Get returns the argument at index, or Undefined() if out of bounds.
func (a Args) Get(index int) Val {
	if index < 0 || index >= len(a.args) {
		return Undefined()
	}
	return ValOf(a.args[index])
}

// DirectFn is the signature of a zero-copy direct host function.
type DirectFn func(ctx *HostCtx, args Args) (Val, error)

// HostCtx provides direct, zero-copy access to a running VM's values during a host call
// or LiveSession.Enter closure.
type HostCtx struct {
	vm   *VM
	span *time.Time
}

// NewHostCtx constructs a HostCtx bound to vm and an optional host timing span.
func NewHostCtx(vm *VM, span *time.Time) *HostCtx {
	return &HostCtx{vm: vm, span: span}
}

// CallDirect invokes a direct host function with host-span and sync-call accounting.
func CallDirect(vm *VM, f DirectFn, this Value, args []Value, label string) (Value, *Value) {
	// Enter sync tracking if labeled, run f inside HostCtx, and restore host span on exit.
	watched := label != ""
	if watched {
		callID := vm.Host.NextCall()
		vm.Host.EnterSync(callID, label)
	}
	span := vm.HostSpan()
	ctx := NewHostCtx(vm, span)
	res, err := f(ctx, NewArgs(this, args))
	vm.EndHostSpan(ctx.span)
	if watched {
		vm.Host.LeaveSync()
	}

	// Convert returned errors into thrown VM values.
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

func (c *HostCtx) internKey(name string) Atom {
	// Intern the normalized property key and charge the heap meter if a new atom is created.
	text := name
	if HasMark(name) {
		text = ExternalText(name)
	}
	if c.vm.HeapMeter == nil {
		return c.vm.Atoms.Intern(text)
	}

	// Charge heap meter only when a brand-new atom entry is allocated.
	before := len(c.vm.Atoms.Map)
	atom := c.vm.Atoms.Intern(text)
	if len(c.vm.Atoms.Map) > before {
		c.vm.ChargeHeap(uint64(2 * len(text)))
	}
	return atom
}

// TypeOf returns the JavaScript typeof string for v.
func (c *HostCtx) TypeOf(v Val) string {
	return c.vm.TypeOf(v.v)
}

// IsArray reports whether v is a JavaScript Array object.
func (c *HostCtx) IsArray(v Val) bool {
	if v.v.Kind != KindObj || int(v.v.ID) >= len(c.vm.Heap.Objs) {
		return false
	}
	o := &c.vm.Heap.Objs[v.v.ID]
	return !o.Freed && o.Kind == ObjArray
}

// Text returns the UTF-8 string value of v, or ("", false) if v is not a string.
func (c *HostCtx) Text(v Val) (string, bool) {
	// Return raw ASCII text directly or normalize non-ASCII internal text to valid UTF-8.
	if v.v.Kind != KindStr {
		return "", false
	}
	raw := c.vm.Text(StrID(v.v.ID))
	if int(v.v.ID) < len(c.vm.Atoms.Bufs) && c.vm.Atoms.Bufs[v.v.ID].ASCII {
		return raw, true
	}
	return HostText(raw), true
}

// WithStr passes the string value of v to f without extra copies when possible,
// returning false if v is not a string.
func (c *HostCtx) WithStr(v Val, f func(string)) bool {
	s, ok := c.Text(v)
	if !ok {
		return false
	}
	f(s)
	return true
}

// Bytes returns a read-only view of a typed array, ArrayBuffer, or DataView's bytes.
func (c *HostCtx) Bytes(v Val) ([]byte, bool) {
	if v.v.Kind != KindObj || int(v.v.ID) >= len(c.vm.Heap.Objs) {
		return nil, false
	}
	o := &c.vm.Heap.Objs[v.v.ID]
	if o.Freed || o.Kind != ObjBytes || o.Bytes == nil {
		return nil, false
	}
	return o.Bytes.Buf, true
}

// BytesMut returns a mutable slice backed by a typed array, ArrayBuffer, or DataView.
func (c *HostCtx) BytesMut(v Val) ([]byte, bool) {
	return c.Bytes(v)
}

// String creates a JavaScript string value from s.
func (c *HostCtx) String(s string) Val {
	if HasMark(s) {
		return ValOf(c.vm.StringOfStr(ExternalText(s)))
	}
	return ValOf(c.vm.StringOfStr(s))
}

// Object allocates a new empty ordinary JavaScript object.
func (c *HostCtx) Object() Val {
	return ValOf(ValueObj(c.vm.NewObject()))
}

// HostItems creates a host-backed collection object with custom get/set hooks.
func (c *HostCtx) HostItems(proto, get, set Val) (Val, error) {
	return c.HostItemsWithDelete(proto, get, set, Undefined())
}

// HostItemsWithDelete creates a host-backed collection object with custom get, set, and delete hooks.
func (c *HostCtx) HostItemsWithDelete(proto, get, set, del Val) (Val, error) {
	// Validate prototype and hook callability before allocating the HostItems object.
	var protoPtr *ObjID
	switch proto.v.Kind {
	case KindObj:
		id := ObjID(proto.v.ID)
		protoPtr = &id
	case KindNull:
		protoPtr = nil
	default:
		return Val{}, &ThrownError{Val: c.Error("host_items: the prototype must be an object or null")}
	}
	if !c.vm.IsCallable(get.v) {
		return Val{}, &ThrownError{Val: c.Error("host_items: get must be a function")}
	}

	// Normalize optional set and delete hooks (undefined/null mean absent).
	setVal := ValueUndef()
	if !set.IsUndefined() && !set.IsNull() {
		if !c.vm.IsCallable(set.v) {
			return Val{}, &ThrownError{Val: c.TypeError("host_items: set must be a function")}
		}
		setVal = set.v
	}
	delVal := ValueUndef()
	if !del.IsUndefined() && !del.IsNull() {
		if !c.vm.IsCallable(del.v) {
			return Val{}, &ThrownError{Val: c.TypeError("host_items: delete must be a function")}
		}
		delVal = del.v
	}

	// Shade referenced values for incremental GC and allocate the object.
	if c.vm.Heap.Marking {
		if protoPtr != nil {
			c.vm.GCShadeValue(ValueObj(*protoPtr))
		}
		c.vm.GCShadeValue(get.v)
		c.vm.GCShadeValue(setVal)
		c.vm.GCShadeValue(delVal)
	}
	id := c.vm.Alloc(Obj{
		Proto:     protoPtr,
		Kind:      ObjHostItems,
		HostHooks: [3]Value{get.v, setVal, delVal},
	})
	return ValOf(ValueObj(id)), nil
}

// Array creates a new JavaScript Array containing items.
func (c *HostCtx) Array(items []Val) Val {
	raw := make([]Value, len(items))
	for i, item := range items {
		raw[i] = item.v
	}
	return ValOf(c.vm.NewArray(raw))
}

// Get reads o[name], invoking any getter on the property.
func (c *HostCtx) Get(o Val, name string) (Val, error) {
	key := c.internKey(name)
	read, errVal := c.vm.OpRead(o.v, key)
	if errVal != nil {
		return Val{}, &ThrownError{Val: ValOf(*errVal)}
	}
	return c.finishRead(o, read)
}

// Set writes o[name] = v, invoking any setter and enforcing extensibility/writability.
func (c *HostCtx) Set(o Val, name string, v Val) error {
	// Write the property, charge heap meter for newly added properties, and invoke any setter.
	key := c.internKey(name)
	beforeLen := -1
	if o.v.Kind == KindObj && c.vm.HeapMeter != nil && int(o.v.ID) < len(c.vm.Heap.Objs) {
		beforeLen = len(c.vm.Heap.Objs[o.v.ID].Props)
	}
	setter, errVal := c.vm.OpWrite(o.v, key, v.v)
	if errVal != nil {
		return &ThrownError{Val: ValOf(*errVal)}
	}
	if beforeLen >= 0 {
		c.vm.ChargeProps(ObjID(o.v.ID), beforeLen)
	}
	return c.finishWrite(o, setter, v)
}

// GetIndex reads o[index], invoking any getter.
func (c *HostCtx) GetIndex(o Val, index uint32) (Val, error) {
	key := ValueNum(float64(index))
	read, errVal := c.vm.OpReadElem(o.v, key)
	if errVal != nil {
		return Val{}, &ThrownError{Val: ValOf(*errVal)}
	}
	return c.finishRead(o, read)
}

// SetIndex writes o[index] = v, invoking any setter.
func (c *HostCtx) SetIndex(o Val, index uint32, v Val) error {
	key := ValueNum(float64(index))
	setter, errVal := c.vm.OpWriteElem(o.v, key, v.v)
	if errVal != nil {
		return &ThrownError{Val: ValOf(*errVal)}
	}
	return c.finishWrite(o, setter, v)
}

// ArrayPush appends val to JS array arr in O(1) on the fast path, enforcing frozen/sealed/
// non-extensible, circularity, and max-length checks.
func (c *HostCtx) ArrayPush(arr, val Val) (bool, error) {
	// Reject fatal VMs, non-arrays, and doomed slots early.
	if c.vm.Fatal != nil {
		return false, &ThrownError{Val: Undefined()}
	}
	if arr.v.Kind != KindObj || int(arr.v.ID) >= len(c.vm.Heap.Objs) {
		return false, nil
	}
	if c.vm.GCIsDoomed(arr.v) || c.vm.GCIsDoomed(val.v) {
		return false, nil
	}
	id := ObjID(arr.v.ID)
	o := &c.vm.Heap.Objs[id]
	if o.Kind != ObjArray {
		return false, nil
	}

	// Enforce frozen/sealed/non-extensible and circularity/length limits.
	if o.Flags&(FlagFrozen|FlagSealed|FlagNonExtensible) != 0 {
		return false, &ThrownError{Val: ValOf(c.vm.TypeErrorVal("Cannot add property to non-extensible array"))}
	}
	if val.v.Kind == KindObj {
		if errVal := c.vm.RejectCircular(id, val.v, "Array.push result"); errVal != nil {
			return false, &ThrownError{Val: ValOf(*errVal)}
		}
	}
	if len(o.Items) >= MaxArrayLen {
		return false, &ThrownError{Val: ValOf(c.vm.RangeErrorVal("Invalid array length."))}
	}

	// Account for element growth, shade for incremental GC, and append.
	c.vm.ChargeElements(1)
	c.vm.GCShadeValue(val.v)
	o.Items = append(o.Items, val.v)
	return true, nil
}

func (c *HostCtx) finishRead(o Val, read ReadResult) (Val, error) {
	if read.IsGetter {
		return c.Call(ValOf(read.Val), o, nil)
	}
	return ValOf(read.Val), nil
}

func (c *HostCtx) finishWrite(o Val, setter *Value, v Val) error {
	if setter != nil {
		_, err := c.Call(ValOf(*setter), o, []Val{v})
		return err
	}
	return nil
}

// Keys returns the own enumerable string keys of o in JavaScript key order.
func (c *HostCtx) Keys(o Val) []Val {
	if o.v.Kind != KindObj {
		return nil
	}
	atoms := c.vm.OwnKeys(ObjID(o.v.ID))
	out := make([]Val, len(atoms))
	for i, a := range atoms {
		out[i] = ValOf(c.vm.AtomVal(a))
	}
	return out
}

// Call invokes a program function synchronously, accounting execution time to the program.
func (c *HostCtx) Call(f, this Val, args []Val) (Val, error) {
	// Stop immediately on a fatal VM, and unpack up to 8 arguments on the stack.
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined()}
	}
	var stackArgs [8]Value
	var rawArgs []Value
	if len(args) <= len(stackArgs) {
		for i, a := range args {
			stackArgs[i] = a.v
		}
		rawArgs = stackArgs[:len(args)]
	} else {
		rawArgs = make([]Value, len(args))
		for i, a := range args {
			rawArgs[i] = a.v
		}
	}

	// End host span during JS execution and resume it afterwards.
	c.vm.EndHostSpan(c.span)
	c.span = nil
	res, errVal := c.vm.Call(f.v, this.v, rawArgs)
	c.span = c.vm.HostSpan()
	if errVal != nil {
		return Val{}, &ThrownError{Val: ValOf(*errVal)}
	}
	return ValOf(res), nil
}

// EvalCompiled merges a precompiled module into this live VM and executes it synchronously.
func (c *HostCtx) EvalCompiled(module *CompiledModule) (Val, error) {
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined()}
	}
	idx, errVal := c.vm.LoadModule(module)
	if errVal != nil {
		return Val{}, &ThrownError{Val: ValOf(*errVal)}
	}
	entry := makeModuleEntry(c.vm, idx)
	return c.Call(ValOf(entry), Undefined(), nil)
}

// EvalModule compiles source as a named module and executes it synchronously in this VM.
func (c *HostCtx) EvalModule(source, name string) (Val, error) {
	// Refuse evaluation on fatal VMs, compile with source limit, and convert compile errors to JS Errors.
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined()}
	}
	compiled, diag := defaultCompileModule(source, name, c.vm.Limits.SourceLimit())
	if diag != nil {
		msg := strings.TrimPrefix(diag.Message, "SyntaxError: ")
		var errVal Value
		if diag.Kind == DiagnosticParseError {
			errVal = c.vm.SyntaxErrorVal(msg)
		} else {
			errVal = c.vm.MakeError(c.vm.ErrorProto, msg)
		}
		return Val{}, &ThrownError{Val: ValOf(errVal)}
	}
	return c.EvalCompiled(compiled)
}

// IsFrozen reports whether v is a live heap object frozen via Freeze / Object.freeze.
func (c *HostCtx) IsFrozen(v Val) bool {
	if v.v.Kind != KindObj || int(v.v.ID) >= len(c.vm.Heap.Objs) {
		return false
	}
	if c.vm.GCIsDoomed(v.v) {
		return false
	}
	return c.vm.Heap.Objs[v.v.ID].Flags&FlagFrozen != 0
}

// Freeze freezes a freezable heap object in place, returning false for primitives,
// doomed slots, namespaces, non-empty typed arrays, or fatal VMs.
func (c *HostCtx) Freeze(v Val) bool {
	// Reject non-freezable targets before setting FROZEN | SEALED | NON_EXTENSIBLE.
	if c.vm.Fatal != nil || v.v.Kind != KindObj || int(v.v.ID) >= len(c.vm.Heap.Objs) {
		return false
	}
	id := ObjID(v.v.ID)
	if c.vm.GCIsDoomed(v.v) || c.vm.IsNamespace(id) {
		return false
	}
	o := &c.vm.Heap.Objs[id]
	if o.Kind == ObjBytes && o.Bytes != nil && o.Bytes.Elem.HasElements() && o.Bytes.Len > 0 {
		return false
	}

	// Mark the object frozen and strip writable/configurable bits from own properties.
	o.Flags |= FlagFrozen | FlagSealed | FlagNonExtensible
	for i := range o.Props {
		o.Props[i].Flags &^= PropWritable | PropConfigurable
	}
	return true
}

// ObjectID returns a unique, ABA-safe numeric identity for a live heap object within this VM.
func (c *HostCtx) ObjectID(v Val) (uint64, bool) {
	if v.v.Kind != KindObj {
		return 0, false
	}
	return c.vm.ObjectID(ObjID(v.v.ID))
}

// NewBytes allocates a new Uint8Array populated directly from bytes without entering JS.
func (c *HostCtx) NewBytes(bytes []byte) Val {
	// Ensure lazy bytes builtins are marked loaded and allocate a copied Uint8Array.
	c.vm.LazyLoaded |= LazyBytes
	cp := make([]byte, len(bytes))
	copy(cp, bytes)
	p := c.vm.ObjectProto
	id := c.vm.Alloc(Obj{
		Proto: &p,
		Kind:  ObjBytes,
		Bytes: &BytesData{Elem: ElemUint8, Len: len(cp), Buf: cp},
	})
	if c.vm.HeapMeter != nil && len(cp) > 0 {
		c.vm.ChargeHeap(uint64(len(cp)))
	}
	return ValOf(ValueObj(id))
}

// GetGlobal reads global name from the VM's global table, lazily initializing builtins or
// host globals without clobbering existing custom globals.
func (c *HostCtx) GetGlobal(name string) (Val, error) {
	// Reject fatal VMs and lazily resolve builtin or host global factories if needed.
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined()}
	}
	key := c.internKey(name)
	if !HasMark(name) {
		if _, exists := c.vm.GlobalMap[key]; !exists {
			if initFn, ok := c.vm.BuiltinGlobals[name]; ok {
				c.vm.GlobalMap[key] = initFn(c.vm)
			}
		}
		_, mapped := c.vm.GlobalMap[key]
		_, resolved := c.vm.ResolvedGlobals[key]
		if initFn, hasHost := c.vm.HostGlobals[name]; hasHost && (!mapped || !resolved) {
			c.vm.GlobalMap[key] = initFn(c.vm)
			c.vm.ResolvedGlobals[key] = struct{}{}
		}
	}

	// Return the mapped value or undefined if absent.
	if val, ok := c.vm.GlobalMap[key]; ok {
		return ValOf(val), nil
	}
	return Undefined(), nil
}

// SetGlobal sets global name to v in the VM's global table and updates compiled global slots.
func (c *HostCtx) SetGlobal(name string, v Val) error {
	// Reject fatal VMs and silently ignore doomed values to prevent dangling globals.
	if c.vm.Fatal != nil {
		return &ThrownError{Val: Undefined()}
	}
	if c.vm.GCIsDoomed(v.v) {
		return nil
	}

	// Update global map, mark resolved, and propagate into compiled global slots.
	key := c.internKey(name)
	c.vm.GCShadeValue(v.v)
	c.vm.GlobalMap[key] = v.v
	c.vm.ResolvedGlobals[key] = struct{}{}
	for i, gname := range c.vm.GlobalNames {
		if gname == key && i < len(c.vm.Globals) {
			c.vm.Globals[i] = v.v
		}
	}
	return nil
}

// ForEachOwn walks the own enumerable string properties of o in JS key order,
// invoking getters where present and passing (key, val) to f.
func (c *HostCtx) ForEachOwn(o Val, f func(key string, val Val) error) error {
	if o.v.Kind != KindObj || int(o.v.ID) >= len(c.vm.Heap.Objs) {
		return nil
	}
	id := ObjID(o.v.ID)
	obj := &c.vm.Heap.Objs[id]
	if obj.Freed {
		return nil
	}

	// Fast path for plain objects without accessors or array-index keys.
	fast := obj.Kind == ObjOrdinary || obj.Kind == ObjError
	if fast {
		for _, p := range obj.Props {
			if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
				continue
			}
			_, isIdx := c.vm.Atoms.Index(p.Key)
			if p.Flags&(PropAccessor|PropPendingStack) != 0 || isIdx {
				fast = false
				break
			}
		}
	}
	if fast {
		for _, p := range obj.Props {
			if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
				continue
			}
			if err := f(HostText(c.vm.Atoms.Text(p.Key)), ValOf(p.Val)); err != nil {
				return err
			}
		}
		return nil
	}

	// Slow path for arrays, namespaces, integer keys, or accessor properties.
	isNs := c.vm.IsNamespace(id)
	keys := c.vm.OwnKeys(id)
	for _, key := range keys {
		if !isNs {
			p := c.vm.Heap.Objs[id].PropFind(key)
			if p != nil && p.Flags&PropEnumerable == 0 {
				continue
			}
		}
		read, errVal := c.vm.OpRead(o.v, key)
		if errVal != nil {
			return &ThrownError{Val: ValOf(*errVal)}
		}
		val, err := c.finishRead(o, read)
		if err != nil {
			return err
		}
		if err := f(HostText(c.vm.Atoms.Text(key)), val); err != nil {
			return err
		}
	}
	return nil
}

// IsFatal reports whether the underlying VM has terminated with a fatal error.
func (c *HostCtx) IsFatal() bool {
	return c.vm.Fatal != nil
}

// FormatVal formats v into a human-readable string without invoking JS or mutating the VM.
func (c *HostCtx) FormatVal(v Val) string {
	return FormatValReadonly(c.vm, v.v)
}

// Error creates a new JavaScript Error object with message.
func (c *HostCtx) Error(message string) Val {
	return ValOf(c.vm.MakeError(c.vm.ErrorProto, ExternalText(message)))
}

// TypeError creates a new JavaScript TypeError object with message.
func (c *HostCtx) TypeError(message string) Val {
	return ValOf(c.vm.TypeErrorVal(ExternalText(message)))
}

// ---------- Readonly value formatting ----------

// FormatValReadonly safely formats v without executing JS or mutating VM state.
func FormatValReadonly(vm *VM, v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "null"
	case KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case KindNum:
		return NumToString(v.Num)
	case KindStr:
		var out strings.Builder
		pushBounded(&out, HostText(vm.Text(StrID(v.ID))), formatMaxLen)
		return out.String()
	case KindSym:
		return vm.Atoms.Text(Atom(v.ID))
	case KindBig:
		var out strings.Builder
		pushBounded(&out, vm.BigText(BigID(v.ID)), formatMaxLen)
		if out.Len() < formatMaxLen {
			out.WriteByte('n')
		}
		return out.String()
	case KindObj:
		var out strings.Builder
		seen := make([]ObjID, 0, 8)
		formatReadonlyInner(vm, v, &out, &seen, 0, formatMaxLen)
		return out.String()
	default:
		return "undefined"
	}
}

// pushBounded appends s to out up to maxLen bytes on a valid UTF-8 rune boundary, adding "..." if truncated.
func pushBounded(out *strings.Builder, s string, maxLen int) {
	// Skip when already at capacity, or copy whole string when it fits.
	if out.Len() >= maxLen {
		return
	}
	avail := maxLen - out.Len()
	if len(s) <= avail {
		out.WriteString(s)
		return
	}

	// Back up to a valid UTF-8 rune boundary before appending the ellipsis.
	cut := avail
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	out.WriteString(s[:cut])
	out.WriteString("...")
}

func formatReadonlyInner(vm *VM, v Value, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	if out.Len() >= maxLen {
		return
	}
	switch v.Kind {
	case KindUndef, KindUninit:
		out.WriteString("undefined")
	case KindNull:
		out.WriteString("null")
	case KindBool:
		if v.Bool {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case KindNum:
		out.WriteString(NumToString(v.Num))
	case KindStr:
		formatQuotedString(HostText(vm.Text(StrID(v.ID))), out, maxLen)
	case KindSym:
		pushBounded(out, vm.Atoms.Text(Atom(v.ID)), maxLen)
	case KindBig:
		pushBounded(out, vm.BigText(BigID(v.ID)), maxLen)
		if out.Len() < maxLen {
			out.WriteByte('n')
		}
	case KindObj:
		formatReadonlyObj(vm, ObjID(v.ID), out, seen, depth, maxLen)
	}
}

func formatQuotedString(text string, out *strings.Builder, maxLen int) {
	// Quote and escape control characters while respecting maxLen.
	out.WriteByte('"')
	for _, ch := range text {
		switch ch {
		case '"':
			out.WriteString("\\\"")
		case '\\':
			out.WriteString("\\\\")
		case '\n':
			out.WriteString("\\n")
		case '\r':
			out.WriteString("\\r")
		case '\t':
			out.WriteString("\\t")
		default:
			out.WriteRune(ch)
		}
		if out.Len() >= maxLen {
			out.WriteString("...\"")
			return
		}
	}
	out.WriteByte('"')
}

func formatReadonlyObj(vm *VM, id ObjID, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Guard against excessive nesting, out-of-bounds slots, and circular references.
	if depth >= formatMaxDepth {
		out.WriteString("...")
		return
	}
	if int(id) >= len(vm.Heap.Objs) {
		out.WriteString("[Object]")
		return
	}
	for _, s := range *seen {
		if s == id {
			out.WriteString("[Circular]")
			return
		}
	}
	*seen = append(*seen, id)
	defer func() { *seen = (*seen)[:len(*seen)-1] }()

	// Dispatch formatting by heap object kind.
	obj := &vm.Heap.Objs[id]
	switch obj.Kind {
	case ObjError:
		formatErrorObj(vm, id, out, seen, depth, maxLen)
	case ObjArray:
		formatArrayObj(vm, obj, out, seen, depth, maxLen)
	case ObjClosure:
		name := ""
		if obj.Closure != nil && obj.Closure.Proto != nil {
			name = HostText(vm.Atoms.Text(obj.Closure.Proto.Name))
		}
		formatFunctionName(name, out, maxLen)
	case ObjNative:
		name := ""
		if obj.Native != nil {
			name = HostText(vm.Atoms.Text(obj.Native.Name))
		}
		formatFunctionName(name, out, maxLen)
	case ObjBound:
		out.WriteString("[Function (bound)]")
	case ObjPromise:
		out.WriteString("[Promise]")
	case ObjBytes:
		if obj.Bytes != nil {
			out.WriteString(obj.Bytes.Elem.Name())
			out.WriteByte('(')
			out.WriteString(strconv.Itoa(obj.Bytes.Len))
			out.WriteByte(')')
		} else {
			out.WriteString("[Object]")
		}
	case ObjDate:
		if math.IsNaN(obj.DateMs) {
			out.WriteString("Invalid Date")
		} else {
			out.WriteString("Date(")
			out.WriteString(NumToString(obj.DateMs))
			out.WriteByte(')')
		}
	case ObjRegExp:
		if obj.RegExp != nil {
			out.WriteByte('/')
			pushBounded(out, HostText(obj.RegExp.Source), maxLen)
			if out.Len() < maxLen {
				out.WriteByte('/')
				pushBounded(out, HostText(obj.RegExp.Flags), maxLen)
			}
		}
	case ObjMap:
		out.WriteString("Map(")
		out.WriteString(strconv.Itoa(obj.MapLive))
		out.WriteByte(')')
	case ObjSet:
		out.WriteString("Set(")
		out.WriteString(strconv.Itoa(obj.MapLive))
		out.WriteByte(')')
	case ObjWeakMap:
		out.WriteString("WeakMap { <items unknown> }")
	case ObjWeakSet:
		out.WriteString("WeakSet { <items unknown> }")
	case ObjOrdinary, ObjHostItems, ObjArguments:
		formatOrdinaryObj(vm, obj, out, seen, depth, maxLen)
	default:
		out.WriteString("[Object]")
	}
}

func formatFunctionName(name string, out *strings.Builder, maxLen int) {
	if name == "" {
		out.WriteString("[Function (anonymous)]")
		return
	}
	out.WriteString("[Function: ")
	pushBounded(out, name, maxLen)
	out.WriteByte(']')
}

func formatErrorObj(vm *VM, id ObjID, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Read name and message without invoking getters, defaulting name to "Error".
	budget := maxLen - out.Len()
	if budget < 0 {
		budget = 0
	}
	name, ok := peekStrProp(vm, id, vm.Names.Name, seen, depth+1, budget)
	if !ok {
		name = "Error"
	}
	msgBudget := budget - len(name)
	if msgBudget < 0 {
		msgBudget = 0
	}
	msg, _ := peekStrProp(vm, id, vm.Names.Message, seen, depth+1, msgBudget)

	// Format as "name: message" (or whichever component is non-empty).
	if msg == "" {
		pushBounded(out, name, maxLen)
	} else if name == "" {
		pushBounded(out, msg, maxLen)
	} else {
		pushBounded(out, name, maxLen)
		if out.Len() < maxLen {
			out.WriteString(": ")
			pushBounded(out, msg, maxLen)
		}
	}
}

func formatArrayObj(vm *VM, obj *Obj, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Format array elements separated by ", ", indicating holes and sparse tails.
	out.WriteByte('[')
	for i, item := range obj.Items {
		if i > 0 {
			out.WriteString(", ")
		}
		if out.Len() >= maxLen {
			out.WriteString("...")
			break
		}
		if item.Kind != KindUninit {
			formatReadonlyInner(vm, item, out, seen, depth+1, maxLen)
		}
	}

	// Append trailing ellipsis for sparse arrays.
	if obj.Flags&FlagSparse != 0 {
		if len(obj.Items) > 0 {
			out.WriteString(", ")
		}
		out.WriteString("...")
	}
	out.WriteByte(']')
}

func formatOrdinaryObj(vm *VM, obj *Obj, out *strings.Builder, seen *[]ObjID, depth int, maxLen int) {
	// Format own enumerable string properties, showing [Getter] for accessors.
	out.WriteByte('{')
	first := true
	for _, p := range obj.Props {
		if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
			continue
		}
		if out.Len() >= maxLen {
			out.WriteString(", ...")
			break
		}
		if first {
			out.WriteByte(' ')
			first = false
		} else {
			out.WriteString(", ")
		}
		pushBounded(out, HostText(vm.Atoms.Text(p.Key)), maxLen)
		if out.Len() >= maxLen {
			break
		}
		out.WriteString(": ")
		if p.Flags&PropAccessor != 0 {
			out.WriteString("[Getter]")
		} else {
			formatReadonlyInner(vm, p.Val, out, seen, depth+1, maxLen)
		}
	}

	// Close the object literal with a trailing space if any properties were emitted.
	if !first {
		out.WriteByte(' ')
	}
	out.WriteByte('}')
}

// peekStrProp walks id's prototype chain up to maxProtoHops without invoking getters.
func peekStrProp(vm *VM, id ObjID, key Atom, seen *[]ObjID, depth int, maxLen int) (string, bool) {
	cur := &id
	for hops := 0; cur != nil && hops < maxProtoHops; hops++ {
		if int(*cur) >= len(vm.Heap.Objs) {
			return "", false
		}
		obj := &vm.Heap.Objs[*cur]
		if p := obj.PropFind(key); p != nil {
			if p.Flags&PropAccessor != 0 {
				return "", false
			}
			switch p.Val.Kind {
			case KindStr:
				var buf strings.Builder
				pushBounded(&buf, HostText(vm.Text(StrID(p.Val.ID))), maxLen)
				return buf.String(), true
			case KindUndef, KindUninit:
				return "", false
			default:
				var buf strings.Builder
				formatReadonlyInner(vm, p.Val, &buf, seen, depth, maxLen)
				return buf.String(), true
			}
		}
		cur = obj.Proto
	}
	return "", false
}

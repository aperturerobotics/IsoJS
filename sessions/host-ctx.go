package sessions

import (
	"strings"
	"time"
)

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
	// Anything but an object has no keys. Otherwise take the VM's own key atoms
	// and convert each to a string value.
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
	// Refuse on a fatal VM, load the module into the VM (a load failure is thrown
	// as the error), then call its entry function with no arguments.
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
	// Non-objects, out of range ids, and freed objects have no properties to walk.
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

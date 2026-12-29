package sessions

import (
	"strconv"

	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// DirectFn is the signature of a direct host function operating on a HostCtx.
type DirectFn func(ctx *HostCtx, args Args) (Val, error)

// HostCtx provides direct access to a running engine.Session and its vm.Vm
// during a host function call or LiveSession.Enter closure.
type HostCtx struct {
	// sess is the backing engine session.
	sess *engine.Session
	// vm is the underlying virtual machine.
	vm *vm.Vm
	// roots is the optional LiveRoots table for pinning values across turns.
	roots *LiveRoots
}

// NewHostCtx constructs a HostCtx bound to sess and an optional roots table.
func NewHostCtx(sess *engine.Session, roots *LiveRoots) *HostCtx {
	var v *vm.Vm
	if sess != nil {
		v = sess.VM()
	}
	return &HostCtx{sess: sess, vm: v, roots: roots}
}

// VM returns the underlying *vm.Vm.
func (c *HostCtx) VM() *vm.Vm { return c.vm }

// TypeOf returns the JavaScript typeof string for v.
func (c *HostCtx) TypeOf(v Val) string { return c.vm.TypeOf(v.v) }

// IsArray reports whether v is a JavaScript Array object.
func (c *HostCtx) IsArray(v Val) bool {
	return v.v.Kind == vm.KindObj && c.vm.Heap.Get(v.v.Obj()).Kind == vm.ObjArray
}

// Text returns the string value of v, or ("", false) when v is not a string.
func (c *HostCtx) Text(v Val) (string, bool) {
	if v.v.Kind != vm.KindStr {
		return "", false
	}
	return c.vm.Text(v.v.Str()), true
}

// WithStr passes the string value of v to f, returning false when v is not a
// string.
func (c *HostCtx) WithStr(v Val, f func(string)) bool {
	s, ok := c.Text(v)
	if !ok {
		return false
	}
	f(s)
	return true
}

// Bytes returns a slice view over a Uint8Array or Buffer object.
func (c *HostCtx) Bytes(v Val) ([]byte, bool) {
	if v.v.Kind != vm.KindObj {
		return nil, false
	}
	bd, ok := c.vm.AsBytes(v.v.Obj())
	if !ok {
		return nil, false
	}
	return bd.Slice(), true
}

// BytesMut returns a mutable slice view over a Uint8Array or Buffer object.
func (c *HostCtx) BytesMut(v Val) ([]byte, bool) {
	return c.Bytes(v)
}

// String creates a JavaScript string value from s.
func (c *HostCtx) String(s string) Val {
	return ValOf(c.vm.StrVal(s))
}

// Object allocates a new empty ordinary JavaScript object.
func (c *HostCtx) Object() Val {
	return ValOf(vm.ObjValue(c.vm.NewObject()))
}

// Array creates a new JavaScript Array containing items.
func (c *HostCtx) Array(items []Val) Val {
	raw := make([]vm.Value, len(items))
	for i, item := range items {
		raw[i] = item.v
	}
	return ValOf(c.vm.NewArray(raw))
}

// NewBytes allocates a new Uint8Array populated with a copy of data.
func (c *HostCtx) NewBytes(data []byte) Val {
	return ValOf(c.vm.NewBytes(data, false))
}

// Get reads o[name], invoking any getter on the property.
func (c *HostCtx) Get(o Val, name string) (Val, error) {
	val, err := c.vm.GetCallingValue(o.v, c.vm.Atoms.Intern(name))
	if err != nil {
		return Val{}, c.wrapError(err)
	}
	return ValOf(val), nil
}

// Set writes o[name] = v, invoking setters and enforcing property attributes.
func (c *HostCtx) Set(o Val, name string, v Val) error {
	if o.v.Kind != vm.KindObj {
		return c.thrownError(c.vm.TypeError("cannot set property on non-object"))
	}
	if err := c.vm.SetProp(o.v.Obj(), c.vm.Atoms.Intern(name), v.v); err != nil {
		return c.wrapError(err)
	}
	return nil
}

// GetIndex reads o[index], invoking any getter.
func (c *HostCtx) GetIndex(o Val, index uint32) (Val, error) {
	// Read directly from object elements when o is an object.
	key := c.vm.Atoms.Intern(strconv.FormatUint(uint64(index), 10))
	if o.v.Kind == vm.KindObj {
		val, err := c.vm.GetIndex(o.v.Obj(), int(index), key)
		if err != nil {
			return Val{}, c.wrapError(err)
		}
		return ValOf(val), nil
	}
	val, err := c.vm.GetCallingValue(o.v, key)
	if err != nil {
		return Val{}, c.wrapError(err)
	}
	return ValOf(val), nil
}

// SetIndex writes o[index] = v, invoking any setter.
func (c *HostCtx) SetIndex(o Val, index uint32, v Val) error {
	if o.v.Kind != vm.KindObj {
		return c.thrownError(c.vm.TypeError("cannot set element on non-object"))
	}
	key := c.vm.Atoms.Intern(strconv.FormatUint(uint64(index), 10))
	if err := c.vm.SetProp(o.v.Obj(), key, v.v); err != nil {
		return c.wrapError(err)
	}
	return nil
}

// Keys returns the own enumerable string keys of o in JavaScript key order.
func (c *HostCtx) Keys(o Val) []Val {
	// Collect own enumerable keys for objects only.
	if o.v.Kind != vm.KindObj {
		return nil
	}
	atoms := c.vm.OwnKeys(o.v.Obj())
	out := make([]Val, len(atoms))
	for i, a := range atoms {
		out[i] = ValOf(c.vm.AtomVal(a))
	}
	return out
}

// Call invokes a program function synchronously.
func (c *HostCtx) Call(f, this Val, args []Val) (Val, error) {
	// Refuse calls once the VM has hit a fatal error.
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined(), Message: c.vm.Fatal.Message}
	}

	// Copy small argument lists onto the stack to avoid heap allocation.
	var stackArgs [8]vm.Value
	var rawArgs []vm.Value
	if len(args) <= len(stackArgs) {
		for i, a := range args {
			stackArgs[i] = a.v
		}
		rawArgs = stackArgs[:len(args)]
	} else {
		rawArgs = make([]vm.Value, len(args))
		for i, a := range args {
			rawArgs[i] = a.v
		}
	}

	// Invoke the callee and translate any thrown value.
	res := c.vm.Call(f.v, this.v, rawArgs)
	if res.IsErr {
		return Val{}, c.thrownError(res.Err)
	}
	return ValOf(res.Value), nil
}

// Eval compiles and evaluates source in the backing session.
func (c *HostCtx) Eval(source string) (Val, error) {
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined(), Message: c.vm.Fatal.Message}
	}
	val, err := c.sess.Eval(source)
	if err != nil {
		return Val{}, c.wrapError(err)
	}
	return ValOf(val), nil
}

// EvalModule compiles and evaluates source as a module in the backing session.
func (c *HostCtx) EvalModule(source string) (Val, error) {
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined(), Message: c.vm.Fatal.Message}
	}
	val, err := c.sess.EvalModule(source)
	if err != nil {
		return Val{}, c.wrapError(err)
	}
	return ValOf(val), nil
}

// GetGlobal reads global name from the VM, returning Undefined when absent.
func (c *HostCtx) GetGlobal(name string) (Val, error) {
	if c.vm.Fatal != nil {
		return Val{}, &ThrownError{Val: Undefined(), Message: c.vm.Fatal.Message}
	}
	val, ok := c.vm.LookupGlobal(c.vm.Atoms.Intern(name))
	if !ok {
		return Undefined(), nil
	}
	return ValOf(val), nil
}

// SetGlobal binds global name to v in the session.
func (c *HostCtx) SetGlobal(name string, v Val) error {
	if c.vm.Fatal != nil {
		return &ThrownError{Val: Undefined(), Message: c.vm.Fatal.Message}
	}
	c.sess.SetGlobal(name, v.v)
	return nil
}

// IsFrozen reports whether v is a frozen heap object.
func (c *HostCtx) IsFrozen(v Val) bool {
	if v.v.Kind != vm.KindObj {
		return false
	}
	return c.vm.Heap.Get(v.v.Obj()).Flags&vm.FlagFrozen != 0
}

// Freeze marks an object frozen in place, returning false for primitives or
// fatal VMs.
func (c *HostCtx) Freeze(v Val) bool {
	// Freeze only live objects on a healthy VM.
	if c.vm.Fatal != nil || v.v.Kind != vm.KindObj {
		return false
	}
	obj := c.vm.Heap.Get(v.v.Obj())
	obj.Flags |= vm.FlagFrozen | vm.FlagSealed | vm.FlagNonExtensible
	for i := range obj.Props.List {
		obj.Props.List[i].Flags &^= vm.PropWritable | vm.PropConfigurable
	}
	return true
}

// FormatVal formats v for display without invoking JavaScript getters.
func (c *HostCtx) FormatVal(v Val) string {
	return engine.FormatValue(c.vm, v.v)
}

// Error creates a new JavaScript Error object with message.
func (c *HostCtx) Error(message string) Val {
	return ValOf(c.vm.Error(message))
}

// TypeError creates a new JavaScript TypeError object with message.
func (c *HostCtx) TypeError(message string) Val {
	return ValOf(c.vm.TypeError(message))
}

// Root pins v in the session root table so garbage collection retains it.
func (c *HostCtx) Root(v Val) (Root, bool) {
	if c.roots == nil {
		return Root{}, false
	}
	return c.roots.Insert(v.v)
}

// Resolve retrieves the pinned value for r, or (Undefined, false) when stale.
func (c *HostCtx) Resolve(r Root) (Val, bool) {
	if c.roots == nil {
		return Undefined(), false
	}
	v, ok := c.roots.Get(r)
	if !ok {
		return Undefined(), false
	}
	return ValOf(v), true
}

// Unroot releases r from the session root table.
func (c *HostCtx) Unroot(r Root) {
	if c.roots != nil {
		c.roots.Remove(r)
	}
}

// DefineDirect registers a DirectFn as a named native global on the session.
func (c *HostCtx) DefineDirect(name string, fn DirectFn) Val {
	native := c.sess.RegisterNative(name, func(_ *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		return CallDirect(c.sess, c.roots, fn, this, args)
	})
	c.sess.SetGlobal(name, native)
	return ValOf(native)
}

// IsFatal reports whether the underlying VM terminated with a fatal error.
func (c *HostCtx) IsFatal() bool {
	return c.vm.Fatal != nil
}

// CallDirect invokes a DirectFn against sess and converts returned errors into
// thrown VM values.
func CallDirect(sess *engine.Session, roots *LiveRoots, fn DirectFn, this vm.Value, args []vm.Value) vm.Res {
	ctx := NewHostCtx(sess, roots)
	res, err := fn(ctx, NewArgs(this, args))
	if err != nil {
		if tv, ok := ThrownVal(err); ok {
			return vm.ErrRes(tv.v)
		}
		return vm.ErrRes(sess.VM().Error(err.Error()))
	}
	return vm.Ok(res.v)
}

func (c *HostCtx) thrownError(v vm.Value) *ThrownError {
	return &ThrownError{
		Val:     ValOf(v),
		Message: engine.FormatValue(c.vm, v),
	}
}

func (c *HostCtx) wrapError(err error) *ThrownError {
	if te, ok := err.(*ThrownError); ok {
		return te
	}
	ev := c.vm.ErrorValue(err)
	return &ThrownError{
		Val:     ValOf(ev),
		Message: err.Error(),
	}
}

package engine

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/vm"
)

// cross.go crosses a program's result to the host as JSON, ported from
// psychoscript's cross.rs. Plain data takes a fast copy (crossFast, the
// reference's tryFastBoundaryOrJson) that calls no program code. A result that
// holds a promise, a program getter or a program toJSON takes the walk
// (crossWalk, the reference's $vmJsonVisitor), which reads each property
// through its getters, awaits each promise, and calls toJSON with its key.
//
// Both follow the same JSON rules: undefined and functions are left out of
// objects and become null in arrays, non-finite numbers become null, a symbol
// becomes {}, a Set becomes the array of its values, an error gives its name and
// message first, and an object gives its own enumerable string keys but
// __proto__. A BigInt, typed array, DataView or ArrayBuffer fails with
// InvalidDataValue; a cycle and a value deeper than the limit throw.

// crossFastDepth is the depth the fast copy allows: psychoscript's
// DEFAULT_VALUE_DEPTH.
const crossFastDepth = 32

// crossWalkDepth is the depth the walk allows: psychoscript's WALK_DEPTH.
const crossWalkDepth = 100

// CrossResult crosses the program result val to the host. A failure is the
// thrown error as a *vm.RuntimeError, including the never-settles Error for
// a promise nothing left to run can settle. An absent result
// (undefined, or a value JSON leaves out) crosses as null.
//
// It may run program code (getters, toJSON, then) and the VM's job queue.
// The walk keeps the values it is crossing in Go locals, so it runs inside
// HostUnsafe and no collection runs until it returns.
func CrossResult(v *vm.Vm, val vm.Value, settle Settle) (h core.HostValue, err error) {
	v.HostUnsafe(func() { h, err = crossResult(v, val, settle) })
	return h, err
}

// crossResult is CrossResult with collection suspended.
func crossResult(v *vm.Vm, val vm.Value, settle Settle) (core.HostValue, error) {
	// Await a thenable result before crossing what it settles to.
	if settle == nil {
		settle = func(p vm.Id) error { return v.RunJobsUntil(vm.ObjValue(p)) }
	}
	awaited := false
	if crossThenable(v, val) {
		r, err := crossAwait(v, val, settle)
		if err != nil {
			return core.Null(), err
		}
		val, awaited = r, true
	}

	// Copy plain data directly unless the root needs the walk.
	if !awaited {
		if h, ok := crossFlat(v, val); ok {
			return crossPresent(h), nil
		}
		f := crossFast{v: v}
		h, walk, err := f.visit(val, 0)
		if err != nil {
			return core.Null(), err
		}
		if !walk {
			return crossPresent(h), nil
		}
	}

	// Walk the result from a holder {"": val}, as JSON.stringify does: the
	// root's visit generator and its first next cost 52, the end of $vmCross's
	// loop a back-edge, and a next that resumed the walk its back-edge owed.
	w := crossWalk{v: v, settle: settle}
	if err := w.fuel(2*vm.FnFuel + vm.NativeFuel); err != nil {
		return core.Null(), err
	}
	holder := v.NewObject()
	empty := v.Atoms.Intern("")
	v.Define(holder, empty, val)
	h, present, err := w.visit(vm.ObjValue(holder), v.StrVal(""), empty, 0)

	// End the walk with what it owes and $vmCross's back-edge.
	if err == nil {
		err = w.payOwed()
	}
	if err == nil {
		err = w.fuel(1)
	}
	if err != nil {
		return core.Null(), err
	}
	if !present {
		return core.Null(), nil
	}
	return h, nil
}

// crossPresent maps the fast copy's absent marker to null.
func crossPresent(h core.HostValue) core.HostValue {
	if h.Kind == core.KindUndefined {
		return core.Null()
	}
	return h
}

// crossThenable reports psychoscript's $IsThenable: a promise, or an object
// other than a namespace with a callable then.
func crossThenable(v *vm.Vm, val vm.Value) bool {
	// Only an object can be a thenable; a promise always is, a namespace never.
	if val.Kind != vm.KindObj {
		return false
	}
	o := v.Heap.Get(val.Obj())
	switch o.Kind {
	case vm.ObjPromise:
		return true
	case vm.ObjNamespace:
		return false
	}
	if v.ProgramGetter(val.Obj(), v.Names.Then) {
		return true
	}
	return v.IsCallable(v.GetObj(val.Obj(), v.Names.Then))
}

// Settle runs a crossing's await: it runs queued jobs, and waits on the host
// when the program waits on it, until promise p settles or nothing more can
// settle it, as psychoscript's driver does under the crossing.
type Settle func(p vm.Id) error

// crossAwait settles val as await does, through settle. As psychoscript's
// Reaction::Cross does, the walk resumes from a reaction job queued on the
// promise: jobs queued before that job run first, even when the promise has
// already settled, and the job costs the driver's unit. The job settles a
// private promise, and settle drives until it settles.
func crossAwait(v *vm.Vm, val vm.Value, settle Settle) (vm.Value, error) {
	// Queue the resuming reaction and run jobs until it has run.
	p := v.PromiseResolve(val)
	resumed := v.NewPromise()
	v.AddReaction(p, vm.Reaction{Kind: vm.ReactionResolve, Target: resumed})
	if err := settle(resumed); err != nil {
		return vm.UndefValue(), err
	}
	if v.Fatal != nil {
		return vm.UndefValue(), fmt.Errorf("%s", v.Fatal.Message)
	}

	// Read how the reaction settled, which is how p settled.
	pd := v.Heap.Get(resumed).Promise()
	switch pd.Status {
	case vm.PromiseFulfilled:
		return pd.Value, nil
	case vm.PromiseRejected:
		pd.Handled = true
		return vm.UndefValue(), v.Throw(pd.Value)
	}
	return vm.UndefValue(), v.Throw(v.NeverSettlesError())
}

// crossHasAccessor reports whether object id has an own accessor property.
func crossHasAccessor(v *vm.Vm, id vm.Id) bool {
	for i := range v.Heap.Get(id).Props.List {
		if v.Heap.Get(id).Props.List[i].IsAccessor() {
			return true
		}
	}
	return false
}

// crossHostForm is the leaf form of host object id: a Headers object's
// entries object (vm.JSONValued) or the text of a URL or URLSearchParams
// (vm.Texted). ok is false for any other object.
func crossHostForm(v *vm.Vm, id vm.Id) (vm.Value, bool) {
	switch d := v.Heap.Get(id).Data().(type) {
	case vm.JSONValued:
		return d.JSONValue(v), true
	case vm.Texted:
		return v.StrVal(d.JSText(v)), true
	}
	return vm.Value{}, false
}

// crossScalar crosses a primitive: ok is false for an object or BigInt, and an
// absent value (undefined) is core.Undefined.
func crossScalar(v *vm.Vm, val vm.Value) (core.HostValue, bool) {
	switch val.Kind {
	case vm.KindUndef, vm.KindUninit:
		return core.Undefined(), true
	case vm.KindNull:
		return core.Null(), true
	case vm.KindBool:
		return core.BoolValue(val.Bool), true
	case vm.KindNum:
		return core.NumberValue(val.Num), true
	case vm.KindStr:
		return core.StringValue(vm.HostText(v.Text(val.Str()))), true
	case vm.KindSym:
		return core.ObjectValue(), true
	}
	return core.HostValue{}, false
}

// crossBigError is the failure of a BigInt crossing without a toJSON.
func crossBigError(v *vm.Vm) error {
	return v.Throw(v.InvalidData("A BigInt cannot cross to the host; pass text instead, e.g. `String(n)`."))
}

// crossBytesError is the failure of a byte view crossing, or nil when id is
// not one.
func crossBytesError(v *vm.Vm, id vm.Id) error {
	o := v.Heap.Get(id)
	if o.Kind != vm.ObjBytes || o.Bytes() == nil {
		return nil
	}
	return v.Throw(v.InvalidData(bytes.BoundaryMessage(bytes.Elem(o.Bytes().Elem))))
}

// crossCircular is the failure of an object met inside itself.
func crossCircular(v *vm.Vm) error {
	return v.ThrowTypeError("Converting circular structure to JSON.")
}

// crossDeep is the failure of a value deeper than limit.
func crossDeep(v *vm.Vm, limit int) error {
	return v.ThrowRangeError("Value exceeds the maximum depth of " + strconv.Itoa(limit) + ".")
}

// crossKey is a property name as host text.
func crossKey(v *vm.Vm, key vm.Atom) string { return vm.HostText(v.Atoms.Text(key)) }

// crossFlat copies a root that is a plain object of at most four own
// properties, all primitive data, in insertion order even when a key is an
// array index (psychoscript's flat, cross.rs 112, which fast tries before its
// walk). ok is false for any other value, which the fast copy takes.
func crossFlat(v *vm.Vm, val vm.Value) (core.HostValue, bool) {
	// Take only a plain object with few data properties and no toJSON.
	if val.Kind != vm.KindObj {
		return core.HostValue{}, false
	}
	id := val.Obj()
	o := v.Heap.Get(id)
	if o.Kind != vm.ObjOrdinary || o.Proto != v.Realm.ObjectProto || len(o.Props.List) > 4 ||
		v.HasOwn(id, v.Names.ToJSON) || crossHasAccessor(v, id) {
		return core.HostValue{}, false
	}

	// Copy each enumerable string key's primitive value; any other value
	// leaves the object to the fast copy.
	var out []core.ObjectField
	for i := range o.Props.List {
		p := &o.Props.List[i]
		if p.Flags&vm.PropEnumerable == 0 || v.IsSymbolKey(p.Key) {
			continue
		}
		name := crossKey(v, p.Key)
		if name == "__proto__" {
			continue
		}
		pv := p.Value
		switch pv.Kind {
		case vm.KindUndef, vm.KindUninit:
			continue
		case vm.KindNull, vm.KindBool, vm.KindNum, vm.KindStr:
			h, _ := crossScalar(v, pv)
			out = append(out, core.ObjectField{Key: name, Value: h})
		default:
			return core.HostValue{}, false
		}
	}
	return core.ObjectValue(out...), true
}

// crossOwnKeys returns object id's own enumerable string keys as the fast
// copy reads them (psychoscript's own_entries, ops.rs 1900): an ordinary
// object's or error's in insertion order when none is an array index, unlike
// Object.keys and the walk, and otherwise in JavaScript order. psychoscript's
// shaped and dictionary paths both give up on an index key (ops.rs 1891 and
// 1946) and read own_keys, which puts the index keys first.
func crossOwnKeys(v *vm.Vm, id vm.Id) []vm.Atom {
	// Read other kinds through OwnKeys; read ordinary props in insertion order.
	o := v.Heap.Get(id)
	if o.Kind != vm.ObjOrdinary && o.Kind != vm.ObjError {
		return v.OwnKeys(id)
	}
	var out []vm.Atom
	for i := range o.Props.List {
		p := &o.Props.List[i]
		if p.Flags&vm.PropEnumerable == 0 || v.IsSymbolKey(p.Key) {
			continue
		}

		// An index key puts the keys in JavaScript order.
		if v.IsIndexKey(p.Key) {
			return v.OwnKeys(id)
		}
		out = append(out, p.Key)
	}
	return out
}

// crossSetItems returns a Set's values in insertion order.
func crossSetItems(v *vm.Vm, id vm.Id) []vm.Value {
	t := v.Heap.Get(id).Table()
	if t == nil {
		return nil
	}
	var out []vm.Value
	for pos := 0; ; {
		k, _, ok := t.NextEntry(&pos)
		if !ok {
			return out
		}
		out = append(out, k)
	}
}

// crossErrorField returns the index of name among an error's first two
// fields, its name and message, or -1.
func crossErrorField(out []core.ObjectField, name string) int {
	for at := range min(len(out), 2) {
		if out[at].Key == name {
			return at
		}
	}
	return -1
}

// crossFast is the fast copy of plain data, which runs no program code.
type crossFast struct {
	v *vm.Vm
	// ancestors holds the objects the copy is inside, for the circular check.
	ancestors []vm.Id
}

// visit copies val at depth: its host value (core.Undefined when absent), or
// walk when the value needs the walk.
func (f *crossFast) visit(val vm.Value, depth int) (core.HostValue, bool, error) {
	// Fail past the depth limit, then copy primitives directly.
	v := f.v
	if depth > crossFastDepth {
		return core.HostValue{}, false, crossDeep(v, crossFastDepth)
	}
	if h, ok := crossScalar(v, val); ok {
		return h, false, nil
	}

	// A BigInt crosses only through the program's toJSON, which the walk calls.
	if val.Kind == vm.KindBig {
		if v.Realm.BigIntProto != vm.NoID && v.HasProperty(v.Realm.BigIntProto, v.Names.ToJSON) {
			return core.HostValue{}, true, nil
		}
		return core.HostValue{}, false, crossBigError(v)
	}
	if val.Kind != vm.KindObj {
		return core.Undefined(), false, nil
	}
	id := val.Obj()
	o := v.Heap.Get(id)
	if v.IsCallable(val) {
		return core.Undefined(), false, nil
	}

	// Promises and program getters run in the walk.
	if o.Kind == vm.ObjPromise || crossHasAccessor(v, id) || v.ProgramGetter(id, v.Names.ToJSON) ||
		(o.Kind == vm.ObjError && (v.ProgramGetter(id, v.Names.Name) || v.ProgramGetter(id, v.Names.Message))) {
		return core.HostValue{}, true, nil
	}

	// A web object with no toJSON of its own crosses as a leaf, as
	// psychoscript's leaf_to_host gives it, ignoring an inherited toJSON.
	if form, ok := crossHostForm(v, id); ok && !v.HasOwn(id, v.Names.ToJSON) {
		return f.visit(form, depth)
	}

	// A Date whose toJSON is Date.prototype's crosses as its ISO text; any
	// other callable toJSON runs in the walk.
	toJSON := v.GetObj(id, v.Names.ToJSON)
	if v.IsCallable(toJSON) {
		if o.Kind == vm.ObjDate && v.Realm.DateProto != vm.NoID && toJSON == v.GetObj(v.Realm.DateProto, v.Names.ToJSON) {
			text, valid, _ := dateHostText(v, val)
			if !valid {
				return core.Null(), false, nil
			}
			return core.StringValue(text), false, nil
		}
		return core.HostValue{}, true, nil
	}
	if err := crossBytesError(v, id); err != nil {
		return core.HostValue{}, false, err
	}
	if slices.Contains(f.ancestors, id) {
		return core.HostValue{}, false, crossCircular(v)
	}

	// Copy the children inside this object.
	f.ancestors = append(f.ancestors, id)
	defer func() { f.ancestors = f.ancestors[:len(f.ancestors)-1] }()
	switch o.Kind {
	case vm.ObjArray:
		// A sparse array crosses dense, or fails past the largest array.
		if err := v.Densify(id); err != nil {
			return core.HostValue{}, false, err
		}
		return f.items(slices.Clone(v.Heap.Get(id).Items), depth)
	case vm.ObjSet:
		return f.items(crossSetItems(v, id), depth)
	}
	return f.fields(id, o.Kind == vm.ObjError, depth)
}

// items copies an array's or Set's values; an absent one is null.
func (f *crossFast) items(items []vm.Value, depth int) (core.HostValue, bool, error) {
	out := make([]core.HostValue, 0, len(items))
	for _, item := range items {
		h, walk, err := f.visit(item, depth+1)
		if err != nil || walk {
			return core.HostValue{}, walk, err
		}
		out = append(out, crossPresent(h))
	}
	return core.ArrayValue(out), false, nil
}

// fields copies an object's own enumerable data, an error's name and message
// first. An error's own name or message keeps the place of the one read first.
func (f *crossFast) fields(id vm.Id, isError bool, depth int) (core.HostValue, bool, error) {
	// Read an error's name and message first, then the own entries.
	v := f.v
	type entry struct {
		key vm.Atom
		val vm.Value
	}
	var entries []entry
	if isError {
		entries = append(entries, entry{v.Names.Name, v.GetObj(id, v.Names.Name)}, entry{v.Names.Message, v.GetObj(id, v.Names.Message)})
	}
	for _, k := range crossOwnKeys(v, id) {
		entries = append(entries, entry{k, v.GetObj(id, k)})
	}
	var out []core.ObjectField
	for _, e := range entries {
		name := crossKey(v, e.key)
		if name == "__proto__" {
			continue
		}
		h, walk, err := f.visit(e.val, depth+1)
		if err != nil || walk {
			return core.HostValue{}, walk, err
		}
		if h.Kind == core.KindUndefined {
			continue
		}
		if isError && (e.key == v.Names.Name || e.key == v.Names.Message) {
			if at := crossErrorField(out, name); at >= 0 {
				out[at].Value = h
				continue
			}
		}
		out = append(out, core.ObjectField{Key: name, Value: h})
	}
	return core.ObjectValue(out...), false, nil
}

// crossWalk is the walk, which reads through getters, awaits promises and
// calls toJSON in the order JSON.stringify would. It spends the fuel
// psychoscript's walk spends for the reference's visit generators, in the
// same order (cross.rs).
type crossWalk struct {
	v *vm.Vm
	// settle runs each await of the walk.
	settle Settle
	// ancestors holds the containers the walk is inside, for the circular check.
	ancestors []vm.Id
	// owed marks a resumed next that owes $vmCross's loop its back-edge,
	// paid at the next await or at the walk's end.
	owed bool
}

// fuel spends n, ending the walk once a limit stops the run.
func (w *crossWalk) fuel(n int32) error {
	w.v.Fuel(n)
	if w.v.Fatal != nil {
		return fmt.Errorf("%s", w.v.Fatal.Message)
	}
	return nil
}

// payOwed spends the back-edge a resumed next owes, if one does.
func (w *crossWalk) payOwed() error {
	if !w.owed {
		return nil
	}
	w.owed = false
	return w.fuel(1)
}

// awaited is the walk resuming from an awaited promise at depth: the
// innermost next, then each enclosing yield* loop's back-edge and inner next.
func (w *crossWalk) awaited(depth int) error {
	w.owed = true
	return w.fuel(vm.NativeFuel + int32(depth)*(1+vm.NativeFuel))
}

// visit crosses holder[key], where keyVal is the key as the string toJSON
// receives: its host value and whether it is present.
func (w *crossWalk) visit(holder, keyVal vm.Value, key vm.Atom, depth int) (core.HostValue, bool, error) {
	// Fail past the walk's depth limit.
	v := w.v
	if depth > crossWalkDepth {
		return core.HostValue{}, false, crossDeep(v, crossWalkDepth)
	}

	// Read the value through its getters, and await a promise.
	val, err := v.Get(holder.Obj(), key)
	if err != nil {
		return core.HostValue{}, false, err
	}
	if val.Kind == vm.KindObj && v.Heap.Get(val.Obj()).Kind == vm.ObjPromise {
		if err := w.payOwed(); err != nil {
			return core.HostValue{}, false, err
		}
		if val, err = crossAwait(v, val, w.settle); err != nil {
			return core.HostValue{}, false, err
		}
		if err := w.awaited(depth); err != nil {
			return core.HostValue{}, false, err
		}
	}

	// Call a callable toJSON with the key.
	if val.Kind == vm.KindObj || val.Kind == vm.KindBig {
		f, err := w.toJSON(val)
		if err != nil {
			return core.HostValue{}, false, err
		}
		if v.IsCallable(f) {
			r := v.Call(f, val, []vm.Value{keyVal})
			if r.IsErr {
				return core.HostValue{}, false, v.Throw(r.Err)
			}
			val = r.Value
		}
	}
	return w.classify(val, depth)
}

// toJSON reads val's toJSON: a BigInt's from BigInt.prototype.
func (w *crossWalk) toJSON(val vm.Value) (vm.Value, error) {
	v := w.v
	if val.Kind == vm.KindBig {
		if v.Realm.BigIntProto == vm.NoID {
			return vm.UndefValue(), nil
		}
		return v.Get(v.Realm.BigIntProto, v.Names.ToJSON)
	}
	return v.Get(val.Obj(), v.Names.ToJSON)
}

// classify crosses a value after its toJSON: psychoscript's $JsonClassify.
func (w *crossWalk) classify(val vm.Value, depth int) (core.HostValue, bool, error) {
	// Cross primitives and fail on a BigInt; leave out a function.
	v := w.v
	if val.Kind == vm.KindNum && (math.IsNaN(val.Num) || math.IsInf(val.Num, 0)) {
		return core.Null(), true, nil
	}
	if h, ok := crossScalar(v, val); ok {
		return h, h.Kind != core.KindUndefined, nil
	}
	if val.Kind == vm.KindBig {
		return core.HostValue{}, false, crossBigError(v)
	}
	if val.Kind != vm.KindObj || v.IsCallable(val) {
		return core.HostValue{}, false, nil
	}

	// Expand a host form, then reject byte buffers and circular references.
	id := val.Obj()
	if form, ok := crossHostForm(v, id); ok {
		return w.classify(form, depth)
	}
	if err := crossBytesError(v, id); err != nil {
		return core.HostValue{}, false, err
	}
	if slices.Contains(w.ancestors, id) {
		return core.HostValue{}, false, crossCircular(v)
	}

	// Cross the children inside this container; a Set crosses as an array of
	// its values.
	o := v.Heap.Get(id)
	target := val
	if o.Kind == vm.ObjSet {
		target = v.NewArray(crossSetItems(v, id))
	}
	w.ancestors = append(w.ancestors, target.Obj())
	defer func() { w.ancestors = w.ancestors[:len(w.ancestors)-1] }()
	if v.IsArray(target) {
		return w.items(target, depth)
	}
	return w.fields(target, o.Kind == vm.ObjError, depth)
}

// items crosses an array's elements by index up to its length; an absent one
// is null.
func (w *crossWalk) items(target vm.Value, depth int) (core.HostValue, bool, error) {
	// Read the length through its getter, as the reference does.
	v := w.v
	lv, err := v.Get(target.Obj(), v.Names.Length)
	if err != nil {
		return core.HostValue{}, false, err
	}
	n := 0
	if lv.Kind == vm.KindNum && lv.Num > 0 {
		n = int(lv.Num)
	}
	out := make([]core.HostValue, 0, n)
	for i := range n {
		// String(i), then the child's visit generator, its yield* and first
		// next; the loop's back-edge once it returns.
		if err := w.fuel(vm.NativeFuel + 1 + 2*vm.NativeFuel); err != nil {
			return core.HostValue{}, false, err
		}
		text := strconv.Itoa(i)
		h, present, err := w.visit(target, v.StrVal(text), v.Atoms.Intern(text), depth+1)
		if err == nil {
			err = w.fuel(1)
		}
		if err != nil {
			return core.HostValue{}, false, err
		}
		if !present {
			h = core.Null()
		}
		out = append(out, h)
	}
	return core.ArrayValue(out), true, nil
}

// fields crosses an object's own enumerable string keys but __proto__, an
// error's name and message first: psychoscript's $JsonNames.
func (w *crossWalk) fields(target vm.Value, isError bool, depth int) (core.HostValue, bool, error) {
	// List an error's name and message first, then the own keys.
	v := w.v
	var names []vm.Atom
	if isError {
		names = append(names, v.Names.Name, v.Names.Message)
	}
	for _, k := range v.OwnKeys(target.Obj()) {
		if (isError && (k == v.Names.Name || k == v.Names.Message)) || v.Atoms.Text(k) == "__proto__" {
			continue
		}
		names = append(names, k)
	}
	var out []core.ObjectField
	for _, k := range names {
		// The child's visit generator, its yield* and first next; a $Define
		// of a present value, and the loop's back-edge.
		if err := w.fuel(1 + 2*vm.NativeFuel); err != nil {
			return core.HostValue{}, false, err
		}
		h, present, err := w.visit(target, v.AtomVal(k), k, depth+1)
		if err == nil && present {
			err = w.fuel(vm.NativeFuel)
		}
		if err == nil {
			err = w.fuel(1)
		}
		if err != nil {
			return core.HostValue{}, false, err
		}
		if present {
			out = append(out, core.ObjectField{Key: crossKey(v, k), Value: h})
		}
	}
	return core.ObjectValue(out...), true, nil
}

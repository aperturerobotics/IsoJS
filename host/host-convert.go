package host

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"sync/atomic"
)

// MaxCrossItems is the most items an array from the host can have.
const MaxCrossItems = 10_000_000

// uncrossed are the keys of an error's own fields that never cross: the
// message and stack cross on their own, the rest belong to the class.
var uncrossed = map[string]bool{
	"stack": true, "message": true, "constructor": true, "toString": true, "__proto__": true,
}

// hostNativePC identifies hostNative among native bodies.
var hostNativePC atomic.Uintptr

func init() { hostNativePC.Store(reflect.ValueOf(NativeFunc(hostNative)).Pointer()) }

// isHostNative reports whether o is a function made from the host.
func isHostNative(o *Obj) bool {
	return o.Kind == KindNative && o.Native != nil && o.Native.Fn != nil &&
		reflect.ValueOf(o.Native.Fn).Pointer() == hostNativePC.Load() && len(o.Native.Data) > 0
}

// toHost converts program values to host values.
type toHost struct {
	vm       *VM
	ctx      string
	takes    bool
	maxDepth uint64
	active   map[ID]bool
}

// ToHost converts v for the host. ctx names it in errors ("Argument 1 to
// fetch"): what cannot cross, a cycle, or a value deeper than
// Limits.MaxValueDepth throws a TypeError naming it.
func ToHost(vm *VM, v Value, ctx string) (HostValue, error) {
	c := &toHost{vm: vm, ctx: ctx, maxDepth: vm.Limits.MaxValueDepth, active: map[ID]bool{}}
	return c.value(v, 0)
}

// toHostArgs converts a call's arguments; with takes, host functions cross
// back as themselves.
func toHostArgs(vm *VM, args []Value, label string, takes bool) ([]HostValue, error) {
	out := make([]HostValue, len(args))
	for i, a := range args {
		c := &toHost{
			vm: vm, ctx: fmt.Sprintf("Argument %d to %s", i+1, label), takes: takes,
			maxDepth: vm.Limits.MaxValueDepth, active: map[ID]bool{},
		}
		v, err := c.value(a, 0)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// fail is the TypeError for a value containing what.
func (c *toHost) fail(what string) error {
	return throwValue(typeError(c.vm, fmt.Sprintf("%s contains %s, which cannot be passed to the host.", c.ctx, what)))
}

func (c *toHost) value(v Value, depth uint64) (HostValue, error) {
	// Convert the primitive kinds directly.
	switch v.Kind {
	case ValUndef:
		return HostValue{Kind: HostUndefined}, nil
	case ValNull:
		return HostValue{Kind: HostNull}, nil
	case ValBool:
		return HostValue{Kind: HostBool, Bool: v.Bool}, nil
	case ValNum:
		return HostValue{Kind: HostNumber, Num: v.Num}, nil
	case ValStr:
		return HostValue{Kind: HostText, Str: NewHostString(c.vm.Text(v))}, nil
	case ValSym:
		return HostValue{}, c.fail("a symbol")
	case ValBig:
		if int(v.Ref) < len(c.vm.BigInts) && c.vm.BigInts[v.Ref].Int != nil {
			return HostValue{Kind: HostBigInt, Big: c.vm.BigInts[v.Ref].Int}, nil
		}
		return HostValue{}, c.fail("a bigint")
	case ValUninit:
		return HostValue{Kind: HostHole}, nil
	}

	// Convert an object, rejecting missing objects, excessive depth and cycles.
	id, _ := v.AsObj()
	o := c.vm.GetObj(id)
	if o == nil {
		return HostValue{Kind: HostUndefined}, nil
	}
	if c.maxDepth > 0 && depth >= c.maxDepth {
		return HostValue{}, throwValue(rangeError(c.vm, fmt.Sprintf("%s exceeds the maximum value depth of %d.", c.ctx, c.maxDepth)))
	}
	if c.active[id] {
		return HostValue{}, c.fail("a circular value")
	}
	c.active[id] = true
	defer delete(c.active, id)

	// Convert the object by its kind.
	switch o.Kind {
	case KindFunction, KindNative, KindBound:
		if c.takes && isHostNative(o) {
			if e := c.vm.Host.Functions[int(o.Native.Data[0].Num)]; e.Callee.Kind == CalleeFn {
				return HostValue{Kind: HostFunc, Func: e.Callee.Fn}, nil
			} else if e.Callee.Kind == CalleeDurable {
				return HostValue{Kind: HostDurable, Durable: e.Callee.Durable}, nil
			}
		}
		return HostValue{}, c.fail("a function")
	case KindPromise:
		return HostValue{}, c.fail("an un-awaited Promise")
	case KindNamespace:
		return HostValue{}, c.fail("a namespace reference")
	case KindGenerator:
		return HostValue{}, c.fail("a generator")
	case KindProxy:
		return HostValue{}, c.fail("a proxy")
	case KindWeakMap:
		return HostValue{}, c.fail("a WeakMap")
	case KindWeakSet:
		return HostValue{}, c.fail("a WeakSet")
	case KindArray:
		items := make([]HostValue, len(o.Elems))
		for i := range o.Elems {
			hv, err := c.value(c.vm.GetObj(id).Elems[i], depth+1)
			if err != nil {
				return HostValue{}, err
			}
			items[i] = hv
		}
		return HostValue{Kind: HostArray, Items: items}, nil
	case KindMap:
		entries := append([]MapEntry(nil), o.Entries...)
		pairs := make([]HostPair, 0, len(entries))
		for _, e := range entries {
			k, err := c.value(e.Key, depth+1)
			if err != nil {
				return HostValue{}, err
			}
			val, err := c.value(e.Value, depth+1)
			if err != nil {
				return HostValue{}, err
			}
			pairs = append(pairs, HostPair{Key: k, Value: val})
		}
		return HostValue{Kind: HostMap, Pairs: pairs}, nil
	case KindSet:
		entries := append([]MapEntry(nil), o.Entries...)
		items := make([]HostValue, 0, len(entries))
		for _, e := range entries {
			k, err := c.value(e.Key, depth+1)
			if err != nil {
				return HostValue{}, err
			}
			items = append(items, k)
		}
		return HostValue{Kind: HostSet, Items: items}, nil
	case KindArrayBuffer, KindTypedArray, KindDataView:
		return HostValue{Kind: HostBytes, Bytes: bytesOf(c.vm, o)}, nil
	case KindDate:
		return HostValue{Kind: HostNumber, Num: o.Prim.Num}, nil
	case KindRegExp:
		return HostValue{Kind: HostText, Str: NewHostString("/" + o.Source + "/" + o.Flags)}, nil
	case KindBoxed:
		return c.value(o.Prim, depth)
	case KindError:
		return c.error(id, depth)
	}
	entries, err := c.fields(id, depth, nil)
	if err != nil {
		return HostValue{}, err
	}
	return HostValue{Kind: HostObject, Entries: entries}, nil
}

// fields converts the own enumerable string-keyed fields of id, reading
// getters and skipping setter-only fields, __proto__ and skip's keys.
func (c *toHost) fields(id ID, depth uint64, skip map[string]bool) ([]HostEntry, error) {
	props := append([]PropEntry(nil), c.vm.GetObj(id).Props...)
	entries := make([]HostEntry, 0, len(props))
	for _, p := range props {
		if p.Flags&PropEnumerable == 0 || p.Key <= SymLast {
			continue
		}
		key := c.vm.Atoms.AtomStr(p.Key)
		if key == "__proto__" || skip[key] {
			continue
		}
		v := p.Value
		if p.Flags&PropAccessor != 0 {
			if p.Accessor == nil || !c.vm.IsCallable(p.Accessor.Get) {
				continue
			}
			got, err := c.vm.Get(id, p.Key)
			if err != nil {
				return nil, err
			}
			v = got
		}
		hv, err := c.value(v, depth+1)
		if err != nil {
			return nil, err
		}
		entries = append(entries, HostEntry{Key: key, Value: hv})
	}
	return entries, nil
}

// error converts an error: its name, message, cause and own fields.
func (c *toHost) error(id ID, depth uint64) (HostValue, error) {
	// Start from the error's name and its string message.
	vm := c.vm
	hv := HostValue{Kind: HostError, ErrName: errorName(vm, id)}
	if p, ok := vm.Lookup(id, vm.Names.Message); ok && p.Flags&PropAccessor == 0 && p.Value.Kind == ValStr {
		hv.Str = NewHostString(vm.Text(p.Value))
	}

	// Convert an own data cause property.
	causeKey := vm.Atoms.Intern("cause")
	if p, ok := vm.GetObj(id).Own(causeKey); ok && p.Flags&PropAccessor == 0 {
		cause, err := c.value(p.Value, depth+1)
		if err != nil {
			return HostValue{}, err
		}
		hv.Cause = &cause
	}

	// Convert the remaining own fields, skipping those carried elsewhere.
	skip := map[string]bool{"cause": true, "name": true}
	for k := range uncrossed {
		skip[k] = true
	}
	entries, err := c.fields(id, depth, skip)
	if err != nil {
		return HostValue{}, err
	}
	hv.Entries = entries
	return hv, nil
}

// errorName is an error's own name, else its class's when that is a
// standard error class, else "Error".
func errorName(vm *VM, id ID) string {
	o := vm.GetObj(id)
	if p, ok := o.Own(vm.Names.Name); ok && p.Flags&PropAccessor == 0 && p.Value.Kind == ValStr {
		return vm.Text(p.Value)
	}
	for name, proto := range vm.Realm.ErrorProtos {
		if proto == o.Proto {
			return name
		}
	}
	return "Error"
}

// bytesOf copies the bytes an ArrayBuffer, typed array or DataView holds.
func bytesOf(vm *VM, o *Obj) []byte {
	// Copy an ArrayBuffer's bytes, or nothing once it is detached.
	if o.Kind == KindArrayBuffer {
		if o.Buffer == nil || o.Buffer.Detached {
			return []byte{}
		}
		return append([]byte{}, o.Buffer.Data...)
	}

	// Find the buffer behind the view, which may be detached.
	view := o.View
	if view == nil {
		return []byte{}
	}
	b := vm.GetObj(view.Buffer)
	if b == nil || b.Buffer == nil || b.Buffer.Detached {
		return []byte{}
	}

	// Size the elements of the view.
	data := b.Buffer.Data
	size := 1
	if o.Kind == KindTypedArray {
		size = view.Elem.Size()
	}

	// Compute the view's byte range clamped to the buffer; a length tracking view follows the buffer end.
	start := int(view.Offset)
	if start > len(data) {
		return []byte{}
	}
	end := start + int(view.Length)*size
	if view.Tracking {
		end = start + (len(data)-start)/size*size
	}
	if end > len(data) {
		end = len(data)
	}
	return append([]byte{}, data[start:end]...)
}

// ---------------------------------------------------------------------------
// From the host

// FromHost converts a host value for the program; label names it in
// errors. Functions in it become program functions with no place among the
// globals, and a namespace is refused.
func FromHost(vm *VM, hv HostValue, label string) (Value, error) {
	v, err := fromHost(vm, &hv, label, place{}, 0)
	vm.Host.partial = false
	return v, err
}

// resultFromHost converts a host call's value, recording it as a result
// root when its owner's snapshot hooks can bring back its functions.
func resultFromHost(vm *VM, hv HostValue, label, owner string) (Value, error) {
	// Convert the result, remembering which host functions it created.
	h := vm.Host
	start := len(h.Functions)
	v, err := fromHost(vm, &hv, "The result of "+label, place{owner: owner}, 0)
	h.partial = false
	if err != nil {
		return UndefValue(), err
	}
	if end := len(h.Functions); owner != "" && end > start {
		h.Results = append(h.Results, ResultRoot{Owner: owner, Value: hv, Start: start, End: end})
	}
	return v, nil
}

// fromHost converts hv at depth, in place pl.
func fromHost(vm *VM, hv *HostValue, label string, pl place, depth uint64) (Value, error) {
	if max := vm.Limits.MaxValueDepth; max > 0 && depth > max {
		return UndefValue(), throwValue(rangeError(vm, fmt.Sprintf("%s exceeds the maximum value depth of %d.", label, max)))
	}
	switch hv.Kind {
	case HostUndefined, HostHole:
		return UndefValue(), nil
	case HostNull:
		return NullValue(), nil
	case HostBool:
		return BoolValue(hv.Bool), nil
	case HostNumber:
		return NumValue(hv.Num), nil
	case HostText:
		return vm.NewString(hv.Str.String()), nil
	case HostBigInt:
		if hv.Big == nil {
			return UndefValue(), nil
		}
		return vm.NewBigInt(hv.Big), nil
	case HostArray:
		if len(hv.Items) > MaxCrossItems {
			return UndefValue(), throwValue(rangeError(vm, fmt.Sprintf("%s produced an array of %d items; at most %d can cross.", label, len(hv.Items), MaxCrossItems)))
		}
		items := make([]Value, len(hv.Items))
		for i := range hv.Items {
			if hv.Items[i].Kind == HostHole {
				items[i] = UninitValue()
				continue
			}
			v, err := fromHost(vm, &hv.Items[i], label, pl.child(strconv.Itoa(i)), depth+1)
			if err != nil {
				return UndefValue(), err
			}
			items[i] = v
		}
		return ObjValue(vm.NewArray(items)), nil
	case HostObject:
		id := vm.NewObject()
		for i := range hv.Entries {
			e := &hv.Entries[i]
			v, err := fromHost(vm, &e.Value, label, pl.child(e.Key), depth+1)
			if err != nil {
				return UndefValue(), err
			}
			vm.DefineProp(id, vm.Atoms.Intern(e.Key), v, PropDefault)
		}
		return ObjValue(id), nil
	case HostBytes:
		return newUint8Array(vm, hv.Bytes), nil
	case HostMap, HostSet:
		kind, ctor := KindMap, "Map"
		if hv.Kind == HostSet {
			kind, ctor = KindSet, "Set"
		}
		proto, ok := globalProto(vm, ctor)
		if !ok {
			proto = vm.Realm.ObjectProto
		}
		o := NewObj(kind, proto)
		if kind == KindMap {
			for i := range hv.Pairs {
				k, err := fromHost(vm, &hv.Pairs[i].Key, label, place{owner: pl.owner}, depth+1)
				if err != nil {
					return UndefValue(), err
				}
				v, err := fromHost(vm, &hv.Pairs[i].Value, label, place{owner: pl.owner}, depth+1)
				if err != nil {
					return UndefValue(), err
				}
				o.Entries = append(o.Entries, MapEntry{Key: k, Value: v})
			}
		} else {
			for i := range hv.Items {
				k, err := fromHost(vm, &hv.Items[i], label, place{owner: pl.owner}, depth+1)
				if err != nil {
					return UndefValue(), err
				}
				o.Entries = append(o.Entries, MapEntry{Key: k})
			}
		}
		return ObjValue(vm.Alloc(o)), nil
	case HostError, HostLocated:
		e := makeFailure(vm, errorProto(vm, hv.ErrName), hv.Str.String(), DiagUncaught)
		id, _ := e.AsObj()
		if err := errorFields(vm, id, hv, label, depth); err != nil {
			return UndefValue(), err
		}
		return e, nil
	case HostFunc:
		if hv.Func == nil {
			return UndefValue(), nil
		}
		f := makeFunction(vm, FnCallee(hv.Func), fnLabel(label, pl, hv.Func.Name), pl)
		return f, ownProperties(vm, f, hv.Func.Properties, label, pl, depth)
	case HostDurable:
		if hv.Durable == nil {
			return UndefValue(), nil
		}
		f := makeFunction(vm, DurableCallee(hv.Durable), fnLabel(label, pl, hv.Durable.Name), pl)
		return f, ownProperties(vm, f, hv.Durable.Properties, label, pl, depth)
	case HostNamespace:
		if pl.global == nil || hv.Namespace == nil {
			return UndefValue(), throwValue(typeError(vm, label+" produced a namespace, which the program cannot hold."))
		}
		root := vm.Atoms.Intern(pathLabel(pl.global))
		h := vm.Host
		if h.hostNamespaces == nil {
			h.hostNamespaces = make(map[Atom]hostNamespace)
		}
		h.hostNamespaces[root] = hostNamespace{ns: hv.Namespace, global: pl.global}
		return nsRef(vm, nsPath{root: root}), nil
	case HostInterrupt:
		return UndefValue(), interrupted(vm)
	}
	return UndefValue(), nil
}

// fnLabel names a function made from the host: by its place among the
// globals, else by its own name, else by what produced it.
func fnLabel(label string, pl place, name string) string {
	if pl.global != nil {
		return pathLabel(pl.global)
	}
	if name != "" {
		return name
	}
	return label
}

// pathLabel joins a path among the globals with dots.
func pathLabel(path []HostString) string {
	s := ""
	for i, p := range path {
		if i > 0 {
			s += "."
		}
		s += p.String()
	}
	return s
}

// ownProperties gives the function made a host function's own properties.
func ownProperties(vm *VM, made Value, props []HostEntry, label string, pl place, depth uint64) error {
	id, _ := made.AsObj()
	for i := range props {
		p := &props[i]
		v, err := fromHost(vm, &p.Value, label, pl.child(p.Key), depth+1)
		if err != nil {
			return err
		}
		vm.DefineProp(id, vm.Atoms.Intern(p.Key), v, PropDefault)
	}
	return nil
}

// errorFields gives the error id a host error's cause and own fields.
func errorFields(vm *VM, id ID, hv *HostValue, label string, depth uint64) error {
	if hv.Kind == HostError && hv.ErrName != "" {
		if _, std := vm.Realm.ErrorProtos[hv.ErrName]; !std {
			vm.DefineProp(id, vm.Names.Name, vm.NewString(hv.ErrName), PropHidden)
		}
	}
	if hv.Cause != nil {
		v, err := fromHost(vm, hv.Cause, label, place{}, depth+1)
		if err != nil {
			return err
		}
		vm.DefineProp(id, vm.Atoms.Intern("cause"), v, PropHidden)
	}
	for i := range hv.Entries {
		e := &hv.Entries[i]
		if uncrossed[e.Key] {
			continue
		}
		v, err := fromHost(vm, &e.Value, label, place{}, depth+1)
		if err != nil {
			return err
		}
		vm.DefineProp(id, vm.Atoms.Intern(e.Key), v, PropDefault)
	}
	return nil
}

// newUint8Array makes a Uint8Array over a new ArrayBuffer holding a copy of data.
func newUint8Array(vm *VM, data []byte) Value {
	// Find the ArrayBuffer prototype and create the buffer holding a copy of the data.
	bufProto, ok := globalProto(vm, "ArrayBuffer")
	if !ok {
		bufProto = vm.Realm.ObjectProto
	}
	b := NewObj(KindArrayBuffer, bufProto)
	b.Buffer = &ArrayBuffer{Data: append([]byte{}, data...), MaxLen: -1}
	buf := vm.Alloc(b)

	// Find the Uint8Array prototype and clamp the length a view can address.
	proto, ok := globalProto(vm, "Uint8Array")
	if !ok {
		proto = vm.Realm.ObjectProto
	}
	length := len(data)
	if length > math.MaxUint32 {
		length = math.MaxUint32
	}

	// Create the view over the buffer.
	t := NewObj(KindTypedArray, proto)
	t.View = &TypedArray{Buffer: buf, Elem: ElemUint8, Length: uint32(length)}
	return ObjValue(vm.Alloc(t))
}

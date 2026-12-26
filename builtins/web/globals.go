package web

import (
	"crypto/rand"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/vm"
)

// cloneDepth bounds structuredClone's recursion. psychoscript recurses on its
// native stack until the run's stack budget is spent, which a nest of plain
// objects reaches between 1200 and 1300 levels; this fixed depth stands in
// for that budget.
const cloneDepth = 1250

// setupGlobals installs crypto and structuredClone, as psychoscript's
// web::setup_globals does.
func setupGlobals(m *vm.VM) {
	// Build crypto, record it for its class tag, then install the globals.
	crypto := m.NewObject()
	defineMethods(m, crypto, []methodSpec{
		{"randomUUID", 0, cryptoRandomUUID},
		{"getRandomValues", 1, cryptoGetRandomValues},
	})
	m.Realm.CryptoObj = crypto
	m.Global("crypto", vm.ObjVal(crypto))
	m.Global("structuredClone", m.NativeFunction("structuredClone", 1, structuredClone, vm.Undef()))
}

const uuidHexDigits = "0123456789abcdef"

// cryptoRandomUUID is crypto.randomUUID(): a version 4 UUID.
func cryptoRandomUUID(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	// Draw 16 bytes on the stack, then set the version and variant bits.
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return vm.Undef(), m.Throw(m.ErrorValue(err))
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80

	// Format the hex digits 8-4-4-4-12 directly into a stack buffer.
	var out [36]byte
	pos := 0
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out[pos] = '-'
			pos++
		}
		out[pos] = uuidHexDigits[v>>4]
		out[pos+1] = uuidHexDigits[v&0x0f]
		pos += 2
	}
	return m.ASCIIBytesVal(out[:]), nil
}

// cryptoGetRandomValues is crypto.getRandomValues(view): it fills any
// integer typed array with random bytes and returns it.
func cryptoGetRandomValues(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Refuse float arrays and anything that is not a typed array.
	target := vm.Arg(args, 0)
	view, ok := jsbytes.AsTyped(m, target)
	if !ok || view.Elem == jsbytes.ElemF16 || view.Elem == jsbytes.ElemF32 || view.Elem == jsbytes.ElemF64 {
		expected := "a Uint8Array"
		if ok {
			expected = "an integer typed array"
		}
		return vm.Undef(), m.ThrowTypeError("crypto.getRandomValues expects " + expected + ", received " + m.DescribeValue(target) + ".")
	}

	// Fill the view's bytes directly without an intermediate slice.
	if _, err := rand.Read(view.DataMut(m)); err != nil {
		return vm.Undef(), m.Throw(m.ErrorValue(err))
	}
	return target, nil
}

// structuredClone is structuredClone(value), ported from psychoscript's
// structured_clone and clone_value.
func structuredClone(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	if len(args) == 0 {
		return vm.Undef(), m.ThrowTypeError("structuredClone requires 1 argument")
	}
	v := args[0]
	switch v.Kind {
	case vm.KindObj, vm.KindSym:
	default:
		return v, nil
	}
	c := cloner{m: m}
	return c.clone(v, 0)
}

// cloner copies one structuredClone argument. memo maps each object already
// copied to its copy, so shared and circular references stay shared.
type cloner struct {
	m    *vm.VM
	memo map[vm.ID]vm.ID
}

// cloneError is the TypeError for a value structuredClone cannot copy.
func (c *cloner) cloneError(v vm.Value) error {
	return c.m.ThrowTypeError("DataCloneError: " + c.m.DescribeValue(v) + " could not be cloned.")
}

// remember records copy as the copy of id and returns it as a value.
func (c *cloner) remember(id vm.ID, copy vm.Value) vm.Value {
	if c.memo == nil {
		c.memo = make(map[vm.ID]vm.ID)
	}
	c.memo[id] = copy.Obj()
	return copy
}

// clone copies v at nesting depth depth: primitives as they are, symbols
// refused, and each object kind as psychoscript's clone_value plans it.
func (c *cloner) clone(v vm.Value, depth int) (vm.Value, error) {
	// Return primitives, refuse symbols, and reuse an earlier copy.
	m := c.m
	switch v.Kind {
	case vm.KindSym:
		return vm.Undef(), c.cloneError(v)
	case vm.KindObj:
	default:
		return v, nil
	}
	id := v.Obj()
	if copy, ok := c.memo[id]; ok {
		return vm.ObjVal(copy), nil
	}
	if depth >= cloneDepth {
		return vm.Undef(), m.ThrowRangeError("Maximum call stack size exceeded")
	}

	// Copy by kind; a payload that clones itself (a RegExp) goes first.
	obj := m.Obj(id)
	if cl, ok := obj.Data().(vm.Cloned); ok {
		return c.remember(id, cl.JSClone(m)), nil
	}
	switch obj.Kind {
	case vm.ObjMap, vm.ObjSet:
		return c.cloneTable(id, obj.Kind == vm.ObjSet, depth)
	case vm.ObjWrapper:
		if prim := m.Unwrap(v); prim.Kind != vm.KindSym {
			return c.remember(id, m.Wrap(prim)), nil
		}
	case vm.ObjDate:
		return c.remember(id, m.NewDate(m.DateOf(v).Time)), nil
	case vm.ObjBytes:
		return c.cloneBytes(id, depth)
	case vm.ObjError:
		return c.cloneErrorObj(id, depth)
	case vm.ObjArray:
		return c.cloneArray(id, depth)
	case vm.ObjOrdinary, vm.ObjArguments, vm.ObjDecoder:
		return c.cloneFields(id, c.remember(id, vm.ObjVal(m.NewObject())), depth)
	}
	return vm.Undef(), c.cloneError(v)
}

// cloneTable copies a Map's entries or a Set's values into a new Map or Set.
func (c *cloner) cloneTable(id vm.ID, isSet bool, depth int) (vm.Value, error) {
	// Allocate the copy first, so a cycle through it finds it.
	m := c.m
	proto, kind := m.Realm.MapProto, vm.ObjMap
	if isSet {
		proto, kind = m.Realm.SetProto, vm.ObjSet
	}
	tbl := &vm.OrderedMap{}
	copy := c.remember(id, vm.ObjVal(m.Alloc(vm.Obj{Proto: proto, Kind: kind, Payload: tbl})))

	// Copy each entry as it is now.
	for _, e := range m.Obj(id).Table().LiveEntries() {
		k, err := c.clone(e.Key, depth+1)
		if err != nil {
			return vm.Undef(), err
		}
		val := vm.Undef()
		if !isSet {
			if val, err = c.clone(e.Val, depth+1); err != nil {
				return vm.Undef(), err
			}
		}
		tbl.Set(m.MapKey(k), k, val)
	}
	return copy, nil
}

// cloneBytes copies a typed array or ArrayBuffer into new storage of the same
// kind, and a DataView as a view at the same place over a copy of its whole
// buffer.
func (c *cloner) cloneBytes(id vm.ID, depth int) (vm.Value, error) {
	// Copy plain storage whole.
	m := c.m
	b := jsbytes.BytesRef(m, id)
	if b.Elem != jsbytes.ElemDataView {
		return c.remember(id, jsbytes.NewTyped(m, b.ToVec(m), b.Elem)), nil
	}
	buffer, err := c.clone(vm.ObjVal(jsbytes.ArrayBufferOf(m, id)), depth+1)
	if err != nil {
		return vm.Undef(), err
	}

	// Place the same view over the copied buffer.
	b.Store = jsbytes.BytesRef(m, buffer.Obj()).Store
	return c.remember(id, jsbytes.ViewValue(m, b)), nil
}

// cloneErrorObj copies an error: the prototype its name picks, its message
// as text, and its own cause.
func (c *cloner) cloneErrorObj(id vm.ID, depth int) (vm.Value, error) {
	// Pick the prototype by name, then allocate the copy.
	m := c.m
	proto, err := c.errorProto(id)
	if err != nil {
		return vm.Undef(), err
	}
	copy := m.Alloc(vm.NewObj(proto, vm.ObjError))
	c.remember(id, vm.ObjVal(copy))

	// Copy the message as text and the cause as a clone.
	msg, err := m.BuiltinRead(id, m.Names.Message)
	if err != nil {
		return vm.Undef(), err
	}
	if msg.Kind != vm.KindUndef {
		text, err := builtinString(m, msg)
		if err != nil {
			return vm.Undef(), err
		}
		m.DefineHidden(copy, m.Names.Message, m.StrVal(text))
	}
	if m.HasOwn(id, m.Names.Cause) {
		raw, err := m.BuiltinRead(id, m.Names.Cause)
		if err != nil {
			return vm.Undef(), err
		}
		cause, err := c.clone(raw, depth+1)
		if err != nil {
			return vm.Undef(), err
		}
		m.DefineHidden(copy, m.Names.Cause, cause)
	}
	return vm.ObjVal(copy), nil
}

// errorProto is the prototype for a copy of error id, chosen by its name as
// psychoscript chooses it; any other name gives Error.prototype.
func (c *cloner) errorProto(id vm.ID) (vm.ID, error) {
	// Only a string name picks a narrower prototype.
	m := c.m
	name, err := m.BuiltinRead(id, m.Names.Name)
	if err != nil || name.Kind != vm.KindStr {
		return m.Realm.ErrorProto, err
	}
	return ErrorProto(m, m.Text(name.Str())), nil
}

// ErrorProto is the prototype of the standard error class name, as
// psychoscript's error_proto chooses it for a copy or a host error; any other
// name gives Error.prototype.
func ErrorProto(m *vm.VM, name string) vm.ID {
	r := &m.Realm
	switch name {
	case "TypeError":
		return r.TypeErrorProto
	case "RangeError":
		return r.RangeErrorProto
	case "SyntaxError":
		return r.SyntaxErrorProto
	case "ReferenceError":
		return r.ReferenceErrorProto
	case "URIError":
		return r.URIErrorProto
	case "AggregateError":
		return r.AggregateErrorProto
	case "EvalError":
		if ctor := m.GetGlobal("EvalError"); ctor.Kind == vm.KindObj {
			if p := m.GetObj(ctor.Obj(), m.Names.Prototype); p.Kind == vm.KindObj {
				return p.Obj()
			}
		}
	}
	return r.ErrorProto
}

// cloneArray copies an array: the same length with the same holes, and its
// own enumerable entries cloned.
func (c *cloner) cloneArray(id vm.ID, depth int) (vm.Value, error) {
	m := c.m
	items := make([]vm.Value, len(m.Obj(id).Items))
	for i := range items {
		items[i] = vm.UninitVal()
	}
	return c.cloneFields(id, c.remember(id, m.NewArray(items)), depth)
}

// cloneFields reads every own enumerable string-keyed entry of id, refusing
// program getters, then defines a clone of each on copy, which clone just
// allocated as an ordinary object or array.
func (c *cloner) cloneFields(id vm.ID, copy vm.Value, depth int) (vm.Value, error) {
	// Read all the entries before copying any. An own data slot is its value;
	// only an accessor needs the getter check and a full read.
	m := c.m
	var kbuf [8]vm.Atom
	var vbuf [8]vm.Value
	keys := m.AppendOwnKeys(kbuf[:0], id)
	vals := vbuf[:0]
	for _, k := range keys {
		if s, ok := m.OwnSlot(id, k); ok && !s.Accessor {
			vals = append(vals, s.Value)
			continue
		}

		// A built-in cannot call a program getter, as psychoscript refuses.
		if m.ProgramGetter(id, k) {
			return vm.Undef(), m.UnreachableAccessor(k)
		}
		val, err := m.Get(id, k)
		if err != nil {
			return vm.Undef(), err
		}
		vals = append(vals, val)
	}

	// Define the clones in order.
	for i, k := range keys {
		val, err := c.clone(vals[i], depth+1)
		if err != nil {
			return vm.Undef(), err
		}
		if err := m.DefineFresh(copy.Obj(), k, val); err != nil {
			return vm.Undef(), err
		}
	}
	return copy, nil
}

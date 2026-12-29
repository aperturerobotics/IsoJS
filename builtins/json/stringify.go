package json

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/builtins/bigint"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// This file ports psychoscript's JSON.stringify (convert.rs: stringify and
// enter_stringify, translated first in convert/stringify.go). psychoscript
// runs a plain walk when it can and restarts on its general walk when the
// value needs program code: a replacer, a toJSON other than a built-in one,
// a getter, a BigInt with a toJSON, a promise, or many shared references.
// The two walks bound nesting differently, so both are kept: the plain walk
// at valueDepth and the general walk at walkDepth.

const (
	// valueDepth bounds nesting on the plain walk.
	valueDepth = jsvm.DefaultValueDepth
	// walkDepth bounds nesting on the general walk.
	walkDepth = jsvm.WalkDepth
	// maxRevisits is how many repeat visits of shared objects the plain walk
	// allows before restarting on the general walk.
	maxRevisits = 2048
)

// options are JSON.stringify's replacer and space arguments.
type options struct {
	// indent is the gap one nesting level adds, at most ten units.
	indent string
	// replacer is a replacer function, or undefined.
	replacer jsvm.Value
	// allow lists the keys a replacer array picks, or is nil.
	allow []jsvm.Atom
}

// walker serializes one value. A call borrows one from walkers, which keeps
// its buffers for the next call; everything else is set per walk.
type walker struct {
	walk
	// out collects the text.
	out textBuf
	// stack holds the arrays and objects being serialized, to find cycles.
	stack []jsvm.Id
	// scratch stacks the entries of the objects being written. writeFields
	// takes a mark, entries appends above it, and writeFields truncates back
	// once the object is written; a nested object appends above its parent's
	// entries, so the parent's view of them stays intact.
	scratch []entry
	// seen holds the objects the plain walk visited.
	seen jsvm.IdSet
}

// walk is the state of one walk, which starts from its zero value.
type walk struct {
	// v reads the value being serialized.
	v *jsvm.Vm
	// opts are the call's options.
	opts options
	// indentBuf caches repeated copies of opts.indent across nested objects.
	indentBuf string
	// general marks the general walk, which runs program code.
	general bool
	// restart is set on the plain walk when the general walk must run instead.
	restart bool
	// revisits counts the plain walk's repeat visits of shared objects.
	revisits int
	// protos caches the toJSON lookups of the last two prototype chains
	// findToJSON read, since a walk usually alternates between objects and
	// arrays; protoNext is the entry the next miss replaces. The plain walk
	// runs no program code, so a chain stays as read until a built-in toJSON
	// runs, which clears protoOK and with it both entries.
	protos    [2]protoToJSON
	protoNext int
	protoOK   bool
	// keys finds the quoted text and colon already written for member keys,
	// by atom, so records of one shape quote each key once per call. It
	// lives for one walk, so an atom never outlives the table it names.
	keys [quotedKeyLen]quotedKey
	// shapes caches per-shape key classification (whether a shape contains
	// toJSON or any symbol/index-like key) so repeat records skip per-key
	// string table lookups on the plain walk.
	shapes [jsonShapeLen]jsonShape
}

// jsonShapeLen is the number of entries in walk.shapes, a power of two.
const jsonShapeLen = 32

// jsonShape caches key-sequence facts for one nonzero PropTable.Shape.
// Because a nonzero Shape fixes the key sequence (while flags and accessors
// may still vary per object), key-only checks are invariant across hits.
type jsonShape struct {
	// shape is the cached PropTable.Shape, or 0 for an empty slot.
	shape uint32
	// hasToJSON reports whether the shape includes the "toJSON" key.
	hasToJSON bool
	// hasSpecialKey reports whether any key is a symbol or starts with a digit.
	hasSpecialKey bool
}

// shapeInfo returns the cached key classification for obj's nonzero Shape,
// computing and storing it on a miss.
func (w *walker) shapeInfo(obj *jsvm.Obj) (hasToJSON, hasSpecialKey, ok bool) {
	// Only nonzero shapes fix the key sequence; return immediately on a cache hit.
	sh := obj.Props.Shape
	if sh == 0 {
		return false, false, false
	}
	e := &w.shapes[sh&(jsonShapeLen-1)]
	if e.shape == sh {
		return e.hasToJSON, e.hasSpecialKey, true
	}

	// Classify the shape's keys once and store the result in the direct-mapped cache.
	toJSON := w.v.Names.ToJSON
	var hasTJ, hasSpec bool
	list := obj.Props.List
	for i := range list {
		k := list[i].Key
		if k == toJSON {
			hasTJ = true
		}
		if w.v.Atoms.IsSymbol(k) || mayBeIndex(w.v.Atoms.Text(k)) {
			hasSpec = true
		}
	}
	*e = jsonShape{shape: sh, hasToJSON: hasTJ, hasSpecialKey: hasSpec}
	return hasTJ, hasSpec, true
}

// scratchMax is the most entries, and stack ids, a pooled walker keeps room
// for, so one wide object pins no memory.
const scratchMax = 1 << 12

// walkers keeps walkers between JSON.stringify calls, so a call writes into
// the last call's storage and allocates only its text, once, at its exact
// size. A result reads only the bytes its own call wrote, and the entries
// and ids left behind hold no Go pointers and are never read, so walks of
// different Vms share no values.
var walkers = sync.Pool{New: func() any { return new(walker) }}

// begin readies w to walk from the start with its buffers empty.
func (w *walker) begin(v *jsvm.Vm, opts options, general bool) {
	w.walk = walk{v: v, opts: opts, general: general}
	w.out.b, w.stack, w.scratch = w.out.b[:0], w.stack[:0], w.scratch[:0]
}

// release drops the call's references and any storage too large to keep,
// and returns w to walkers.
func (w *walker) release() {
	// Drop the call's references.
	w.walk = walk{}
	w.seen.Reset()

	// Keep the buffers that are of an ordinary size.
	if cap(w.out.b) > doubleLimit {
		w.out.b = nil
	}
	if cap(w.scratch) > scratchMax {
		w.scratch = nil
	}
	if cap(w.stack) > scratchMax {
		w.stack = nil
	}
	walkers.Put(w)
}

// quotedKeyLen is the number of keys walker.keys holds, a power of two.
const quotedKeyLen = 32

// quotedKey is a member key's atom and where the output holds its text as
// writeKey wrote it: a walk only appends, so the text stays there. A zero
// entry, whose text is empty, matches nothing.
type quotedKey struct {
	atom       jsvm.Atom
	start, end int
}

// writeKey writes member key a, quoted, and the colon after it. The first
// write of a key in a walk quotes it and notes in w.keys where it went; a
// later one copies it from there.
func (w *walker) writeKey(a jsvm.Atom) {
	// A hit copies the text already written.
	e := &w.keys[a%quotedKeyLen]
	if e.end != 0 && e.atom == a {
		w.out.WriteString(w.out.String()[e.start:e.end])
		return
	}

	// A miss quotes the key and notes where.
	start := w.out.Len()
	writeString(&w.out, w.v.Atoms.Text(a))
	w.out.WriteByte(':')
	*e = quotedKey{atom: a, start: start, end: w.out.Len()}
}

// protoToJSON is the toJSON that the chain starting at id answers: f, or
// accessor when the first toJSON found is an accessor. A zero entry, whose id
// no object's prototype holds, matches nothing.
type protoToJSON struct {
	id       jsvm.Id
	f        jsvm.Value
	accessor bool
	set      bool
}

// stringify serializes val, returning undefined when it has no JSON form.
func stringify(v *jsvm.Vm, val jsvm.Value, opts options) (jsvm.Value, error) {
	// Borrow a walker for the call; the result copies the text out.
	w := walkers.Get().(*walker)
	defer w.release()

	// The plain walk runs first unless a replacer needs the general one.
	if opts.replacer.Kind == jsvm.KindUndef && opts.allow == nil {
		w.begin(v, opts, false)
		written, err := w.write(jsvm.NullValue(), rootKey(v), val)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		if !w.restart {
			return w.result(written)
		}
	}

	// The general walk is psychoscript's internal walk, entered after the
	// call for its $vmJsonVisitor, the root visit generator and its first
	// next; it starts from a holder object {"": val} and ends as a bytecode
	// built-in.
	v.Fuel(jsvm.NativeFuel + 2*jsvm.FnFuel + jsvm.NativeFuel)
	v.ProgramReads()

	// Walk from the holder, as program code reads its getters.
	holder := v.NewObject()
	v.Define(holder, v.Atoms.Intern(""), val)
	w.begin(v, opts, true)
	written, err := w.write(jsvm.ObjValue(holder), rootKey(v), val)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	v.BytecodeBuiltin()
	return w.result(written)
}

// memberKey names where a value sits in its holder: an object member's key
// atom, or an array element's index when index is not negative. Only toJSON
// and a replacer see the key, so the walk builds its string value then and
// never for an array element the plain walk writes directly.
type memberKey struct {
	// atom is an object member's key.
	atom jsvm.Atom
	// index is an array element's index, or -1 for an object member.
	index int
}

// rootKey is the root's key, the empty string.
func rootKey(v *jsvm.Vm) memberKey { return memberKey{atom: v.Atoms.Intern(""), index: -1} }

// value returns the key as the string value toJSON and a replacer receive.
func (k memberKey) value(v *jsvm.Vm) jsvm.Value {
	if k.index < 0 {
		return v.AtomVal(k.atom)
	}
	return v.StrVal(strconv.Itoa(k.index))
}

// result returns the text written, or undefined when nothing was.
func (w *walker) result(written bool) (jsvm.Value, error) {
	if !written {
		return jsvm.UndefValue(), nil
	}
	if w.out.Len() > jsvm.MaxStringLen {
		return jsvm.UndefValue(), w.v.ThrowRangeError("Invalid string length")
	}
	return w.v.StrValCopy(w.out.String()), nil
}

// write serializes val, held under key by holder, and reports whether it
// wrote anything: undefined, functions and symbols write nothing.
func (w *walker) write(holder jsvm.Value, key memberKey, val jsvm.Value) (bool, error) {
	val, ok, err := w.prepare(holder, key, val)
	if err != nil || w.restart || !ok {
		return false, err
	}
	return true, w.emit(val)
}

// prepare applies toJSON and the replacer to val, held under key by holder,
// and reports whether the result has a JSON form, so a member without one is
// skipped before its key is written.
func (w *walker) prepare(holder jsvm.Value, key memberKey, val jsvm.Value) (jsvm.Value, bool, error) {
	// Each walk has its own nesting bound.
	limit := valueDepth
	if w.general {
		limit = walkDepth
	}
	if len(w.stack) > limit {
		return val, false, w.v.ThrowRangeError("Value exceeds the maximum depth of " + strconv.Itoa(limit) + ".")
	}

	// A promise is a missing await, refused before toJSON and the replacer
	// see it; then they may replace the value.
	if val.Kind == jsvm.KindObj && w.v.Heap.Get(val.Obj()).Kind == jsvm.ObjPromise {
		return val, false, w.v.Throw(w.v.InvalidData("JSON.stringify received an un-awaited Promise; await it first - e.g. `const result = await load(...)`."))
	}
	val, err := w.transform(holder, key, val)
	if err != nil || w.restart {
		return val, false, err
	}
	if val, err = unwrap(w.v, val); err != nil {
		return val, false, err
	}

	// Undefined and functions have no JSON form.
	switch val.Kind {
	case jsvm.KindUndef:
		return val, false, nil
	case jsvm.KindObj:
		return val, !w.v.IsCallable(val) && !w.formOmitted(val), nil
	}
	return val, true, nil
}

// unwrap is the primitive JSON.stringify reads a wrapper object as: a Number
// or String wrapper converts through its methods, and a Boolean or BigInt one
// gives what it wraps. Any other value is itself.
func unwrap(v *jsvm.Vm, val jsvm.Value) (jsvm.Value, error) {
	switch prim := v.Unwrap(val); prim.Kind {
	case jsvm.KindNum:
		n, err := v.ToNumber(val)
		return jsvm.NumValue(n), err
	case jsvm.KindStr:
		if val.Kind == jsvm.KindStr {
			return val, nil
		}
		s, err := v.ToString(val)
		return v.StrVal(s), err
	case jsvm.KindBool, jsvm.KindBig:
		return prim, nil
	}
	return val, nil
}

// formOmitted reports whether val gives itself a JSON form that psychoscript
// writes as nothing. psychoscript writes a Headers' entries record on a
// fresh native walk, which gives up, and the Headers with it, when the
// record would run program code: a program getter for toJSON, or a
// callable toJSON not built in. The record is an ordinary object whose
// prototype is Object.prototype and whose keys are lowercased header
// names, never "toJSON", so its toJSON is Object.prototype's. One chain
// read per Headers value, none for other objects.
func (w *walker) formOmitted(val jsvm.Value) bool {
	// Only a value with a form of its own has a record to write.
	if _, ok := w.v.Heap.Get(val.Obj()).Data().(jsvm.JSONValued); !ok {
		return false
	}

	// Read the record's toJSON as the reference's walk would meet it.
	proto := w.v.Realm.ObjectProto
	if w.v.ProgramGetter(proto, w.v.Names.ToJSON) {
		return true
	}
	e := w.readProtoToJSON(proto)
	return !e.accessor && w.v.IsCallable(e.f) && w.v.Heap.Get(e.f.Obj()).Kind != jsvm.ObjNative
}

// emit writes a value prepare accepted: objects serialize their members and
// primitives write themselves.
func (w *walker) emit(val jsvm.Value) error {
	if val.Kind != jsvm.KindObj {
		return w.writePrimitive(val)
	}
	if j, ok := w.v.Heap.Get(val.Obj()).Data().(jsvm.JSONValued); ok {
		return w.emitOwnForm(j.JSONValue(w.v))
	}
	return w.writeObj(val.Obj())
}

// emitOwnForm writes form, the JSON form a host object such as Headers
// gives itself. As in psychoscript, the replacer function does not reach
// inside it, though a property list still picks among its members.
func (w *walker) emitOwnForm(form jsvm.Value) error {
	saved := w.opts.replacer
	w.opts.replacer = jsvm.UndefValue()
	defer func() { w.opts.replacer = saved }()
	return w.emit(form)
}

// transform applies toJSON and the replacer to val. On the plain walk it
// sets restart instead when either would run program code.
func (w *walker) transform(holder jsvm.Value, key memberKey, val jsvm.Value) (jsvm.Value, error) {
	// The plain walk has found val's toJSON while checking it needs no
	// program code; a value needing program code sends it to the general walk.
	if !w.general {
		general, f := w.needsGeneral(val)
		if general {
			w.restart = true
			return val, nil
		}
		if !w.v.IsCallable(f) {
			return val, nil
		}
		w.protoOK = false
		return w.v.Invoke(f, val, []jsvm.Value{key.value(w.v)})
	}

	// toJSON replaces the value, and then the replacer does, each called as
	// the reference's bytecode calls it.
	val, err := w.applyToJSON(key, val)
	if err != nil || w.opts.replacer.Kind == jsvm.KindUndef {
		return val, err
	}
	return w.v.InvokeCounted(w.opts.replacer, holder, []jsvm.Value{key.value(w.v), val})
}

// needsGeneral reports whether the plain walk cannot serialize val: it would
// run a getter or a program's toJSON, or it revisits shared objects too often.
// Otherwise it returns the toJSON the plain walk calls on val, a built-in one,
// or undefined.
func (w *walker) needsGeneral(val jsvm.Value) (bool, jsvm.Value) {
	// A BigInt has a JSON form only through a toJSON on its prototype.
	none := jsvm.UndefValue()
	if val.Kind == jsvm.KindBig {
		if bigint.HasToJSON(w.v) {
			return true, none
		}
		f, accessor := w.findToJSON(w.v.Realm.BigIntProto)
		return accessor || w.v.IsCallable(f), none
	}
	if val.Kind != jsvm.KindObj {
		return false, none
	}

	// Promises, proxies, wrappers, which convert by their methods, and
	// objects revisited too often need the general walk.
	id := val.Obj()
	obj := w.v.Heap.Get(id)
	if obj.Kind == jsvm.ObjPromise || obj.Kind == jsvm.ObjProxy || obj.Kind == jsvm.ObjWrapper || w.revisited(id) {
		return true, none
	}

	// Inspect own properties for accessors and any own toJSON property.
	var own *jsvm.Prop
	var accessor bool
	if len(obj.Props.List) > 0 {
		if hasTJ, _, ok := w.shapeInfo(obj); ok && !hasTJ {
			accessor = hasAccessorProp(obj)
		} else {
			own, accessor = ownToJSON(obj, w.v.Names.ToJSON)
		}
	}
	if accessor {
		return true, none
	}

	// Resolve toJSON along the prototype chain and reject non-native hooks.
	f, accessor := w.chainToJSON(obj, own)
	if accessor {
		return true, none
	}
	if obj.Kind == jsvm.ObjError && (w.generalPart(id, w.v.Names.Name) || w.generalPart(id, w.v.Names.Message)) {
		return true, none
	}
	if skipsToJSON(obj.Kind) || !w.v.IsCallable(f) {
		return false, none
	}
	return w.v.Heap.Get(f.Obj()).Kind != jsvm.ObjNative, f
}

// findToJSON returns the toJSON data property on id's chain, or reports that
// the first one found is an accessor. It reads the chain as Vm.Get does for
// "toJSON", which no array, typed array or function answers virtually, so one
// walk serves both the getter check and the read.
func (w *walker) findToJSON(id jsvm.Id) (jsvm.Value, bool) {
	obj := w.v.Heap.Get(id)
	p, _ := obj.Props.Get(w.v.Names.ToJSON)
	return w.chainToJSON(obj, p)
}

// chainToJSON finishes findToJSON for obj given own, obj's own toJSON
// property or nil.
func (w *walker) chainToJSON(obj *jsvm.Obj, own *jsvm.Prop) (jsvm.Value, bool) {
	// The object's own toJSON comes first.
	if own != nil {
		if own.IsAccessor() {
			return jsvm.UndefValue(), true
		}
		return own.Value, false
	}

	// Its prototype chain is usually one of the last two read.
	if !w.protoOK {
		w.protos, w.protoOK = [2]protoToJSON{}, true
	}
	e := &w.protos[0]
	if !e.set || e.id != obj.Proto {
		e = &w.protos[1]
	}
	if !e.set || e.id != obj.Proto {
		e = &w.protos[w.protoNext]
		w.protoNext ^= 1
		*e = w.readProtoToJSON(obj.Proto)
	}
	if e.accessor {
		return jsvm.UndefValue(), true
	}
	return e.f, false
}

// readProtoToJSON walks the chain from id to the first toJSON property.
func (w *walker) readProtoToJSON(id jsvm.Id) protoToJSON {
	e := protoToJSON{id: id, f: jsvm.UndefValue(), set: true}
	for cur := id; cur != jsvm.NoID; cur = w.v.Heap.Get(cur).Proto {
		if p, ok := w.v.Heap.Get(cur).Props.Get(w.v.Names.ToJSON); ok {
			if p.IsAccessor() {
				e.accessor = true
			} else {
				e.f = p.Value
			}
			break
		}
	}
	return e
}

// revisited records a plain walk visit of id and reports whether shared
// objects were visited again too many times. Functions are never counted.
func (w *walker) revisited(id jsvm.Id) bool {
	if w.seen.Add(id) {
		return false
	}
	if w.v.IsCallable(jsvm.ObjValue(id)) {
		return false
	}
	w.revisits++
	return w.revisits >= maxRevisits
}

// hasAccessorProp reports whether any own property of obj is an accessor.
func hasAccessorProp(obj *jsvm.Obj) bool {
	list := obj.Props.List
	for i := range list {
		if list[i].IsAccessor() {
			return true
		}
	}
	return false
}

// ownToJSON reports whether obj has an accessor property and otherwise
// returns its own key property or nil, reading the property list once
// where the plain walk read it for each question.
func ownToJSON(obj *jsvm.Obj, key jsvm.Atom) (*jsvm.Prop, bool) {
	// Every entry is read for the accessor check anyway, so the key
	// comparison rides along instead of probing the index.
	var own *jsvm.Prop
	list := obj.Props.List
	for i := range list {
		if list[i].IsAccessor() {
			return nil, true
		}
		if list[i].Key == key {
			own = &list[i]
		}
	}
	return own, false
}

// generalPart reports whether an error's part under key needs the general
// walk: it resolves on id's chain to an accessor, or to an object whose
// conversion could run program code. psychoscript's write_head_obj_slow
// restarts on its internal walk in both cases (convert.rs 694-700,
// error_has_object_part), which writes the part as the value it is.
func (w *walker) generalPart(id jsvm.Id, key jsvm.Atom) bool {
	for cur := id; cur != jsvm.NoID; cur = w.v.Heap.Get(cur).Proto {
		if p, ok := w.v.Heap.Get(cur).Props.Get(key); ok {
			return p.IsAccessor() || p.Value.Kind == jsvm.KindObj
		}
	}
	return false
}

// skipsToJSON reports whether objects of kind never have toJSON called:
// functions, promises and module namespaces.
func skipsToJSON(kind jsvm.ObjKind) bool {
	switch kind {
	case jsvm.ObjPromise, jsvm.ObjClosure, jsvm.ObjNative, jsvm.ObjBound, jsvm.ObjNamespace:
		return true
	}
	return false
}

// applyToJSON calls val's toJSON with key when it has one. A BigInt's
// toJSON comes from BigInt.prototype.
func (w *walker) applyToJSON(key memberKey, val jsvm.Value) (jsvm.Value, error) {
	// Find toJSON on the object, or on BigInt.prototype for a BigInt.
	var f jsvm.Value
	var err error
	switch {
	case val.Kind == jsvm.KindObj && !skipsToJSON(w.v.Heap.Get(val.Obj()).Kind):
		f, err = w.v.Get(val.Obj(), w.v.Names.ToJSON)
	case val.Kind == jsvm.KindBig && w.v.Realm.BigIntProto != jsvm.NoID:
		f, err = w.v.Get(w.v.Realm.BigIntProto, w.v.Names.ToJSON)
	default:
		return val, nil
	}

	// Call it when it is a function, counted.
	if err != nil || !w.v.IsCallable(f) {
		return val, err
	}
	return w.v.InvokeCounted(f, val, []jsvm.Value{key.value(w.v)})
}

// plainPrimitive reports whether the plain walk writes val as it is: a
// primitive other than undefined, which has no JSON form, and a BigInt,
// whose toJSON lives on its prototype. prepare would pass such a value
// through unchanged, since only objects run toJSON or reach the promise
// check, so the caller writes it with writePrimitive, which fails only past
// the length bound, and skips prepare. The depth check prepare makes still applies: the
// stack is one deeper than the members' holder, so past the bound prepare
// runs and throws.
func (w *walker) plainPrimitive(val jsvm.Value) bool {
	switch val.Kind {
	case jsvm.KindObj, jsvm.KindBig, jsvm.KindUndef:
		return false
	}
	return !w.general && len(w.stack) <= valueDepth
}

// writePrimitive writes a primitive's JSON form.
func (w *walker) writePrimitive(val jsvm.Value) error {
	switch val.Kind {
	case jsvm.KindNull:
		w.out.WriteString("null")
	case jsvm.KindBool:
		w.out.WriteString(strconv.FormatBool(val.Bool))
	case jsvm.KindNum:
		writeNumber(&w.out, val.Num)
	case jsvm.KindStr:
		writeString(&w.out, w.v.Text(val.Str()))
	case jsvm.KindBig:
		return bigint.JSONError(w.v, false)
	case jsvm.KindSym:
		// psychoscript's walk takes a symbol for an object with no fields.
		w.out.WriteString("{}")
	}

	// Like psychoscript, stop at the first value past the bound rather
	// than build the whole text: the walk never holds more than the bound
	// plus one value.
	if w.out.Len() > jsvm.MaxStringLen {
		return w.v.ThrowRangeError("Invalid string length")
	}
	return nil
}

// writeObj writes an array or object. A cycle throws.
func (w *walker) writeObj(id jsvm.Id) error {
	// A cycle has no JSON form.
	if slices.Contains(w.stack, id) {
		return w.v.ThrowTypeError("Converting circular structure to JSON.")
	}

	// Serialize the members one level deeper, popping w.stack explicitly on exit.
	w.stack = append(w.stack, id)

	// Without an indent both gaps are empty, the usual case, so build them
	// only when one is set.
	var gap, inner string
	if unit := len(w.opts.indent); unit > 0 {
		depth := len(w.stack)
		need := depth * unit
		if len(w.indentBuf) < need {
			w.indentBuf = strings.Repeat(w.opts.indent, depth)
		}
		gap = w.indentBuf[:need-unit]
		inner = w.indentBuf[:need]
	}

	// A Proxy is written as the record its traps give.
	if w.v.Heap.Get(id).Kind == jsvm.ObjProxy {
		record, err := w.v.ProxyRecord(id)
		if err != nil {
			w.stack = w.stack[:len(w.stack)-1]
			return err
		}
		id = record.Obj()
	}
	var err error
	if w.v.Heap.Get(id).Kind == jsvm.ObjArray {
		err = w.writeArray(id, gap, inner)
	} else {
		err = w.writeFields(id, gap, inner)
	}
	w.stack = w.stack[:len(w.stack)-1]
	return err
}

// writeArray writes an array's elements, with null for an element that has
// no JSON form.
func (w *walker) writeArray(id jsvm.Id, gap, inner string) error {
	// A sparse array is made dense first, which fails past the largest
	// array; an empty array is [] at any indent.
	if err := w.v.Densify(id); err != nil {
		return err
	}
	n := len(w.v.Heap.Get(id).Items)
	if n == 0 {
		w.out.WriteString("[]")
		return nil
	}

	// Fast path for an unindented plain walk: hoist Items across runs of
	// primitive elements that cannot mutate the array, re-fetching after write.
	w.out.WriteByte('[')
	if !w.general && w.opts.indent == "" && len(w.stack) <= valueDepth {
		items := w.v.Heap.Get(id).Items
		for i := 0; i < n; i++ {
			if i > 0 {
				w.out.WriteByte(',')
			}
			var item jsvm.Value
			if i >= len(items) || items[i].Kind == jsvm.KindUninit {
				item = jsvm.UndefValue()
			} else {
				item = items[i]
			}
			if item.Kind != jsvm.KindObj && item.Kind != jsvm.KindBig && item.Kind != jsvm.KindUndef {
				if err := w.writePrimitive(item); err != nil {
					return err
				}
				continue
			}
			written, err := w.write(jsvm.ObjValue(id), memberKey{index: i}, item)
			if err != nil || w.restart {
				return err
			}
			if !written {
				w.out.WriteString("null")
			}
			items = w.v.Heap.Get(id).Items
		}
		w.out.WriteByte(']')
		return nil
	}

	// General or indented walk.
	for i := 0; i < n; i++ {
		if i > 0 {
			w.out.WriteByte(',')
		}
		w.newline(inner)
		w.childFuel(false)
		item := arrayItem(w.v, id, i)
		if w.plainPrimitive(item) {
			if err := w.writePrimitive(item); err != nil {
				return err
			}
			continue
		}
		written, err := w.write(jsvm.ObjValue(id), memberKey{index: i}, item)
		if err != nil || w.restart {
			return err
		}
		if !written {
			w.out.WriteString("null")
		}
		w.afterFuel(false, written)
	}
	w.newline(gap)
	w.out.WriteByte(']')
	return nil
}

// arrayItem returns element i of array id, undefined for a hole or past the
// end (a toJSON or replacer may shrink the array).
func arrayItem(v *jsvm.Vm, id jsvm.Id, i int) jsvm.Value {
	items := v.Heap.Get(id).Items
	if i >= len(items) || items[i].Kind == jsvm.KindUninit {
		return jsvm.UndefValue()
	}
	return items[i]
}

// newline starts an indented line when indenting.
func (w *walker) newline(gap string) {
	if w.opts.indent != "" {
		w.indentLine(gap)
	}
}

// indentLine writes a line break and gap, newline's indented path, out of
// line so the unindented check inlines into each writer.
func (w *walker) indentLine(gap string) {
	w.out.WriteByte('\n')
	w.out.WriteString(gap)
}

// protoHasNoToJSON reports whether proto is cached in w.protos with no toJSON
// property or accessor on its prototype chain.
func (w *walker) protoHasNoToJSON(proto jsvm.Id) bool {
	if !w.protoOK {
		return false
	}
	if e := &w.protos[0]; e.set && e.id == proto {
		return !e.accessor && e.f.Kind == jsvm.KindUndef
	}
	if e := &w.protos[1]; e.set && e.id == proto {
		return !e.accessor && e.f.Kind == jsvm.KindUndef
	}
	return false
}

// canWritePlainObjFast reports whether child cid can be serialized directly
// via writeObj in an unindented plain walk without invoking toJSON, unwrap,
// or falling back to general mode. On true, it has already recorded cid in
// w.seen and verified it has not hit the revisit cap.
func (w *walker) canWritePlainObjFast(cid jsvm.Id) bool {
	child := w.v.Heap.Get(cid)
	if child.Kind == jsvm.ObjOrdinary && child.Data() == nil {
		if len(child.Props.List) > 0 {
			hasTJ, _, ok := w.shapeInfo(child)
			if !ok || hasTJ || hasAccessorProp(child) {
				return false
			}
		}
		return w.protoHasNoToJSON(child.Proto) && !w.revisited(cid)
	}
	if child.Kind == jsvm.ObjArray && len(child.Props.List) == 0 {
		return w.protoHasNoToJSON(child.Proto) && !w.revisited(cid)
	}
	return false
}

// writeFields writes an object's members, leaving out those with no JSON form.
func (w *walker) writeFields(id jsvm.Id, gap, inner string) error {
	// Stream plain ordinary objects with a cached clean shape directly without
	// copying properties into w.scratch.
	if !w.general && w.opts.indent == "" && w.opts.allow == nil && len(w.stack) <= valueDepth {
		obj := w.v.Heap.Get(id)
		if obj.Kind == jsvm.ObjOrdinary && obj.Data() == nil {
			if _, hasSpec, ok := w.shapeInfo(obj); ok && !hasSpec {
				list := obj.Props.List
				clean := true
				for i := range list {
					p := &list[i]
					if p.Flags&jsvm.PropEnumerable != 0 && (p.IsAccessor() || p.Flags&jsvm.PropPendingStack != 0) {
						clean = false
						break
					}
				}
				if clean {
					w.out.WriteByte('{')
					first := true
					for i := range list {
						p := &list[i]
						if p.Flags&jsvm.PropEnumerable == 0 {
							continue
						}
						k := p.Value.Kind
						if k != jsvm.KindObj && k != jsvm.KindBig && k != jsvm.KindUndef {
							if !first {
								w.out.WriteByte(',')
							}
							w.writeKey(p.Key)
							if err := w.writePrimitive(p.Value); err != nil {
								return err
							}
							first = false
							continue
						}
						if k == jsvm.KindObj {
							cid := p.Value.Obj()
							if w.canWritePlainObjFast(cid) {
								if !first {
									w.out.WriteByte(',')
								}
								w.writeKey(p.Key)
								if err := w.writeObj(cid); err != nil || w.restart {
									return err
								}
								first = false
								continue
							}
						}
						val, ok, err := w.prepare(jsvm.ObjValue(id), memberKey{atom: p.Key, index: -1}, p.Value)
						if err != nil || w.restart {
							return err
						}
						if !ok {
							continue
						}
						if !first {
							w.out.WriteByte(',')
						}
						w.writeKey(p.Key)
						if err := w.emit(val); err != nil || w.restart {
							return err
						}
						first = false
					}
					w.out.WriteByte('}')
					return nil
				}
			}
		}
	}

	// Read the members first, as psychoscript does.
	mark := len(w.scratch)
	entries, err := w.entries(id)
	if err != nil {
		return err
	}

	// Fast path for an unindented plain walk within the nesting limit.
	w.out.WriteByte('{')
	first := true
	if !w.general && w.opts.indent == "" && len(w.stack) <= valueDepth {
		for _, e := range entries {
			if k := e.val.Kind; k != jsvm.KindObj && k != jsvm.KindBig && k != jsvm.KindUndef {
				if !first {
					w.out.WriteByte(',')
				}
				w.writeKey(e.key)
				if err := w.writePrimitive(e.val); err != nil {
					w.scratch = w.scratch[:mark]
					return err
				}
				first = false
				continue
			}
			val, ok, err := w.prepare(jsvm.ObjValue(id), memberKey{atom: e.key, index: -1}, e.val)
			if err != nil || w.restart {
				w.scratch = w.scratch[:mark]
				return err
			}
			if !ok {
				continue
			}
			if !first {
				w.out.WriteByte(',')
			}
			w.writeKey(e.key)
			if err := w.emit(val); err != nil || w.restart {
				w.scratch = w.scratch[:mark]
				return err
			}
			first = false
		}
		w.out.WriteByte('}')
		w.scratch = w.scratch[:mark]
		return nil
	}

	// General or indented walk: a member whose value has no JSON form is omitted.
	for _, e := range entries {
		// The general walk reads each member as it reaches it.
		w.childFuel(true)
		if e.live {
			v, err := w.v.Get(id, e.key)
			if err != nil {
				return err
			}
			e.val = v
		}
		if w.plainPrimitive(e.val) {
			if !first {
				w.out.WriteByte(',')
			}
			w.newline(inner)
			w.writeKey(e.key)
			if w.opts.indent != "" {
				w.out.WriteByte(' ')
			}
			if err := w.writePrimitive(e.val); err != nil {
				return err
			}
			first = false
			continue
		}
		val, ok, err := w.prepare(jsvm.ObjValue(id), memberKey{atom: e.key, index: -1}, e.val)
		if err != nil || w.restart {
			return err
		}
		if !ok {
			w.afterFuel(true, false)
			continue
		}
		if !first {
			w.out.WriteByte(',')
		}
		w.newline(inner)
		w.writeKey(e.key)
		if w.opts.indent != "" {
			w.out.WriteByte(' ')
		}
		if err := w.emit(val); err != nil || w.restart {
			return err
		}
		first = false
		w.afterFuel(true, true)
	}
	if !first {
		w.newline(gap)
	}
	w.out.WriteByte('}')
	w.scratch = w.scratch[:mark]
	return nil
}

// entry is an object member to serialize.
type entry struct {
	// key is the member's name.
	key jsvm.Atom
	// val is the member's value, unless live.
	val jsvm.Value
	// live marks a member of the general walk, whose value is read when the
	// walk reaches it, after the members before it ran toJSON and the
	// replacer.
	live bool
}

// childFuel spends what psychoscript's internal walk spends to open the next
// child of a container: an array element's String(i), its visit generator,
// the yield* opening it and its next; an object member's loop step and the
// same generator's open and next. The plain walk spends nothing.
func (w *walker) childFuel(object bool) {
	if !w.general {
		return
	}
	if object {
		w.v.Fuel(jsvm.FnFuel + 2*jsvm.NativeFuel)
		return
	}
	w.v.Fuel(jsvm.NativeFuel + jsvm.FnFuel + 2*jsvm.NativeFuel)
}

// afterFuel spends what the internal walk spends once a child was visited:
// the $Define of a written object member, then the loop's back-edge.
func (w *walker) afterFuel(object, written bool) {
	if !w.general {
		return
	}
	if object && written {
		w.v.Fuel(jsvm.NativeFuel)
	}
	w.v.FuelStep()
}

// entries lists the members of object id JSON.stringify writes. An error
// writes its name and message first, then its other own enumerable
// properties; an ordinary or arguments object its own enumerable
// properties; a typed array its elements; other kinds, such as Map, Set,
// Date, RegExp, ArrayBuffer and DataView, nothing. A
// replacer list picks the listed keys present among those, in list order.
func (w *walker) entries(id jsvm.Id) ([]entry, error) {
	// Collect the members the object's kind gives onto the scratch stack.
	mark := len(w.scratch)
	out := w.scratch
	obj := w.v.Heap.Get(id)
	switch {
	case w.general && (obj.Kind == jsvm.ObjError || obj.Kind == jsvm.ObjArguments || (obj.Kind == jsvm.ObjOrdinary && obj.Data() == nil)):
		// The general walk lists the keys, an error's name and message
		// first, and reads each value when it reaches it.
		if obj.Kind == jsvm.ObjError {
			out = append(out, entry{key: w.v.Names.Name, live: true}, entry{key: w.v.Names.Message, live: true})
		}
		var buf [16]jsvm.Atom
		for _, k := range w.v.AppendOwnKeys(buf[:0], id) {
			if obj.Kind == jsvm.ObjError && (k == w.v.Names.Name || k == w.v.Names.Message) {
				continue
			}
			out = append(out, entry{key: k, live: true})
		}
	case obj.Kind == jsvm.ObjError:
		name, msg, err := errorParts(w.v, id)
		if err != nil {
			return nil, err
		}
		out = append(out, entry{key: w.v.Names.Name, val: w.v.StrVal(name)}, entry{key: w.v.Names.Message, val: w.v.StrVal(msg)})
		out, err = w.ownEntries(out, id, true)
		if err != nil {
			return nil, err
		}
	case obj.Kind == jsvm.ObjBytes && obj.Bytes() != nil && obj.Bytes().HasElements():
		// A typed array writes its elements by index and nothing else, as
		// psychoscript's bytes json_value does.
		for i := range obj.Bytes().Len {
			k := w.v.Atoms.Intern(strconv.Itoa(i))
			out = append(out, entry{key: k, val: w.v.GetObj(id, k)})
		}
	case obj.Kind == jsvm.ObjOrdinary && obj.Data() == nil, obj.Kind == jsvm.ObjArguments:
		// An ordinary object of plain data members is read from its list.
		ok := false
		if obj.Kind == jsvm.ObjOrdinary {
			out, ok = w.dataEntries(out, obj)
		}
		if !ok {
			var err error
			if out, err = w.ownEntries(out, id, false); err != nil {
				return nil, err
			}
		}
	}
	w.scratch = out
	out = out[mark:]

	// A replacer list keeps the listed keys in its order.
	if w.opts.allow == nil {
		return out, nil
	}
	byKey := make(map[jsvm.Atom]entry, len(out))
	for _, e := range out {
		byKey[e.key] = e
	}
	picked := make([]entry, 0, len(w.opts.allow))
	for _, a := range w.opts.allow {
		if e, ok := byKey[a]; ok {
			picked = append(picked, e)
		}
	}
	return picked, nil
}

// ownEntries appends object id's own enumerable string-keyed properties to
// out in key order, running getters. An error's name and message are left
// out, as entries writes them first.
func (w *walker) ownEntries(out []entry, id jsvm.Id, isError bool) ([]entry, error) {
	var buf [16]jsvm.Atom
	for _, k := range w.v.AppendOwnKeys(buf[:0], id) {
		if isError && (k == w.v.Names.Name || k == w.v.Names.Message) {
			continue
		}
		val, err := w.v.Get(id, k)
		if err != nil {
			return nil, err
		}
		out = append(out, entry{key: k, val: val})
	}
	return out, nil
}

// dataEntries appends an ordinary object's members straight from its
// property list when they are all plain data under string keys: the list
// holds them in insertion order, which is OwnKeys' order when no key is an
// array index. It appends nothing and reports false when a key may be an
// index, which OwnKeys sorts first, or a member is an accessor or a pending
// error stack, leaving those to ownEntries.
func (w *walker) dataEntries(out []entry, obj *jsvm.Obj) ([]entry, bool) {
	// On a cached shape without symbol or index-like keys, skip per-key string
	// table lookups and check only flags and accessors.
	mark := len(out)
	list := obj.Props.List
	if _, hasSpec, ok := w.shapeInfo(obj); ok && !hasSpec {
		if cap(out)-len(out) < len(list) {
			out = slices.Grow(out, len(list))
		}
		for i := range list {
			p := &list[i]
			if p.Flags&jsvm.PropEnumerable == 0 {
				continue
			}
			if p.IsAccessor() || p.Flags&jsvm.PropPendingStack != 0 {
				return out[:mark], false
			}
			n := len(out)
			out = out[:n+1]
			e := &out[n]
			e.key, e.val, e.live = p.Key, p.Value, false
		}
		return out, true
	}

	// Uncached or special-key shape: verify each key individually.
	for i := range list {
		p := &list[i]
		if p.Flags&jsvm.PropEnumerable == 0 || w.v.Atoms.IsSymbol(p.Key) {
			continue
		}
		if p.IsAccessor() || p.Flags&jsvm.PropPendingStack != 0 || mayBeIndex(w.v.Atoms.Text(p.Key)) {
			return out[:mark], false
		}

		// The entry is filled in its slot: built on the stack and copied,
		// its narrow key store stalled the wide copy's load.
		n := len(out)
		if n == cap(out) {
			out = append(out, entry{})
		}
		out = out[:n+1]
		e := &out[n]
		e.key, e.val, e.live = p.Key, p.Value, false
	}
	return out, true
}

// mayBeIndex reports whether key could be an array index, which starts
// with a digit.
func mayBeIndex(key string) bool { return key != "" && key[0]-'0' <= 9 }

// errorParts returns an error's name, "Error" when undefined, and message,
// empty when undefined.
func errorParts(v *jsvm.Vm, id jsvm.Id) (string, string, error) {
	name, err := part(v, id, v.Names.Name, "Error")
	if err != nil {
		return "", "", err
	}
	msg, err := part(v, id, v.Names.Message, "")
	return name, msg, err
}

// part reads property key of id as a string, or def when undefined.
func part(v *jsvm.Vm, id jsvm.Id, key jsvm.Atom, def string) (string, error) {
	val, err := v.Get(id, key)
	if err != nil || val.Kind == jsvm.KindUndef {
		return def, err
	}
	return v.ToString(val)
}

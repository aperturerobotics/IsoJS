package engine

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/web"
	"github.com/aperturerobotics/isojs/hostfunc"
	"github.com/aperturerobotics/isojs/vm"
)

// host-boundary.go is the boundary between a program and the host functions
// it calls, ported from psychoscript 0.9.0's host.rs. A program value crosses
// to the host as a hostfunc.HostValue (toHost, the reference's to_host), and
// a host value crosses back as a program value (fromHost, its from_host).
// A host function becomes a native function that converts its arguments,
// calls the host, and converts what the host returned or threw.
//
// Labels name where a value is in messages: "Argument N to <label>" for an
// argument, and the function's label for its result, with ".key" and "[i]"
// for each level inside it. A global function's label is its path from the
// global, such as "host.echo".
//
// A synchronous call lends the host the bytes of the typed arrays it is passed
// (other than Uint8Array, whose bytes are copied): each buffer's storage is
// shared with the host through one hostfunc.SharedBytes until the call
// returns, so a write the host makes is the program's through every view.
// After the call the handle is empty, so a view the host keeps has no bytes.
//
// An asynchronous call (an async body, or a sync body that returns
// Returned.Pending) gets copies of those bytes instead, since the program
// runs on while it works; host-calls.go starts it and settles its promise.
//
// A streaming response crosses as response.go makes it.
//
// Not yet ported: a function from a result crossing back to a host function
// that takes functions, namespaces and snapshot hooks.

// hostValueDepth is the depth a value may reach and still cross either way.
const hostValueDepth = vm.DefaultValueDepth

// thrown is a program value a conversion throws.
type thrown struct{ val vm.Value }

// lend is a buffer whose bytes a call shares with the host.
type lend struct {
	store  vm.Id
	handle *hostfunc.SharedBytes
}

// lends holds the buffers of one call's arguments, one handle per storage
// however many views of it cross.
type lends struct{ list []lend }

// handle returns the handle on store, making it the first time.
func (l *lends) handle(store vm.Id) *hostfunc.SharedBytes {
	for _, e := range l.list {
		if e.store == store {
			return e.handle
		}
	}
	h := hostfunc.NewSharedBytes(nil)
	l.list = append(l.list, lend{store, h})
	return h
}

// storeOf returns the storage a handle lends, or false.
func (l *lends) storeOf(h *hostfunc.SharedBytes) (vm.Id, bool) {
	if l == nil {
		return 0, false
	}
	for _, e := range l.list {
		if e.handle == h {
			return e.store, true
		}
	}
	return 0, false
}

// ---------- functions ----------

// wrapHost makes host function f a native function at label. A function the
// host gave no name, not even the empty one, is named by the last part of
// its label.
func wrapHost(b *HostBoundary, f *hostfunc.HostFunction, label string) vm.Value {
	// Name the function, then mark it a constructor when the host's is.
	v := b.v
	name := f.Name()
	if name == "" && !f.HasOwnName() {
		name = label[strings.LastIndexByte(label, '.')+1:]
	}
	fn := v.NativeFunction(name, int(f.Arity()), func(m *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		return callHost(b, f, label, args)
	}, vm.UndefValue())
	if f.IsConstructible() {
		v.Heap.Get(fn.Obj()).Flags |= vm.FlagConstructor
	}
	if !b.installing {
		b.hosted[fn.Obj()] = f
	}
	return fn
}

// callHost calls host function f, labeled label, with the program's args.
// A sync call's conversion errors and what the host throws are thrown at the
// call; an async call's reject the promise it returns.
func callHost(b *HostBoundary, f *hostfunc.HostFunction, label string, args []vm.Value) (vm.Value, error) {
	// Make the call: a tag's raw strings, and the functions that pass back
	// as themselves when f takes functions.
	v := b.v
	async := f.IsAsync()
	call := hostfunc.NewCall("", 0, nil).WithRawStrings(templateRaw(v, args))
	var hosted map[vm.Id]*hostfunc.HostFunction
	if f.AcceptsFunctions() {
		hosted = b.hosted
	}

	// Copy the arguments out, reading their getters now: what cannot cross
	// fails the call before it starts.
	l := &lends{}
	hargs := make([]hostfunc.HostValue, len(args))
	for i, a := range args {
		cx := toHostCx{v: v, callee: label, arg: i, lends: l, copy: async, hosted: hosted}
		h, err := cx.toHost(a, 0)
		if err != nil {
			if !async || v.Fatal != nil {
				return vm.UndefValue(), err
			}
			e := v.ErrorValue(err)
			v.LocateAt(e)
			p := v.NewPromise()
			v.RejectPromise(p, e)
			return vm.ObjValue(p), nil
		}
		hargs[i] = h
	}
	site, _ := v.CallSite()
	if async {
		// A task function's work starts now; any other's at launch.
		if t, ok := f.StartTask(hargs); ok {
			return b.queue(label, site, t), nil
		}
		return b.queue(label, site, b.launch(b.ctx, func(ctx context.Context) hostfunc.HostResult {
			return f.CallAsync(ctx, hargs, call)
		})), nil
	}

	// Lend the buffers' bytes for the call, then take them back.
	for _, e := range l.list {
		e.handle.Lend(bytes.Storage(v, e.store))
	}
	ret := f.CallSync(hargs, call)
	for _, e := range l.list {
		e.handle.Take()
	}

	// Copy what the host returned or threw back in; a pending result is a
	// promise its work settles.
	switch ret.Kind {
	case hostfunc.ReturnedPending:
		if ret.Future == nil {
			return vm.UndefValue(), v.ThrowTypeError(label + " returned a pending result with no work.")
		}
		return b.queue(label, site, b.launch(b.ctx, ret.Future)), nil
	case hostfunc.ReturnedBlock:
		return vm.UndefValue(), v.ThrowTypeError(label + " returned a blocking result, which IsoJS does not run yet.")
	}
	if ret.Now.Thrown != nil {
		e := thrownValue(b, ret.Now.Thrown, label)
		v.HostFailureAt(e, site, vm.NoID)
		return vm.UndefValue(), v.Throw(e)
	}
	out, terr := fromHost(b, &ret.Now.Value, label, 0, l)
	if terr != nil {
		return vm.UndefValue(), v.Throw(terr.val)
	}
	if f.CallType() == hostfunc.CallTypeSyncThenable {
		out = promiseLike(b, out)
	}
	return out, nil
}

// thrownValue is what a host function threw, as the program sees it: a
// located error is an error of its class at the call, with its fields; a
// failure keeps its kind and suggestions; anything else crosses as a value,
// or as the error its crossing makes.
func thrownValue(b *HostBoundary, h *hostfunc.HostValue, label string) vm.Value {
	// Make the program value of each kind of thrown host value.
	v := b.v
	switch h.Kind {
	case hostfunc.HostKindLocated:
		e := h.ErrVal
		if e == nil {
			e = hostfunc.NewHostError("")
		}
		name, _ := e.Name.AsStr()
		val := v.Failure(web.ErrorProto(v, name), runText(e.Message), vm.DiagnosticExecutionFailure)
		errorFields(b, val.Obj(), e, label, 0)
		return val
	case hostfunc.HostKindFailure:
		return failureValue(v, h.FailureVal)
	}
	val, err := fromHost(b, h, label, 0, nil)
	if err != nil {
		return err.val
	}
	return val
}

// failureValue is a host failure as a program error: an Error with the
// failure's kind, message and suggestions.
func failureValue(v *vm.Vm, f *hostfunc.Failure) vm.Value {
	// Make the error of the failure's kind.
	if f == nil {
		f = hostfunc.NewFailure("ExecutionFailure", "")
	}
	kind, name := diagnosticNamed(f.Kind)
	val := v.Failure(v.Realm.ErrorProto, runText(f.Message), kind)
	if rec := v.Heap.Get(val.Obj()).Failure(); rec != nil {
		rec.Host, rec.Name = true, name
	}

	// Keep the suggestions for the diagnostic.
	if len(f.Suggestions) != 0 {
		if v.Host.Suggestions == nil {
			v.Host.Suggestions = make(map[vm.Id][]string)
		}
		out := make([]string, len(f.Suggestions))
		for i, s := range f.Suggestions {
			out[i] = s.ToStringLossy()
		}
		v.Host.Suggestions[val.Obj()] = out
	}
	return val
}

// diagnosticNamed is psychoscript's DiagnosticKind::named: the kind a
// failure's kind name gives, or DiagnosticHost with the name. The reference's
// ParseError, ResultLimitExceeded and Truncated have no IsoJS kind and are
// host kinds here.
func diagnosticNamed(name string) (vm.DiagnosticKind, string) {
	switch name {
	case "ExecutionFailure":
		return vm.DiagnosticExecutionFailure, ""
	case "InvalidDataValue":
		return vm.DiagnosticInvalidDataValue, ""
	case "UnsupportedSyntax":
		return vm.DiagnosticUnsupportedSyntax, ""
	case "TimeoutExceeded":
		return vm.DiagnosticTimeoutExceeded, ""
	case "SliceExceeded":
		return vm.DiagnosticSliceExceeded, ""
	case "StepExceeded":
		return vm.DiagnosticStepExceeded, ""
	case "ObjectLimitExceeded":
		return vm.DiagnosticObjectLimitExceeded, ""
	case "StringLimitExceeded":
		return vm.DiagnosticStringLimitExceeded, ""
	case "MemoryLimitExceeded":
		return vm.DiagnosticMemoryLimitExceeded, ""
	}
	return vm.DiagnosticHost, name
}

// ---------- to the host ----------

// toHostCx is what a copy for the host carries along.
type toHostCx struct {
	v *vm.Vm
	// callee and arg name the argument in messages.
	callee string
	arg    int
	// seen holds the objects the copy is inside, for the circular check.
	seen  []vm.Id
	lends *lends
	// copy passes typed arrays as copies of their bytes, for a call the
	// program runs on past.
	copy bool
	// hosted is the host functions that crossed in results, by their
	// program function, for a callee that takes functions back; nil refuses
	// every function.
	hosted map[vm.Id]*hostfunc.HostFunction
}

// refuse is the TypeError for a value that cannot cross: "Argument N to f"
// and what follows.
func (cx *toHostCx) refuse(what string) error {
	return cx.v.ThrowTypeError("Argument " + strconv.Itoa(cx.arg+1) + " to " + cx.callee + " " + what)
}

// toHost copies val at depth for the host.
func (cx *toHostCx) toHost(val vm.Value, depth int) (hostfunc.HostValue, error) {
	// Refuse a value too deep, then copy primitives.
	v := cx.v
	if depth > hostValueDepth {
		return hostfunc.HostValue{}, cx.refuse("exceeds the maximum value depth of " + strconv.Itoa(hostValueDepth) + ".")
	}
	val = v.Unwrap(val)
	switch val.Kind {
	case vm.KindUndef, vm.KindUninit:
		return hostfunc.UndefinedValue(), nil
	case vm.KindNull:
		return hostfunc.NullValue(), nil
	case vm.KindBool:
		return hostfunc.BoolValue(val.Bool), nil
	case vm.KindNum:
		return hostfunc.NumberValue(val.Num), nil
	case vm.KindStr:
		return hostfunc.HostValue{Kind: hostfunc.HostKindString, StrVal: hostString(v.Text(val.Str()))}, nil
	case vm.KindSym:
		return hostfunc.HostValue{}, cx.refuse("contains a symbol, which cannot be passed to the host.")
	case vm.KindBig:
		return hostfunc.HostValue{}, cx.refuse("contains a bigint, which cannot be passed to the host.")
	case vm.KindObj:
	default:
		return hostfunc.UndefinedValue(), nil
	}

	// Refuse a cycle and the interpreter's machinery, then copy the object
	// by its kind.
	id := val.Obj()
	for _, s := range cx.seen {
		if s == id {
			return hostfunc.HostValue{}, cx.refuse("contains a circular value.")
		}
	}
	if f := cx.hosted[id]; f != nil {
		return hostfunc.HostValue{Kind: hostfunc.HostKindFunction, FuncVal: f}, nil
	}
	if what := describeOpaque(v, id); what != "" {
		return hostfunc.HostValue{}, cx.refuse("contains " + what + ", which cannot be passed to the host.")
	}

	// Copy a leaf whole, then copy any other object by its kind inside it.
	if h, ok := cx.leaf(id); ok {
		return h, nil
	}

	// Copy the object by its kind with it seen, so a cycle back to it fails.
	cx.seen = append(cx.seen, id)
	var h hostfunc.HostValue
	var err error
	switch v.Heap.Get(id).Kind {
	case vm.ObjArray:
		h, err = cx.array(id, depth)
	case vm.ObjMap, vm.ObjSet:
		h, err = cx.collection(id, depth)
	case vm.ObjError:
		h, err = cx.error(id, depth)
	default:
		h, err = cx.fields(id, depth)
	}
	if err != nil {
		return hostfunc.HostValue{}, err
	}
	cx.seen = cx.seen[:len(cx.seen)-1]
	return h, nil
}

// describeOpaque names a function or an object of the interpreter's
// machinery, which cannot cross, or is empty for any other object.
func describeOpaque(v *vm.Vm, id vm.Id) string {
	switch v.Heap.Get(id).Kind {
	case vm.ObjClosure, vm.ObjNative, vm.ObjBound:
		return "a function"
	case vm.ObjNamespace:
		return "a namespace reference"
	case vm.ObjPromise:
		return "an un-awaited Promise"
	case vm.ObjGenerator, vm.ObjAsyncGenerator:
		return "a generator"
	case vm.ObjMapIter, vm.ObjExoticIter, vm.ObjIterHelper, vm.ObjAsyncFromSync:
		return "an iterator"
	}
	return ""
}

// array copies an array: a hole stays a hole.
func (cx *toHostCx) array(id vm.Id, depth int) (hostfunc.HostValue, error) {
	// Read the items once dense, then copy each but a hole.
	v := cx.v
	if err := v.Densify(id); err != nil {
		return hostfunc.HostValue{}, err
	}
	items := append([]vm.Value(nil), v.Heap.Get(id).Items...)
	out := make([]*hostfunc.HostValue, len(items))
	for i, item := range items {
		if item.Kind == vm.KindUninit {
			continue
		}
		h, err := cx.toHost(item, depth+1)
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		out[i] = &h
	}
	return hostfunc.HostValue{Kind: hostfunc.HostArray, ArrayVal: out}, nil
}

// fields copies an object's own enumerable string keys in JavaScript order
// (psychoscript's own_properties) but __proto__ and a setter without a
// getter, reading each through its getter.
func (cx *toHostCx) fields(id vm.Id, depth int) (hostfunc.HostValue, error) {
	v := cx.v
	out := []hostfunc.HostProperty{}
	for _, k := range v.OwnKeys(id) {
		key := v.Atoms.Text(k)
		if key == "__proto__" || setterOnly(v, id, k) {
			continue
		}
		val, err := v.Get(id, k)
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		h, err := cx.toHost(val, depth+1)
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		out = append(out, hostfunc.HostProperty{Key: hostString(key), Value: h})
	}
	return hostfunc.ObjectValue(out...), nil
}

// collection copies a Map's entries or a Set's values.
func (cx *toHostCx) collection(id vm.Id, depth int) (hostfunc.HostValue, error) {
	// Read the live entries, then copy a Map's pairs or a Set's values.
	v := cx.v
	isMap := v.Heap.Get(id).Kind == vm.ObjMap
	var entries []vm.Value
	if t := v.Heap.Get(id).Table(); t != nil {
		for _, e := range t.LiveEntries() {
			entries = append(entries, e.Key, e.Val)
		}
	}
	if isMap {
		out := make([]hostfunc.HostEntry, 0, len(entries)/2)
		for i := 0; i < len(entries); i += 2 {
			k, err := cx.toHost(entries[i], depth+1)
			if err != nil {
				return hostfunc.HostValue{}, err
			}
			val, err := cx.toHost(entries[i+1], depth+1)
			if err != nil {
				return hostfunc.HostValue{}, err
			}
			out = append(out, hostfunc.HostEntry{Key: k, Value: val})
		}
		return hostfunc.HostValue{Kind: hostfunc.HostMap, MapVal: out}, nil
	}
	out := make([]hostfunc.HostValue, 0, len(entries)/2)
	for i := 0; i < len(entries); i += 2 {
		k, err := cx.toHost(entries[i], depth+1)
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		out = append(out, k)
	}
	return hostfunc.HostValue{Kind: hostfunc.HostSet, SetVal: out}, nil
}

// uncrossed reports the error keys that never cross as fields.
func uncrossed(key string) bool {
	switch key {
	case "stack", "message", "constructor", "toString", "__proto__":
		return true
	}
	return false
}

// error copies an error: its name, message, cause and own fields. A cause or
// field that cannot cross is left behind, so the error always arrives.
func (cx *toHostCx) error(id vm.Id, depth int) (hostfunc.HostValue, error) {
	// Name the error as the host knows it.
	v := cx.v
	name := "Error"
	if n := v.GetObj(id, v.Names.Name); n.Kind != vm.KindUndef {
		name = quietText(v, n)
	}
	message := ""
	if m := v.GetObj(id, v.Names.Message); m.Kind != vm.KindUndef {
		message = quietText(v, m)
	}
	if !v.HasOwn(id, v.Names.Name) && !knownErrorName(name) {
		name = "Error"
	}
	e := &hostfunc.HostError{Name: hostString(name), Message: hostString(message)}

	// Copy the cause and the fields, leaving behind each that cannot cross.
	leftBehind := func(val vm.Value) (*hostfunc.HostValue, error) {
		at := len(cx.seen)
		h, err := cx.toHost(val, depth+1)
		if err != nil {
			if v.Fatal != nil {
				return nil, err
			}
			cx.seen = cx.seen[:at]
			return nil, nil
		}
		return &h, nil
	}
	cause := v.Names.Cause
	if v.HasOwn(id, cause) && !setterOnly(v, id, cause) {
		c, err := leftBehind(v.GetObj(id, cause))
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		e.Cause = c
	}
	for _, k := range v.OwnKeys(id) {
		key := v.Atoms.Text(k)
		if uncrossed(key) || k == cause || setterOnly(v, id, k) {
			continue
		}
		val, err := v.Get(id, k)
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		h, err := leftBehind(val)
		if err != nil {
			return hostfunc.HostValue{}, err
		}
		if h != nil {
			e.Fields = append(e.Fields, hostfunc.HostProperty{Key: hostString(key), Value: *h})
		}
	}
	return hostfunc.ErrorValue(e), nil
}

// knownErrorName reports the error classes the host has.
func knownErrorName(name string) bool {
	switch name {
	case "TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError", "AggregateError":
		return true
	}
	return false
}

// quietText is a value's text without running program code: an object's is
// empty.
func quietText(v *vm.Vm, val vm.Value) string {
	if val.Kind == vm.KindObj {
		return ""
	}
	s, _ := v.ToString(val)
	return s
}

// setterOnly reports whether own key of id is an accessor with no getter.
func setterOnly(v *vm.Vm, id vm.Id, key vm.Atom) bool {
	o := v.Heap.Get(id)
	for i := range o.Props.List {
		p := &o.Props.List[i]
		if p.Key == key {
			g := v.Heap.Getter(p)
			return p.IsAccessor() && (g == nil || g.Kind == vm.KindUndef)
		}
	}
	return false
}

// regExpParts is the payload of a RegExp object.
type regExpParts interface {
	// RegExpParts returns the RegExp's source and flags.
	RegExpParts() (source, flags string)
}

// leaf copies a value that holds no others it copies: a Date, RegExp, URL,
// URLSearchParams, Headers or byte view. ok is false for any other object.
func (cx *toHostCx) leaf(id vm.Id) (hostfunc.HostValue, bool) {
	// Copy a Date or byte view by its kind, then a payload by what it holds.
	v := cx.v
	o := v.Heap.Get(id)
	switch o.Kind {
	case vm.ObjDate:
		return hostfunc.HostValue{Kind: hostfunc.HostDate, NumVal: v.DateOf(vm.ObjValue(id)).Time}, true
	case vm.ObjBytes:
		return cx.bytes(id), o.Bytes() != nil
	}
	if r, ok := o.Data().(regExpParts); ok {
		source, flags := r.RegExpParts()
		return hostfunc.HostValue{Kind: hostfunc.HostRegExp, StrVal: hostString(source), RegExpFlags: flags}, true
	}
	if href, ok := web.URLHref(v, id); ok {
		return hostfunc.HostValue{Kind: hostfunc.HostURL, URLVal: href}, true
	}
	if list, ok := web.ParamsList(v, id); ok {
		return hostfunc.HostValue{Kind: hostfunc.HostSearchParams, PairsVal: namePairs(list)}, true
	}
	if list, ok := web.HeadersEntries(v, id); ok {
		return hostfunc.HostValue{Kind: hostfunc.HostHeaders, PairsVal: namePairs(list)}, true
	}
	return hostfunc.HostValue{}, false
}

// bytes copies a byte view: a Uint8Array or Buffer as a copy of its bytes,
// any other view as a typed array over the call's handle on its storage.
func (cx *toHostCx) bytes(id vm.Id) hostfunc.HostValue {
	// Lend any view but a Uint8Array, and copy the bytes of one.
	v := cx.v
	b := bytes.BytesRef(v, id)
	if b.Elem != bytes.ElemU8 && cx.copy {
		t, _ := hostfunc.NewTypedArray(typedKind(b.Elem), append([]byte{}, b.Data(v)...))
		return hostfunc.HostValue{Kind: hostfunc.HostKindTypedArray, TypedVal: t}
	}
	if b.Elem != bytes.ElemU8 {
		t := hostfunc.NewTypedArrayView(typedKind(b.Elem), cx.lends.handle(b.Store), b.Start, b.Len)
		return hostfunc.HostValue{Kind: hostfunc.HostKindTypedArray, TypedVal: t}
	}
	data := append([]byte{}, b.Data(v)...)
	if b.Buffer {
		return hostfunc.HostValue{Kind: hostfunc.HostBuffer, BytesVal: data}
	}
	return hostfunc.HostValue{Kind: hostfunc.HostBytes, BytesVal: data}
}

// elemKinds pairs each byte view element kind with its host kind.
var elemKinds = [...]struct {
	elem bytes.Elem
	kind hostfunc.TypedKind
}{
	{bytes.ElemU8, hostfunc.TypedKindUint8},
	{bytes.ElemU16, hostfunc.TypedKindUint16},
	{bytes.ElemU32, hostfunc.TypedKindUint32},
	{bytes.ElemI32, hostfunc.TypedKindInt32},
	{bytes.ElemF32, hostfunc.TypedKindFloat32},
	{bytes.ElemF64, hostfunc.TypedKindFloat64},
	{bytes.ElemArrayBuffer, hostfunc.TypedKindArrayBuffer},
	{bytes.ElemDataView, hostfunc.TypedKindDataView},
	{bytes.ElemI8, hostfunc.TypedKindInt8},
	{bytes.ElemU8C, hostfunc.TypedKindUint8Clamped},
	{bytes.ElemI16, hostfunc.TypedKindInt16},
	{bytes.ElemF16, hostfunc.TypedKindFloat16},
	{bytes.ElemBigI64, hostfunc.TypedKindBigInt64},
	{bytes.ElemBigU64, hostfunc.TypedKindBigUint64},
}

// typedKind is the host kind of element kind e.
func typedKind(e bytes.Elem) hostfunc.TypedKind {
	for _, p := range elemKinds {
		if p.elem == e {
			return p.kind
		}
	}
	return hostfunc.TypedKindUint8
}

// elemOf is the element kind of host kind k.
func elemOf(k hostfunc.TypedKind) bytes.Elem {
	for _, p := range elemKinds {
		if p.kind == k {
			return p.elem
		}
	}
	return bytes.ElemU8
}

// namePairs copies web pairs as host pairs.
func namePairs(list []web.Pair) []hostfunc.NameValue {
	out := make([]hostfunc.NameValue, len(list))
	for i, p := range list {
		out[i] = hostfunc.NameValue{Name: p.Name, Value: p.Value}
	}
	return out
}

// hostString is VM text as a host string: its UTF-16 units when it holds a
// lone surrogate.
func hostString(s string) hostfunc.HostString {
	if !vm.HasMark(s) {
		return hostfunc.NewHostString(s)
	}
	return hostfunc.HostStringFromUTF16(vm.UnitsOf(s))
}

// runText is a host string as VM text.
func runText(s hostfunc.HostString) string {
	if t, ok := s.AsStr(); ok && !strings.ContainsRune(t, vm.LoneSurrogateMark) {
		return t
	}
	return vm.StringFromUnits(s.ToUTF16())
}

// ---------- from the host ----------

// fromHost copies host value h at label into the program. l is the call's
// lends, whose storage a typed array over one of its handles shares.
func fromHost(b *HostBoundary, h *hostfunc.HostValue, label string, depth int, l *lends) (vm.Value, *thrown) {
	v := b.v
	if depth > hostValueDepth {
		return vm.UndefValue(), &thrown{v.TypeError(label + " exceeds the maximum value depth of " + strconv.Itoa(hostValueDepth) + ".")}
	}
	switch h.Kind {
	case hostfunc.HostArray:
		return arrayFromHost(b, h.ArrayVal, label, depth, l)
	case hostfunc.HostObject:
		id := v.NewObject()
		for i := range h.ObjectVal {
			p := &h.ObjectVal[i]
			val, err := fromHost(b, &p.Value, label+"."+p.Key.ToStringLossy(), depth+1, l)
			if err != nil {
				return vm.UndefValue(), err
			}
			v.Define(id, v.Atoms.Intern(runText(p.Key)), val)
		}
		return vm.ObjValue(id), nil
	case hostfunc.HostMap, hostfunc.HostSet:
		return collectionFromHost(b, h, label, depth, l)
	case hostfunc.HostKindError, hostfunc.HostKindLocated:
		return errorFromHost(b, h.ErrVal, label, depth), nil
	}
	return leafFromHost(b, h, label, depth, l)
}

// arrayFromHost copies an array: a nil item is a hole.
func arrayFromHost(b *HostBoundary, items []*hostfunc.HostValue, label string, depth int, l *lends) (vm.Value, *thrown) {
	// Refuse an array longer than the program can hold.
	v := b.v
	if len(items) > v.MaxArrayLength() {
		msg := label + " produced an array of " + strconv.Itoa(len(items)) + " items; at most " + strconv.Itoa(v.MaxArrayLength()) + " can cross."
		return vm.UndefValue(), &thrown{v.RangeError(msg)}
	}
	out := make([]vm.Value, len(items))
	for i, item := range items {
		if item == nil {
			out[i] = vm.UninitValue()
			continue
		}
		val, err := fromHost(b, item, label+"["+strconv.Itoa(i)+"]", depth+1, l)
		if err != nil {
			return vm.UndefValue(), err
		}
		out[i] = val
	}
	return v.NewArray(out), nil
}

// collectionFromHost copies a Map's entries or a Set's values; a child keeps
// the collection's label.
func collectionFromHost(b *HostBoundary, h *hostfunc.HostValue, label string, depth int, l *lends) (vm.Value, *thrown) {
	// Make the collection, then fill it in the host's order.
	v := b.v
	proto, kind := v.Realm.MapProto, vm.ObjMap
	if h.Kind == hostfunc.HostSet {
		proto, kind = v.Realm.SetProto, vm.ObjSet
	}
	tbl := &vm.OrderedMap{}
	id := v.Alloc(vm.Obj{Proto: proto, Kind: kind, Payload: tbl})
	if h.Kind == hostfunc.HostMap {
		for i := range h.MapVal {
			e := &h.MapVal[i]
			k, err := fromHost(b, &e.Key, label, depth+1, l)
			if err != nil {
				return vm.UndefValue(), err
			}
			val, err := fromHost(b, &e.Value, label, depth+1, l)
			if err != nil {
				return vm.UndefValue(), err
			}
			tbl.Set(v.MapKey(k), k, val)
		}
		return vm.ObjValue(id), nil
	}
	for i := range h.SetVal {
		k, err := fromHost(b, &h.SetVal[i], label, depth+1, l)
		if err != nil {
			return vm.UndefValue(), err
		}
		tbl.Set(v.MapKey(k), k, vm.UndefValue())
	}
	return vm.ObjValue(id), nil
}

// errorFromHost makes a host error a program error of its class, with a
// hidden cause when it crosses and the fields that cross.
func errorFromHost(b *HostBoundary, e *hostfunc.HostError, label string, depth int) vm.Value {
	// Make the error of its class, then give it the cause and fields.
	v := b.v
	if e == nil {
		e = hostfunc.NewHostError("")
	}
	name, _ := e.Name.AsStr()
	val := v.MakeError(web.ErrorProto(v, name), runText(e.Message))
	if e.Cause != nil {
		if c, err := fromHost(b, e.Cause, label+".cause", depth+1, nil); err == nil {
			v.DefineHidden(val.Obj(), v.Names.Cause, c)
		}
	}
	errorFields(b, val.Obj(), e, label, depth)
	return val
}

// errorFields gives error id the host error's fields that cross, but those
// the program's error keeps for itself and functions.
func errorFields(b *HostBoundary, id vm.Id, e *hostfunc.HostError, label string, depth int) {
	v := b.v
	for i := range e.Fields {
		f := &e.Fields[i]
		if key, ok := f.Key.AsStr(); ok && uncrossed(key) {
			continue
		}
		switch f.Value.Kind {
		case hostfunc.HostKindFunction, hostfunc.HostKindDurable, hostfunc.HostKindNamespace:
			continue
		}
		if val, err := fromHost(b, &f.Value, label+"."+f.Key.ToStringLossy(), depth+1, nil); err == nil {
			v.Define(id, v.Atoms.Intern(runText(f.Key)), val)
		}
	}
}

// leafFromHost copies a value that holds no others.
func leafFromHost(b *HostBoundary, h *hostfunc.HostValue, label string, depth int, l *lends) (vm.Value, *thrown) {
	v := b.v
	switch h.Kind {
	case hostfunc.HostUndefined, hostfunc.HostInterrupt:
		return vm.UndefValue(), nil
	case hostfunc.HostNull:
		return vm.NullValue(), nil
	case hostfunc.HostBool:
		return vm.BoolValue(h.BoolVal), nil
	case hostfunc.HostNumber:
		return vm.NumValue(h.NumVal), nil
	case hostfunc.HostKindString:
		return v.StrVal(runText(h.StrVal)), nil
	case hostfunc.HostKindFunction:
		return functionFromHost(b, h.FuncVal, label, depth, l)
	case hostfunc.HostKindDurable:
		if h.DurableVal == nil {
			return vm.UndefValue(), nil
		}
		// As in psychoscript, only a plain host function passes back to a
		// function that takes functions; a durable is refused there.
		fn, err := functionFromHost(b, h.DurableVal.AsAsync(), label, depth, l)
		if err == nil {
			delete(b.hosted, fn.Obj())
		}
		return fn, err
	case hostfunc.HostFunctionMarker:
		return vm.UndefValue(), &thrown{v.TypeError(label + " produced a function marker, which the program cannot hold.")}
	case hostfunc.HostKindNamespace:
		return namespaceFromHost(b, h.NamespaceVal, label)
	case hostfunc.HostKindFailure:
		return failureValue(v, h.FailureVal), nil
	case hostfunc.HostDate:
		return v.NewDate(timeClip(h.NumVal)), nil
	case hostfunc.HostRegExp:
		re, err, failed := v.NewRegExp(runText(h.StrVal), h.RegExpFlags)
		if failed {
			return vm.UndefValue(), &thrown{err}
		}
		return re, nil
	case hostfunc.HostURL:
		u, ok := web.NewURL(v, h.URLVal)
		if !ok {
			return vm.UndefValue(), &thrown{v.TypeError(label + " produced an invalid URL '" + h.URLVal + "'.")}
		}
		return u, nil
	case hostfunc.HostSearchParams, hostfunc.HostHeaders:
		list := make([]web.Pair, len(h.PairsVal))
		for i, p := range h.PairsVal {
			list[i] = web.Pair{Name: p.Name, Value: p.Value}
		}
		if h.Kind == hostfunc.HostHeaders {
			// As new Headers(...) leaves them: lowercase names, and values
			// without surrounding HTTP whitespace.
			for i := range list {
				list[i].Name = asciiLower(list[i].Name)
				list[i].Value = strings.Trim(list[i].Value, "\t\n\r ")
			}
			return web.NewHeaders(v, list), nil
		}
		return web.NewParams(v, list), nil
	case hostfunc.HostBytes, hostfunc.HostBuffer:
		return bytes.NewBytes(v, append([]byte{}, h.BytesVal...), h.Kind == hostfunc.HostBuffer), nil
	case hostfunc.HostKindTypedArray:
		return typedFromHost(v, h.TypedVal, label, l)
	case hostfunc.HostResponse:
		return responseFromHost(b, h.ResponseVal, label, depth)
	}
	return vm.UndefValue(), &thrown{v.TypeError(label + " produced a value IsoJS cannot hold yet.")}
}

// timeClip is ECMAScript TimeClip.
func timeClip(t float64) float64 {
	if math.IsNaN(t) || math.Abs(t) > 8.64e15 {
		return math.NaN()
	}
	return math.Trunc(t) + 0
}

// functionFromHost wraps host function f at label with its own properties.
func functionFromHost(b *HostBoundary, f *hostfunc.HostFunction, label string, depth int, l *lends) (vm.Value, *thrown) {
	// Wrap the function, then define its own properties on the wrapper.
	v := b.v
	if f == nil {
		return vm.UndefValue(), nil
	}
	fn := wrapHost(b, f, label)
	for _, p := range f.GetProperties() {
		val, err := fromHost(b, &p.Value, label+"."+p.Key.ToStringLossy(), depth+1, l)
		if err != nil {
			return vm.UndefValue(), err
		}
		v.Define(fn.Obj(), v.Atoms.Intern(runText(p.Key)), val)
	}
	return fn, nil
}

// typedFromHost makes a host typed array a program view. Over a handle the
// call lent, it shares the program's storage; over any other it takes the
// handle's bytes as new storage, which later views over the same handle
// share.
func typedFromHost(v *vm.Vm, t *hostfunc.TypedArray, label string, l *lends) (vm.Value, *thrown) {
	// A missing array crosses as undefined; a call with no lends has none.
	if t == nil {
		return vm.UndefValue(), nil
	}
	if l == nil {
		l = &lends{}
	}

	// Find the storage the handle lends, or take its bytes as new storage.
	store, ok := l.storeOf(t.Shared())
	if !ok {
		store = bytes.NewStorage(v, t.Shared().Take())
		l.list = append(l.list, lend{store, t.Shared()})
	}

	// Refuse a view past its bytes.
	elem := elemOf(t.Kind())
	if t.Start()+t.ByteLen() > len(bytes.Storage(v, store)) {
		msg := label + " returned a " + t.Kind().Name() + " whose bytes are gone: a typed array a host function gets is only valid during that call."
		return vm.UndefValue(), &thrown{v.TypeError(msg)}
	}

	// View the storage; a new ArrayBuffer's storage belongs to its view.
	val := bytes.ViewValue(v, bytes.Bytes{Store: store, Start: t.Start(), Len: t.Len(), Elem: elem})
	if elem == bytes.ElemArrayBuffer && v.Obj(store).Proto == vm.NoID {
		v.Obj(store).Proto = val.Obj()
	}
	return val, nil
}

// asciiLower lowercases the ASCII letters of s, as Rust's to_ascii_lowercase.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// templateRaw is the raw strings of a tagged template's strings array in
// args[0]: one of the template objects the program made, whose fixed raw
// holds them. A plain array with a raw is not one, and gives nil.
func templateRaw(v *vm.Vm, args []vm.Value) []hostfunc.HostString {
	// Find the template object, then its raw array.
	if len(args) == 0 || args[0].Kind != vm.KindObj {
		return nil
	}
	id := args[0].Obj()
	if v.Obj(id).Kind != vm.ObjArray || !slices.Contains(v.TemplateObjsRef(), id) {
		return nil
	}
	raw, err := v.Get(id, v.Atoms.Intern("raw"))
	if err != nil || raw.Kind != vm.KindObj || v.Obj(raw.Obj()).Kind != vm.ObjArray {
		return nil
	}

	// Copy each string out.
	items := v.Obj(raw.Obj()).Items
	out := make([]hostfunc.HostString, len(items))
	for i, s := range items {
		if s.Kind != vm.KindStr {
			return nil
		}
		out[i] = hostString(v.Text(s.Str()))
	}
	return out
}

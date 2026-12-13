package host

// Obj is a heap object: its prototype, own properties and kind payload.
type Obj struct {
	// Kind selects the kind payload.
	Kind ObjKind
	// Proto is the prototype object, or NoID for null.
	Proto ID
	// Extensible reports that new properties may be added.
	Extensible bool
	// Props are the own properties in insertion order.
	Props []PropEntry

	// Elems holds an array's elements. This and the fields below are the kind payloads; only those matching Kind are set.
	Elems []Value
	// Closure is the payload of a function.
	Closure *Closure
	// Native is the payload of a native function.
	Native *NativeFn
	// Bound is the payload of a bound function.
	Bound *BoundFn
	// Promise is the payload of a promise.
	Promise *Promise
	// Entries is the payload of a Map or Set.
	Entries []MapEntry
	// Buffer is the payload of an ArrayBuffer.
	Buffer *ArrayBuffer
	// View is the payload of a typed array or DataView.
	View *TypedArray
	// Proxy is the payload of a Proxy.
	Proxy *ProxyData
	// Namespace is the payload of a module namespace.
	Namespace *NamespaceData
	// Coroutine indexes VM.Coroutines for a generator.
	Coroutine uint32
	// Prim is a boxed primitive, or a Date's time value.
	Prim Value
	// Source and Flags are a RegExp's pattern and flags.
	Source string
	// Flags is a RegExp's flags.
	Flags string
	// Failure is an error's record of where it failed, when it has one.
	Failure *ErrorInfo
}

// NewObj returns an empty extensible object of kind with prototype proto.
func NewObj(kind ObjKind, proto ID) Obj {
	return Obj{Kind: kind, Proto: proto, Extensible: true}
}

// Find returns the index of the own property key.
func (o *Obj) Find(key Atom) (int, bool) {
	for i := range o.Props {
		if o.Props[i].Key == key {
			return i, true
		}
	}
	return -1, false
}

// Own returns the own property key.
func (o *Obj) Own(key Atom) (PropEntry, bool) {
	if i, ok := o.Find(key); ok {
		return o.Props[i], true
	}
	return PropEntry{}, false
}

// Put defines or replaces the own data property key, keeping its position
// when it already exists.
func (o *Obj) Put(key Atom, v Value, flags PropFlags) {
	entry := PropEntry{Key: key, Value: v, Flags: flags &^ PropAccessor}
	if i, ok := o.Find(key); ok {
		o.Props[i] = entry
		return
	}
	o.Props = append(o.Props, entry)
}

// Delete removes the own property key, reporting whether it existed.
func (o *Obj) Delete(key Atom) bool {
	i, ok := o.Find(key)
	if !ok {
		return false
	}
	o.Props = append(o.Props[:i], o.Props[i+1:]...)
	return true
}

// IsCallable reports whether the object can be called.
func (o *Obj) IsCallable() bool { return o.Kind.IsCallable() }

package rt

// Object is a heap-allocated JavaScript object.
type Object struct {
	// ID is the index of the object in the VM heap.
	ID Id
	// Proto is the heap id of the prototype, where 0 means a null prototype.
	Proto Id
	// Kind selects which of the fields below the object uses.
	Kind ObjKind
	// Flags holds the integrity and capability flags.
	Flags ObjFlags
	// Props holds the own properties in definition order.
	Props []Property
	// PropIndex maps a property key to its position in Props.
	PropIndex map[string]int
	// ArrayItems holds the elements of an array object.
	ArrayItems []Value
	// Native is the Go function that implements a native function object.
	Native NativeFn
	// NativeData is the data value a native function was created with.
	NativeData Value
	// FnName is the name of a function object.
	FnName string
	// FnLen is the length of a function object.
	FnLen int
	// IsAsync marks an async function.
	IsAsync bool
	// IsGen marks a generator function.
	IsGen bool
	// BoundThis is the this value of a bound function.
	BoundThis Value
	// BoundFn is the heap id of the function a bound function calls.
	BoundFn Id
	// BoundArgs holds the leading arguments of a bound function.
	BoundArgs []Value
	// ErrorName is the name of an error object.
	ErrorName string
	// ErrorMsg is the message of an error object.
	ErrorMsg string
	// MapData holds the entries of a Map or Set.
	MapData *OrderedMap
	// BytesData describes the ArrayBuffer, DataView, or typed array view.
	BytesData *Bytes
	// Storage holds the bytes of a storage object.
	Storage []byte
	// RegExpData holds the state of a RegExp object, owned by the regexp built-in.
	RegExpData any
	// IterTarget is the heap id of the object an iterator walks.
	IterTarget Id
	// IterPos is the position of an iterator in its target.
	IterPos int
	// IterKind selects whether an iterator yields keys, values, or entries.
	IterKind IterKind
	// PrimVal is the primitive value wrapped by a Boolean, Number, or String
	// object.
	PrimVal Value
}

// NewObject constructs an initialized Object with a given prototype and kind.
func NewObject(id, proto Id, kind ObjKind) *Object {
	return &Object{
		ID:        id,
		Proto:     proto,
		Kind:      kind,
		PropIndex: make(map[string]int),
	}
}

// GetOwn returns the own property named key, if present.
func (o *Object) GetOwn(key string) (Property, bool) {
	if idx, ok := o.PropIndex[key]; ok {
		return o.Props[idx], true
	}
	return Property{}, false
}

// SetOwn inserts or updates an own data property on o.
func (o *Object) SetOwn(key string, val Value, flags PropFlags) {
	if o.PropIndex == nil {
		o.PropIndex = make(map[string]int)
	}
	if idx, ok := o.PropIndex[key]; ok {
		o.Props[idx].Value = val
		o.Props[idx].Flags = flags
		return
	}
	o.PropIndex[key] = len(o.Props)
	o.Props = append(o.Props, Property{Key: key, Value: val, Flags: flags})
}

// DefineAccessor defines an own getter/setter property on o.
func (o *Object) DefineAccessor(key string, get, set Value, flags PropFlags) {
	// Mark the property as an accessor, then replace the getter and setter of an
	// existing property, or append a new property.
	if o.PropIndex == nil {
		o.PropIndex = make(map[string]int)
	}
	flags |= PropAccessor
	o.Flags |= ObjHasAccessors
	if idx, ok := o.PropIndex[key]; ok {
		o.Props[idx].Get = get
		o.Props[idx].Set = set
		o.Props[idx].Flags = flags
		return
	}
	o.PropIndex[key] = len(o.Props)
	o.Props = append(o.Props, Property{Key: key, Get: get, Set: set, Flags: flags})
}

// DeleteOwn removes a configurable own property from o.
func (o *Object) DeleteOwn(key string) bool {
	// Succeed when the property is absent, and fail when it is not configurable.
	// Otherwise remove it and renumber the properties after it.
	idx, ok := o.PropIndex[key]
	if !ok {
		return true
	}
	if o.Props[idx].Flags&PropConfigurable == 0 {
		return false
	}
	delete(o.PropIndex, key)
	o.Props = append(o.Props[:idx], o.Props[idx+1:]...)
	for i := idx; i < len(o.Props); i++ {
		o.PropIndex[o.Props[i].Key] = i
	}
	return true
}

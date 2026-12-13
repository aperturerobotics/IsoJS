package rt

// Object is a heap-allocated JavaScript object.
type Object struct {
	ID         Id
	Proto      Id // 0 means null prototype
	Kind       ObjKind
	Flags      ObjFlags
	Props      []Property
	PropIndex  map[string]int
	ArrayItems []Value
	Native     NativeFn
	NativeData Value
	FnName     string
	FnLen      int
	IsAsync    bool
	IsGen      bool
	BoundThis  Value
	BoundFn    Id
	BoundArgs  []Value
	ErrorName  string
	ErrorMsg   string
	MapData    *OrderedMap
	BytesData  *Bytes
	Storage    []byte
	RegExpData any
	IterTarget Id
	IterPos    int
	IterKind   IterKind
	PrimVal    Value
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

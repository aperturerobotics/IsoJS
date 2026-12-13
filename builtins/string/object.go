package strbuiltin

// Object is a heap-allocated object.
type Object struct {
	// Kind is the kind of object, which selects how its other fields are used.
	Kind ObjKind
	// Proto is the prototype of the object.
	Proto ObjID

	props []Property
	index map[PropKey]int

	// Items holds the elements of an array.
	Items []Value

	// Fn is the native function that runs when a function object is called.
	Fn NativeFunc
	// Name is the name of a function object.
	Name string
	// Length is the declared parameter count of a function object.
	Length int
	// Data is an extra value slot of the object that this package never reads.
	Data Value
	// Fast is the fast-path identity of a native Math function, or FastNone.
	Fast FastMath
	// NotCallback excludes the function from callback sites; wrap it in an arrow
	// function instead.
	NotCallback bool

	// RegExp holds the compiled pattern of a RegExp object.
	RegExp *RegExpData

	// Time holds the time value of a Date object.
	Time float64

	// Iterator slots: the iterated string or array and the next position.
	iterText   string
	iterTarget ObjID
	iterPos    int
}

// Prop returns the own property with key, if present.
func (o *Object) Prop(key PropKey) (*Property, bool) {
	if i, ok := o.index[key]; ok {
		return &o.props[i], true
	}
	return nil, false
}

// Props returns the own properties of o in insertion order.
func (o *Object) Props() []Property { return o.props }

func (o *Object) setProp(p Property) {
	if i, ok := o.index[p.Key]; ok {
		o.props[i] = p
		return
	}
	if o.index == nil {
		o.index = make(map[PropKey]int)
	}
	o.index[p.Key] = len(o.props)
	o.props = append(o.props, p)
}

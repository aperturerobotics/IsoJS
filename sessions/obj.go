package sessions

// Obj is a heap-allocated JavaScript object.
type Obj struct {
	// Proto is the prototype, or nil when there is none.
	Proto *ObjID
	// Flags are the object's flag bits.
	Flags uint16
	// Kind says what sort of object this is, and so which of the fields below are
	// set.
	Kind ObjKind
	// Props is the object's own properties in order.
	Props []Prop
	// Items is the elements of an array or arguments object.
	Items []Value
	// Closure is the data of a closure.
	Closure *ClosureData
	// Native is the data of a native function.
	Native *NativeData
	// Bytes is the data of a typed array, ArrayBuffer or DataView.
	Bytes *BytesData
	// DateMs is the time value of a Date in milliseconds.
	DateMs float64
	// RegExp is the data of a regular expression.
	RegExp *RegExpData
	// MapLive is the number of entries a Map or Set holds.
	MapLive int
	// HostHooks are the get, set and delete hooks of a host items object.
	HostHooks [3]Value // [get, set, delete] for ObjHostItems
	// Marked is set when the collector has reached the object in the current
	// cycle.
	Marked bool
	// Freed is set once the collector has swept the object, and the slot is dead.
	Freed bool
}

// PropFind returns a pointer to the own property matching key, or nil.
func (o *Obj) PropFind(key Atom) *Prop {
	for i := range o.Props {
		if o.Props[i].Key == key {
			return &o.Props[i]
		}
	}
	return nil
}

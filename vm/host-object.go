package vm

// An ObjHost object keeps its whole state in a Data payload that a host
// built-in package owns, such as a URL, URLSearchParams or Headers. The VM
// identifies it only through the interfaces below and Tagged, so the payload
// type alone decides what the object is.

// ExoticSource is implemented by the Data payload of a host object that a
// live exotic iterator steps over, as psychoscript's web iter_step does for
// URLSearchParams and Headers.
type ExoticSource interface {
	// ExoticStep returns the item at pos shaped by kind, or false once pos is
	// past the end. It reads the payload as it is now, so writes made during
	// iteration are seen.
	ExoticStep(v *Vm, pos int, kind IterKind) (Value, bool)
	// IterTag is the Object.prototype.toString tag of an iterator over the
	// object, such as "Headers Iterator".
	IterTag() string
}

// Inspected is implemented by the Data payload of a host object with its own
// console form, as psychoscript's exotic inspect gives a URL its href.
type Inspected interface {
	// JSInspect returns the console text of the object.
	JSInspect(v *Vm) string
}

// NewHost allocates an ObjHost object with prototype proto holding data.
func (v *Vm) NewHost(proto Id, data any) Id {
	obj := NewObj(proto, ObjHost)
	obj.SetData(data)
	return v.Alloc(obj)
}

// HostData returns the Data payload of val when val is an ObjHost object.
func (v *Vm) HostData(val Value) (any, bool) {
	if val.Kind != KindObj {
		return nil, false
	}
	obj := v.Heap.Get(val.Obj())
	if obj.Kind != ObjHost {
		return nil, false
	}
	return obj.Data(), true
}

// DefineAccessor creates or replaces a non-enumerable, configurable accessor
// property of id with getter get and setter set; an undefined set leaves the
// property without a setter.
func (v *Vm) DefineAccessor(id Id, key Atom, get, set Value) {
	// Install the getter, and stop there when no setter is given.
	v.DefineGetter(id, key, get)
	if set.Kind == KindUndef {
		return
	}
	p, _ := v.Heap.Get(id).Props.Get(key)
	v.Heap.SetAccessor(p, v.Heap.Getter(p), &set)
}

// OnlyGetterError is the TypeError for a write of key to receiver when the
// property has only a getter.
func (v *Vm) OnlyGetterError(receiver Value, key Atom) error {
	return v.Throw(v.onlyGetterError(receiver, key))
}

// SlotWritten is implemented by the Data payload of an object that keeps a
// property in an internal slot behind a getter-only accessor on its
// prototype, as psychoscript's exotic set_prop keeps a RegExp's lastIndex.
// A write that reaches the accessor goes to the slot instead of failing.
type SlotWritten interface {
	// JSSetSlot stores val in the slot named key. It reports false when key
	// names no slot of the payload, leaving the write to fail as usual.
	JSSetSlot(v *Vm, key Atom, val Value) (bool, error)
}

// Texted is implemented by the Data payload of a host object with its own
// text when a built-in converts it without program code, as psychoscript's
// builtin_string gives a URL its href.
type Texted interface {
	// JSText returns the object's text.
	JSText(v *Vm) string
}

// JSONValued is implemented by the Data payload of a host object that
// JSON.stringify writes as another value, as psychoscript's exotic
// json_value writes Headers as an object of their entries.
type JSONValued interface {
	// JSONValue returns the value JSON.stringify writes in the object's place.
	JSONValue(v *Vm) Value
}

// Cloned is implemented by an object's Data payload that structuredClone
// copies whole, as psychoscript's clone_regexp copies a RegExp.
type Cloned interface {
	// JSClone allocates and returns a fresh object holding a copy of the
	// payload, with none of the original's own properties.
	JSClone(v *Vm) Value
}

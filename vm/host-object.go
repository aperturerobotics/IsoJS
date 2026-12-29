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

// AccessorIncompatible throws psychoscript's TypeError for the built-in
// accessor half callee, defined on owner as key, given receiver this of
// another kind (accessor_error and companion_error). The label is the name
// owner's constructor has, read without calling a getter, or empty when
// that is not a string. A read that reaches the half after OwnSlot handed it
// out finds no accessor marker in psychoscript, so its label is empty too.
func (v *Vm) AccessorIncompatible(callee, owner Id, key string, this Value) error {
	ctor := ""
	if v.getterRead != callee || v.Heap.Get(callee).Flags&FlagCompanion == 0 {
		if c := v.dataProp(owner, v.Names.Constructor); c.Kind == KindObj {
			if n := v.dataProp(c.Obj(), v.Names.Name); n.Kind == KindStr {
				ctor = v.Text(n.Str())
			}
		}
	}
	return v.ThrowIncompatible(ctor+".prototype."+key, this)
}

// dataProp reads key along id's prototype chain as psychoscript's get_obj
// does for a built-in outside with_reads: a data property's value or a
// function's virtual name or length, and undefined for an accessor, whose
// getter it does not call.
func (v *Vm) dataProp(id Id, key Atom) Value {
	for cur := id; cur != NoID; cur = v.Heap.Get(cur).Proto {
		obj := v.Heap.Get(cur)
		if p, ok := obj.Props.Get(key); ok {
			if p.IsAccessor() {
				return UndefValue()
			}
			if p.Flags&PropPendingStack != 0 {
				return v.fixStack(cur, p)
			}
			return p.Value
		}
		if obj.Kind == ObjClosure || obj.Kind == ObjNative {
			if val, ok := v.funcVirtual(obj, key); ok {
				return val
			}
		}
	}
	return UndefValue()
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

// RegExpSnapshotted is implemented by a RegExp object's Data payload so
// SaveSnapshot preserves its pattern, flags, and lastIndex across snapshots.
type RegExpSnapshotted interface {
	// JSRegExpSnapshot returns the pattern source, canonical flags, and lastIndex.
	JSRegExpSnapshot() (source, flags string, lastIndex float64)
}

// HostSnapshot is the serialized form of a host-owned object payload such as
// a URL, URLSearchParams, Headers, or Iterator Helper. Every VM reference the
// payload holds goes in Refs, Vals, or Atoms so RestoreSnapshot validates all
// heap and table bounds before calling the host restorer.
type HostSnapshot struct {
	// Kind names the host payload type, such as "web.URL" or "iterator.Helper".
	Kind string
	// Refs holds object Ids referenced by the payload, or NoID.
	Refs []Id
	// Vals holds VM Values referenced by the payload.
	Vals []Value
	// Atoms holds interned Atoms referenced by the payload.
	Atoms []Atom
	// Strs holds Go strings owned by the payload.
	Strs []string
	// Ints holds signed integer fields owned by the payload.
	Ints []int64
	// Floats holds float64 fields owned by the payload.
	Floats []float64
	// Bools holds boolean fields owned by the payload.
	Bools []bool
}

// HostSnapshotted is implemented by a host built-in object's Data payload so
// SaveSnapshot preserves its internal state across snapshots.
type HostSnapshotted interface {
	// JSHostSnapshot encodes the payload state into a HostSnapshot.
	JSHostSnapshot() HostSnapshot
}

// HostRestorer rebuilds a host built-in object's Data payload from its
// validated HostSnapshot during RestoreSnapshot.
type HostRestorer func(HostSnapshot) (any, error)

// RegisterHostSnapshot registers fn to restore host payloads saved with kind.
func (v *Vm) RegisterHostSnapshot(kind string, fn HostRestorer) {
	if v.hostRestorers == nil {
		v.hostRestorers = make(map[string]HostRestorer)
	}
	v.hostRestorers[kind] = fn
}

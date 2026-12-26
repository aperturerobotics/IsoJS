package vm

import "strconv"

// This file is the wrapper object of a primitive: Object(1), new String('a')
// and the like. Only a session with standard JavaScript's globals makes one,
// as psychoscript refuses to. A wrapper is an ObjWrapper whose Items holds the
// one primitive, so the collector, the heap meter and a snapshot read it as
// they read an array's element.
//
// A String wrapper also has the string's length and code units as own
// properties. No table holds them, so wrapping a long string costs nothing;
// every read and write of an own property asks wrapperSlot first.

// Standard reports whether the session has standard JavaScript's globals (see
// GlobalObj), and so follows the language standard where psychoscript limits
// it.
func (v *Vm) Standard() bool { return v.GlobalObj != NoID }

// Wrap is ToObject of val: a new wrapper object of a primitive, or val itself
// when it is an object, null or undefined.
func (v *Vm) Wrap(val Value) Value {
	if val.Kind == KindObj || val.IsNullish() {
		return val
	}
	id, obj := v.newObject(v.ProtoOf(val), ObjWrapper)
	obj.Items = append(v.Heap.literalItems(1), val)
	return ObjValue(id)
}

// Unwrap returns the primitive val wraps, or val itself when it is not a
// wrapper object.
func (v *Vm) Unwrap(val Value) Value {
	if val.Kind == KindObj {
		if obj := v.Heap.Get(val.Obj()); obj.Kind == ObjWrapper {
			return obj.Items[0]
		}
	}
	return val
}

// WrapPrototypes makes String.prototype, Number.prototype and
// Boolean.prototype wrappers of the empty string, zero and false, as the
// language standard has them.
func (v *Vm) WrapPrototypes() {
	for _, p := range [...]struct {
		id  Id
		val Value
	}{
		{v.Realm.StringProto, v.StaticStr("")},
		{v.Realm.NumberProto, NumValue(0)},
		{v.Realm.BooleanProto, BoolValue(false)},
	} {
		obj := v.Heap.Get(p.id)
		obj.Kind, obj.Items = ObjWrapper, []Value{p.val}
	}
}

// StringSlot returns own property key of string str: its length or the code
// unit at an index. Both are read-only and fixed.
func (v *Vm) StringSlot(str StrID, key Atom) (OwnSlot, bool) {
	// The length is hidden and a unit is listed.
	if IsSymbolAtom(key) {
		return OwnSlot{}, false
	}
	if key == v.Names.Length {
		n, _ := v.Atoms.unitInfo(str)
		return OwnSlot{Value: NumValue(float64(n))}, true
	}
	if idx, ok := v.Atoms.AtomIndex(key); ok {
		if u, ok := v.Atoms.UnitAt(str, idx); ok {
			return OwnSlot{Value: v.CharStr(u), Enumerable: true}, true
		}
	}
	return OwnSlot{}, false
}

// wrapperSlot is StringSlot of the string obj wraps; no other object has one.
func (v *Vm) wrapperSlot(obj *Obj, key Atom) (OwnSlot, bool) {
	if obj.Kind != ObjWrapper || obj.Items[0].Kind != KindStr {
		return OwnSlot{}, false
	}
	return v.StringSlot(obj.Items[0].Str(), key)
}

// AppendUnitKeys appends the index keys of string str's code units to dst, or
// stops with the error that ends the run. In standard JavaScript each key
// costs a step; psychoscript lists them without one.
func (v *Vm) AppendUnitKeys(dst []Atom, str StrID) ([]Atom, error) {
	// Check the time and the heap too, which the steps alone do seldom.
	n, _ := v.Atoms.unitInfo(str)
	for i := range n {
		if v.Standard() {
			if err := v.Step(); err != nil {
				return dst, err
			}
		}
		if err := v.BudgetPoint(i, 1023); err != nil {
			return dst, err
		}
		dst = append(dst, v.Atoms.Intern(strconv.Itoa(i)))
	}
	return dst, nil
}

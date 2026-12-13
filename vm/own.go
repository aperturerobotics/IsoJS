package vm

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// This file holds the own-property model the Object built-ins and the
// property-writing instructions share, ported from psychoscript's accessors.rs
// (own_slot, own_property_keys, property_descriptor, define_or_throw) and
// ops.rs (own_keys).
//
// Object.freeze, Object.seal and Object.preventExtensions only set the
// object's FlagFrozen, FlagSealed and FlagNonExtensible. The property flags
// stay as defined, and OwnSlot folds the object flags in, so every reader of
// an attribute goes through OwnSlot or checks the object flags itself.
//
// Symbol-keyed properties are stored under their "Symbol.<name>" text atom,
// so a key with that prefix counts as a symbol and is left out of string-key
// listings.

// symbolKeyPrefix marks the text atom of a well-known symbol key.
const symbolKeyPrefix = "Symbol."

// IsAccessor reports whether p is an accessor property. An accessor stores both
// halves; a missing half is nil or holds undefined.
func (p *Prop) IsAccessor() bool { return p.Getter != nil || p.Setter != nil }

// callableHalf returns the function stored in an accessor half, if any.
func callableHalf(h *Value) (Value, bool) {
	if h == nil || h.Kind != KindObj {
		return UndefValue(), false
	}
	return *h, true
}

// halfValue returns an accessor half as a JavaScript value: the function or undefined.
func halfValue(h *Value) Value {
	f, _ := callableHalf(h)
	return f
}

// IsSymbolKey reports whether key names a symbol-keyed property.
func (v *Vm) IsSymbolKey(key Atom) bool {
	return strings.HasPrefix(v.Atoms.Text(key), symbolKeyPrefix)
}

// OwnSlot is an own property as Object.getOwnPropertyDescriptor reports it,
// with the object's frozen and sealed flags applied.
type OwnSlot struct {
	// Value is a data property's value.
	Value Value
	// Get is an accessor's getter: a function or undefined.
	Get Value
	// Set is an accessor's setter: a function or undefined.
	Set Value
	// Accessor marks an accessor property.
	Accessor bool
	// Writable is false for accessors.
	Writable bool
	// Enumerable reports whether for-in and Object.keys list the property.
	Enumerable bool
	// Configurable reports whether the property can be deleted or redefined.
	Configurable bool
}

// OwnSlot returns the own property key of object id: an array's live element
// or length, or an ordinary property.
func (v *Vm) OwnSlot(id Id, key Atom) (OwnSlot, bool) {
	// Freezing makes every property read-only, and sealing or freezing makes
	// every property non-configurable.
	obj := v.Heap.Get(id)
	frozen := obj.Flags&FlagFrozen != 0
	fixed := obj.Flags&(FlagFrozen|FlagSealed) != 0

	// An array's length and elements live outside its property table.
	if obj.Kind == ObjArray {
		if key == v.Names.Length {
			return OwnSlot{Value: NumValue(float64(len(obj.Items))), Writable: !frozen}, true
		}
		if idx, ok := arrayIndex(v.Atoms.Text(key)); ok && idx < len(obj.Items) {
			if obj.Items[idx].Kind == KindUninit {
				return OwnSlot{}, false
			}
			return OwnSlot{Value: obj.Items[idx], Writable: !frozen, Enumerable: true, Configurable: !fixed}, true
		}
	}

	// An ordinary property reports its own flags with the object's applied.
	p, ok := obj.Props.Get(key)
	if !ok {
		return OwnSlot{}, false
	}
	s := OwnSlot{Enumerable: p.Flags&PropEnumerable != 0, Configurable: p.Flags&PropConfigurable != 0 && !fixed}
	if p.IsAccessor() {
		s.Accessor = true
		s.Get, s.Set = halfValue(p.Getter), halfValue(p.Setter)
		return s, true
	}
	s.Value = p.Value
	s.Writable = p.Flags&PropWritable != 0 && !frozen
	return s, true
}

// indexKey is an own property key that is an array index, for sorting.
type indexKey struct {
	idx int
	key Atom
}

// ownKeys lists object id's own keys in JavaScript order: array elements, an
// array's length, then integer keys ascending, other strings in insertion
// order, and symbols. With all false it lists only enumerable string keys.
func (v *Vm) ownKeys(id Id, all bool) []Atom {
	// An array's present elements come first, in index order.
	obj := v.Heap.Get(id)
	out := make([]Atom, 0, len(obj.Items)+len(obj.Props.List)+1)
	if obj.Kind == ObjArray {
		for i, el := range obj.Items {
			if el.Kind != KindUninit {
				out = append(out, v.Atoms.Intern(strconv.Itoa(i)))
			}
		}
		if all {
			out = append(out, v.Names.Length)
		}
	}

	// Sort the property table's keys into integer, string and symbol keys.
	var ints []indexKey
	var strs, syms []Atom
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if !all && p.Flags&PropEnumerable == 0 {
			continue
		}
		text := v.Atoms.Text(p.Key)
		if strings.HasPrefix(text, symbolKeyPrefix) {
			syms = append(syms, p.Key)
			continue
		}
		if idx, ok := arrayIndex(text); ok {
			ints = append(ints, indexKey{idx, p.Key})
			continue
		}
		strs = append(strs, p.Key)
	}

	// Integer keys go in ascending order, then strings, then symbols.
	slices.SortFunc(ints, func(a, b indexKey) int { return cmp.Compare(a.idx, b.idx) })
	for _, k := range ints {
		out = append(out, k.key)
	}
	out = append(out, strs...)
	if all {
		out = append(out, syms...)
	}
	return out
}

// OwnKeys returns object id's own enumerable string keys in JavaScript order:
// integer keys ascending, then the others in insertion order.
func (v *Vm) OwnKeys(id Id) []Atom { return v.ownKeys(id, false) }

// OwnPropertyKeys returns every own key of object id, enumerable or not, in
// JavaScript order, ending with the symbol keys.
func (v *Vm) OwnPropertyKeys(id Id) []Atom { return v.ownKeys(id, true) }

// HasOwn reports whether object id has own property key.
func (v *Vm) HasOwn(id Id, key Atom) bool {
	_, ok := v.OwnSlot(id, key)
	return ok
}

// KeyOf converts val to a property key (ToPropertyKey). A symbol value's Sym
// holds its key atom; any other value converts to its string text, so an
// object's toString or valueOf may run.
func (v *Vm) KeyOf(val Value) (Atom, error) {
	// A symbol is already a key, and an object first becomes a primitive.
	if val.Kind == KindSym {
		return Atom(val.Sym), nil
	}
	if val.Kind == KindObj {
		p, err := v.ToPrimitive(val, HintString)
		if err != nil {
			return 0, err
		}
		val = p
		if val.Kind == KindSym {
			return Atom(val.Sym), nil
		}
	}

	// Every other primitive keys by its text.
	s, errVal := v.toStringText(val)
	if errVal != nil {
		return 0, v.Throw(*errVal)
	}
	return v.Atoms.Intern(s), nil
}

// KeyValue returns the JavaScript value of property key: a symbol value for a
// symbol key, the inverse of KeyOf, and a string otherwise.
func (v *Vm) KeyValue(key Atom) Value {
	if v.IsSymbolKey(key) {
		return SymValue(uint32(key))
	}
	return v.AtomVal(key)
}

// HasProperty reports whether key is an own or inherited property of object
// id, as the in operator does.
func (v *Vm) HasProperty(id Id, key Atom) bool { return v.hasProperty(id, key) }

// DeleteProp deletes own property key of object id as the delete operator
// does, throwing when the property cannot be deleted.
func (v *Vm) DeleteProp(id Id, key Atom) error {
	if r := v.deleteObjProp(id, key); r.IsErr {
		return v.Throw(r.Err)
	}
	return nil
}

// RequireCallback checks that f may be passed to built-in name as a callback,
// throwing psychoscript's TypeError otherwise.
func (v *Vm) RequireCallback(f Value, name string) error {
	if v.SupportedCallback(f) {
		return nil
	}
	if v.TypeOf(f) == "function" {
		return v.ThrowTypeError(name + " cannot use this callable as a callback; wrap it in an arrow function, e.g. (value) => fn(value).")
	}
	return v.ThrowTypeError(name + " expects a function callback.")
}

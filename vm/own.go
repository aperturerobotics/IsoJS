package vm

import (
	"cmp"
	"slices"
	"strconv"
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
// Symbol-keyed properties are stored under the reserved symbol atoms (see
// SymIterator), which no string key interns to.

// IsAccessor reports whether p is an accessor property. An accessor stores both
// halves; a missing half is nil or holds undefined.
func (p *Prop) IsAccessor() bool { return p.acc != 0 }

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
	return v.Atoms.IsSymbol(key)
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

// ExposeOwnSlot is OwnSlot for a built-in that reads every own key, as
// psychoscript's own_slot does for getOwnPropertyDescriptor, defineProperty,
// defineProperties and isFrozen: a native accessor's halves become
// companions the program may hold, which marks them FlagCompanion. The
// enumerable-only readers (spread, assign, for-in) never reach a built-in
// accessor there and use OwnSlot.
func (v *Vm) ExposeOwnSlot(id Id, key Atom) (OwnSlot, bool) {
	s, ok := v.ownSlot(id, key)
	v.expose(s)
	return s, ok
}

// ExposeSlotFor is ExposeOwnSlot for a caller that can throw; see SlotFor.
func (v *Vm) ExposeSlotFor(id Id, key Atom) (OwnSlot, bool, error) {
	s, ok, err := v.SlotFor(id, key)
	v.expose(s)
	return s, ok, err
}

// expose marks the halves of accessor s as companions.
func (v *Vm) expose(s OwnSlot) {
	if s.Accessor {
		v.markCompanion(s.Get)
		v.markCompanion(s.Set)
	}
}

// markCompanion sets FlagCompanion on half when it is a native function.
func (v *Vm) markCompanion(half Value) {
	if half.Kind != KindObj {
		return
	}
	if obj := v.Heap.Get(half.Obj()); obj.Kind == ObjNative {
		obj.Flags |= FlagCompanion
	}
}

// OwnSlot returns the own property key of object id: an array's live element
// or length, or an ordinary property.
func (v *Vm) OwnSlot(id Id, key Atom) (OwnSlot, bool) { return v.ownSlot(id, key) }

// ownSlot is OwnSlot's body.
func (v *Vm) ownSlot(id Id, key Atom) (OwnSlot, bool) {
	// Freezing makes every property read-only, and sealing or freezing makes
	// every property non-configurable.
	obj := v.Heap.Get(id)
	frozen := obj.Flags&FlagFrozen != 0
	fixed := obj.Flags&(FlagFrozen|FlagSealed) != 0

	// An array's length and elements live outside its property table.
	if obj.Kind == ObjArray {
		if key == v.Names.Length {
			return OwnSlot{Value: NumValue(float64(v.arrayLen(obj))), Writable: !frozen}, true
		}
		if idx, ok := v.Atoms.AtomIndex(key); ok && idx < len(obj.Items) {
			if obj.Items[idx].Kind == KindUninit {
				return OwnSlot{}, false
			}
			return OwnSlot{Value: obj.Items[idx], Writable: !frozen, Enumerable: true, Configurable: !fixed}, true
		}
	}

	// An arguments object's present item is a plain element; a hole lets
	// any property a definition moved out of it show.
	if idx, ok := v.argItem(obj, key); ok && obj.Items[idx].Kind != KindUninit {
		return OwnSlot{Value: obj.Items[idx], Writable: !frozen, Enumerable: true, Configurable: !fixed}, true
	}

	// A String wrapper's length and units are read-only and fixed.
	if s, ok := v.wrapperSlot(obj, key); ok {
		return s, true
	}

	// A typed array's in-range elements are writable, enumerable and
	// configurable data; no other index is its own property.
	if b := typedView(obj); b != nil {
		if idx, ok := v.typedIndex(key); ok {
			if idx >= b.Len {
				return OwnSlot{}, false
			}
			return OwnSlot{Value: v.typedGet(id, b, idx), Writable: true, Enumerable: true, Configurable: true}, true
		}
	}

	// An ordinary property reports its own flags with the object's applied;
	// a function's virtual name and length are read-only and hidden.
	p, ok := obj.Props.Get(key)
	if !ok {
		if val, virtual := v.funcVirtual(obj, key); virtual {
			return OwnSlot{Value: val, Configurable: !fixed}, true
		}
		if pd := obj.Proxy(); pd != nil {
			return v.ownSlot(pd.Target, key)
		}
		return OwnSlot{}, false
	}
	s := OwnSlot{Enumerable: p.Flags&PropEnumerable != 0, Configurable: p.Flags&PropConfigurable != 0 && !fixed}
	if p.IsAccessor() {
		s.Accessor = true
		s.Get, s.Set = halfValue(v.Heap.Getter(p)), halfValue(v.Heap.Setter(p))
		return s, true
	}
	s.Value = p.Value
	if p.Flags&PropPendingStack != 0 {
		s.Value = v.fixStack(id, p)
	}
	s.Writable = p.Flags&PropWritable != 0 && !frozen
	return s, true
}

// funcVirtual returns a function's virtual name or length, as psychoscript
// keeps them for closures and natives (ops.rs get_obj): read from the
// closure's prototype or the native's data until a definition stores a real
// property or delete sets the matching flag. Any other object or key reports
// false.
func (v *Vm) funcVirtual(obj *Obj, key Atom) (Value, bool) {
	// Only a function without a real property for key and without the
	// matching deletion flag has the virtual property.
	var deleted ObjFlags
	switch key {
	case v.Names.Name:
		deleted = FlagNameDeleted
	case v.Names.Length:
		deleted = FlagLengthDeleted
	default:
		return UndefValue(), false
	}
	if obj.Flags&deleted != 0 {
		return UndefValue(), false
	}
	if _, ok := obj.Props.Get(key); ok {
		return UndefValue(), false
	}

	// The closure's prototype or the native's data holds the values.
	isName := key == v.Names.Name
	switch {
	case obj.Kind == ObjClosure && obj.Closure() != nil && isName:
		return v.AtomVal(obj.Closure().Proto.Name), true
	case obj.Kind == ObjClosure && obj.Closure() != nil:
		return NumValue(float64(obj.Closure().Proto.Length)), true
	case obj.Kind == ObjNative && obj.Native() != nil && isName:
		return v.StaticStr(obj.Native().Name), true
	case obj.Kind == ObjNative && obj.Native() != nil:
		return NumValue(float64(obj.Native().Length)), true
	}
	return UndefValue(), false
}

// indexKey is an own property key that is an array index, for sorting.
type indexKey struct {
	idx int
	key Atom
}

// ownKeys lists object id's own keys in JavaScript order: array or
// arguments elements, then integer keys ascending (a sparse array's far elements), an array's
// length, a function's length and name,
// other strings in insertion order, and symbols. With all false it lists only
// enumerable string keys. A run that a limit ends meanwhile gets a short list,
// for callers that cannot throw; its next step or check ends it.
func (v *Vm) ownKeys(id Id, all bool) []Atom {
	keys, _ := v.appendOwnKeys(nil, id, all)
	return keys
}

// appendOwnKeys is ownKeys appending to dst, which it grows once to hold
// every key, so a caller's buffer with room allocates nothing. It fails only
// when the run ends while it lists a long string's units.
func (v *Vm) appendOwnKeys(dst []Atom, id Id, all bool) ([]Atom, error) {
	// A Proxy lists its target's keys.
	obj := v.Heap.Get(id)
	if pd := obj.Proxy(); pd != nil {
		return v.appendOwnKeys(dst, pd.Target, all)
	}

	// An array's present elements come first, in index order.
	out := slices.Grow(dst, len(obj.Items)+len(obj.Props.List)+1)
	if obj.Kind == ObjArray || obj.Kind == ObjArguments {
		for i, el := range obj.Items {
			if el.Kind != KindUninit {
				out = append(out, v.Atoms.Intern(strconv.Itoa(i)))
			}
		}
	}
	text := obj.Kind == ObjWrapper && obj.Items[0].Kind == KindStr
	if text {
		var err error
		if out, err = v.AppendUnitKeys(out, obj.Items[0].Str()); err != nil {
			return out, err
		}
	}
	if b := typedView(obj); b != nil {
		for i := range b.Len {
			out = append(out, v.Atoms.Intern(strconv.Itoa(i)))
		}
	}

	// String keys go straight into out in table order, which is their
	// insertion order; integer and symbol keys, which most objects lack,
	// are set aside.
	base := len(out)
	var ints []indexKey
	var syms []Atom
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if !all && p.Flags&PropEnumerable == 0 {
			continue
		}
		if obj.Kind == ObjArray && p.Key == v.Names.Length {
			continue
		}
		if v.Atoms.IsSymbol(p.Key) {
			syms = append(syms, p.Key)
			continue
		}
		if idx, ok := v.Atoms.AtomIndex(p.Key); ok {
			ints = append(ints, indexKey{idx, p.Key})
			continue
		}
		out = append(out, p.Key)
	}

	// Integer keys in ascending order, then an array's or string's length or a
	// function's length and name where psychoscript lists them, lead the
	// strings: collect them and insert them before the strings in one move.
	var leadBuf [4]Atom
	lead := leadBuf[:0]
	slices.SortFunc(ints, func(a, b indexKey) int { return cmp.Compare(a.idx, b.idx) })
	for _, k := range ints {
		lead = append(lead, k.key)
	}
	if (obj.Kind == ObjArray || text) && all {
		lead = append(lead, v.Names.Length)
	}
	if obj.Kind == ObjClosure || obj.Kind == ObjNative {
		var strs []Atom
		lead, strs = v.leadFunctionKeys(obj, lead, out[base:], all)
		out = out[:base+len(strs)]
	}
	if len(lead) > 0 {
		out = slices.Insert(out, base, lead...)
	}

	// Symbol keys come last.
	if all {
		out = append(out, syms...)
	}
	return out, nil
}

// leadFunctionKeys moves a function's length and name from strs to the end
// of lead, adding its virtual ones when all is set, since they are never
// enumerable. It filters strs in place and returns the rest.
func (v *Vm) leadFunctionKeys(obj *Obj, lead, strs []Atom, all bool) ([]Atom, []Atom) {
	// Take the real length and name out of strs in one pass.
	var hasLength, hasName bool
	rest := strs[:0]
	for _, k := range strs {
		switch k {
		case v.Names.Length:
			hasLength = true
		case v.Names.Name:
			hasName = true
		default:
			rest = append(rest, k)
		}
	}

	// Virtual ones take the same places.
	if !hasLength && all {
		_, hasLength = v.funcVirtual(obj, v.Names.Length)
	}
	if !hasName && all {
		_, hasName = v.funcVirtual(obj, v.Names.Name)
	}
	if hasLength {
		lead = append(lead, v.Names.Length)
	}
	if hasName {
		lead = append(lead, v.Names.Name)
	}
	return lead, rest
}

// IsIndexKey reports whether key is an array index, which JavaScript order
// puts before the other string keys.
func (v *Vm) IsIndexKey(key Atom) bool {
	if v.IsSymbolKey(key) {
		return false
	}
	_, ok := v.Atoms.AtomIndex(key)
	return ok
}

// OwnKeys returns object id's own enumerable string keys in JavaScript order:
// integer keys ascending, then the others in insertion order.
func (v *Vm) OwnKeys(id Id) []Atom { return v.ownKeys(id, false) }

// AppendOwnKeys appends OwnKeys(id) to dst and returns the result, growing
// dst once when it lacks room: a caller that converts the keys at once can
// list them in a buffer on its stack.
func (v *Vm) AppendOwnKeys(dst []Atom, id Id) []Atom {
	keys, _ := v.appendOwnKeys(dst, id, false)
	return keys
}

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
	// A built-in converts an object key where psychoscript can restart it,
	// never inline as an operator may (see inlineConvert); an opaque key
	// keys by its text as propKey has it.
	if val.Kind == KindObj && !v.OpaqueOperand(val) {
		prim, err := v.toPrimitive(val, HintString)
		if err != nil {
			return 0, v.Throw(v.atSite(v.ErrorValue(err), SiteKey))
		}
		val = prim
	}
	a, thrown := v.propKey(val)
	if thrown != nil {
		return 0, v.Throw(*thrown)
	}
	return a, nil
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

// AppendDataEntries appends the enumerable own string keys of object id and
// their values to keys and vals, in key order, when id is an ordinary object
// whose properties are all data and none an integer key or a pending stack:
// such a read runs no code and needs no sort, so one pass over the property
// list gives what listing the keys and reading each would. Otherwise it
// reports false and returns keys and vals as they came, for the caller to
// read the keys one at a time.
func (v *Vm) AppendDataEntries(keys []Atom, vals []Value, id Id) ([]Atom, []Value, bool) {
	// Only an ordinary object's own table.
	obj := v.Heap.Get(id)
	if obj.Kind != ObjOrdinary {
		return keys, vals, false
	}

	// Take each entry in table order, giving up on any that needs code or
	// a sort.
	n := len(keys)
	keys, vals = slices.Grow(keys, len(obj.Props.List)), slices.Grow(vals, len(obj.Props.List))
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		keep, ok := v.dataEntry(p)
		if !ok {
			return keys[:n], vals[:n], false
		}
		if keep {
			keys, vals = append(keys, p.Key), append(vals, p.Value)
		}
	}
	return keys, vals, true
}

// dataEntry reports whether property p of an ordinary object is one of its
// entries, an enumerable string key, and ok false when reading the
// entries in table order would differ from listing and reading each: p
// is an accessor, a pending stack or an integer key, which sorts first.
func (v *Vm) dataEntry(p *Prop) (keep, ok bool) {
	if p.IsAccessor() || p.Flags&PropPendingStack != 0 {
		return false, false
	}
	if p.Flags&PropEnumerable == 0 || v.Atoms.IsSymbol(p.Key) {
		return false, true
	}
	if _, isIndex := v.Atoms.AtomIndex(p.Key); isIndex {
		return false, false
	}
	return true, true
}

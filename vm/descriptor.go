package vm

import "fmt"

// This file reads and applies property descriptors for
// Object.defineProperty and Object.getOwnPropertyDescriptor, ported from
// psychoscript's accessors.rs (property_descriptor, define_or_throw,
// descriptor_object).

// Descriptor is a property descriptor read from a JavaScript object; each Has
// field records whether the object named that field.
type Descriptor struct {
	// Value is the value field, valid when HasValue.
	Value Value
	// Get is the get field, valid when HasGet: a function or undefined.
	Get Value
	// Set is the set field, valid when HasSet: a function or undefined.
	Set Value
	// Writable is the writable field, valid when HasWritable.
	Writable bool
	// Enumerable is the enumerable field, valid when HasEnumerable.
	Enumerable bool
	// Configurable is the configurable field, valid when HasConfigurable.
	Configurable bool
	// HasValue records that the descriptor named value.
	HasValue bool
	// HasGet records that the descriptor named get.
	HasGet bool
	// HasSet records that the descriptor named set.
	HasSet bool
	// HasWritable records that the descriptor named writable.
	HasWritable bool
	// HasEnumerable records that the descriptor named enumerable.
	HasEnumerable bool
	// HasConfigurable records that the descriptor named configurable.
	HasConfigurable bool
}

// IsAccessor reports whether d describes an accessor.
func (d *Descriptor) IsAccessor() bool { return d.HasGet || d.HasSet }

// IsData reports whether d describes a data property.
func (d *Descriptor) IsData() bool { return d.HasValue || d.HasWritable }

// makesConfigurable reports whether d names configurable as true.
func (d *Descriptor) makesConfigurable() bool { return d.HasConfigurable && d.Configurable }

// makesEnumerable reports whether d names enumerable as true.
func (d *Descriptor) makesEnumerable() bool { return d.HasEnumerable && d.Enumerable }

// ToDescriptor reads a property descriptor from val (ToPropertyDescriptor),
// running getters, in the order the specification gives.
func (v *Vm) ToDescriptor(val Value) (Descriptor, error) {
	// Only an object describes a property, and a namespace of host
	// functions is not one, as psychoscript's property_descriptor refuses.
	var d Descriptor
	if val.Kind != KindObj || v.IsNamespace(val) {
		return d, v.ThrowTypeError("Property description must be an object: " + v.DescribeValue(val))
	}

	// Read each field the object or its prototypes name, running getters.
	id := val.Obj()
	n := &v.Names
	for i, key := range [...]Atom{n.Enumerable, n.Configurable, n.Value, n.Writable, n.Get, n.Set} {
		x, has, err := v.descriptorField(id, key)
		if err != nil {
			return d, err
		}
		if !has {
			continue
		}
		switch i {
		case 0:
			d.Enumerable, d.HasEnumerable = v.Truthy(x), true
		case 1:
			d.Configurable, d.HasConfigurable = v.Truthy(x), true
		case 2:
			d.Value, d.HasValue = x, true
		case 3:
			d.Writable, d.HasWritable = v.Truthy(x), true
		default:
			if x.Kind != KindUndef && !v.IsCallable(x) {
				what := "Getter"
				if i == 5 {
					what = "Setter"
				}
				return d, v.ThrowTypeError(what + " must be a function: " + v.DescribeValue(x))
			}
			if i == 4 {
				d.Get, d.HasGet = x, true
			} else {
				d.Set, d.HasSet = x, true
			}
		}
	}

	// A descriptor is an accessor or data, never both.
	if d.IsAccessor() && d.IsData() {
		return d, v.ThrowTypeError("Invalid property descriptor. Cannot both specify accessors and a value or writable attribute.")
	}
	return d, nil
}

// descriptorField reads field key of descriptor object id as
// ToPropertyDescriptor does, HasProperty then Get, reporting whether the
// object or a prototype names it. While the chain holds only ordinary
// objects with plain data fields, both steps read the same property lists,
// so one walk answers them; an accessor, a pending stack value or any other
// kind of object takes the general HasProperty and Get from the start.
func (v *Vm) descriptorField(id Id, key Atom) (Value, bool, error) {
	// Walk the ordinary chain, answering a data field where it stands.
	for cur := id; cur != NoID; {
		obj := v.Heap.Get(cur)
		if obj.Kind != ObjOrdinary {
			break
		}
		if p, ok := obj.Props.Get(key); ok {
			if p.IsAccessor() || p.Flags&PropPendingStack != 0 {
				break
			}
			return p.Value, true, nil
		}
		cur = obj.Proto
		if cur == NoID {
			return UndefValue(), false, nil
		}
	}

	// Fall back to the general lookup for anything the walk left open.
	if has, err := v.Has(id, key); err != nil || !has {
		return UndefValue(), false, err
	}
	x, err := v.Get(id, key)
	return x, true, err
}

// DescriptorObject builds the object Object.getOwnPropertyDescriptor returns
// for s (FromPropertyDescriptor).
func (v *Vm) DescriptorObject(s OwnSlot) Value {
	// The fields go in the order the specification lists them.
	id := v.NewObject()
	n := &v.Names
	put := func(key Atom, x Value) { v.defineOwn(id, key, x, PropDefault) }
	if s.Accessor {
		put(n.Get, s.Get)
		put(n.Set, s.Set)
	} else {
		put(n.Value, s.Value)
		put(n.Writable, BoolValue(s.Writable))
	}
	put(n.Enumerable, BoolValue(s.Enumerable))
	put(n.Configurable, BoolValue(s.Configurable))
	v.reshape(v.Heap.Get(id))
	return ObjValue(id)
}

// DefineOwnProperty applies descriptor d to own property key of object id
// (DefinePropertyOrThrow), throwing psychoscript's TypeErrors when the object
// refuses the change or its model cannot hold it.
func (v *Vm) DefineOwnProperty(id Id, key Atom, d Descriptor) error {
	// A Proxy's trap or its target takes the definition.
	if pd := v.Heap.Get(id).Proxy(); pd != nil {
		if pd.Handler != NoID && !v.hasTrap(pd, "defineProperty") {
			return v.DefineOwnProperty(pd.Target, key, d)
		}
		taken, err := v.DefineFor(id, key, d)
		if err == nil && !taken {
			err = v.Throw(v.refusal("defineProperty", key).Err)
		}
		return err
	}

	// Defining a protector slot clears the array-iteration protector.
	v.guard(id, key)

	// A data value must not make id reachable from itself.
	if d.HasValue {
		label := "Object assignment result"
		if v.Heap.Get(id).Kind == ObjArray {
			label = "Array assignment result"
		}
		if err := v.RejectCircular(id, d.Value, label); err != nil {
			return err
		}
		v.markContained(d.Value)
	}

	// Refuse a new property on a non-extensible object, or a change the
	// existing property's attributes forbid.
	cur, exists := v.ExposeOwnSlot(id, key)
	obj := v.Heap.Get(id)
	if !exists && obj.Flags&FlagNonExtensible != 0 {
		return v.ThrowTypeError(fmt.Sprintf("Cannot define property %s, object is not extensible", v.Atoms.Text(key)))
	}
	if exists && !v.compatible(cur, &d) {
		return v.ThrowTypeError("Cannot redefine property: " + v.Atoms.Text(key))
	}

	// A String wrapper's length and units take only the definition they have,
	// which compatible checked.
	if _, ok := v.wrapperSlot(obj, key); ok {
		return nil
	}

	// A typed array's elements and an array's length and elements are
	// stored apart from their properties.
	if b := typedView(obj); b != nil {
		if idx, ok := v.typedIndex(key); ok {
			return v.defineTypedElement(id, b, idx, key, &d)
		}
	}
	if obj.Kind == ObjArray {
		if key == v.Names.Length {
			return v.defineArrayLength(id, key, &d)
		}
		if idx, ok := v.Atoms.AtomIndex(key); ok {
			return v.defineElement(id, idx, key, cur, exists, &d)
		}
	}

	// An arguments object's present item stays one under plain data
	// attributes; any other definition moves it to a property, leaving a
	// hole (accessors.rs define_own_property).
	s := applyDescriptor(cur, exists, &d)
	if idx, ok := v.argItem(obj, key); ok && obj.Items[idx].Kind != KindUninit {
		if s.plainElement() {
			obj.Items[idx] = s.Value
			return nil
		}
		obj.Items[idx] = Value{Kind: KindUninit}
	}

	// Fold the resulting attributes into property flags.
	var flags PropFlags
	if s.Enumerable {
		flags |= PropEnumerable
	}
	if s.Configurable {
		flags |= PropConfigurable
	}

	// Store the property, replacing any existing one in place.
	p := Prop{Key: key, Value: s.Value}
	if s.Accessor {
		p.Value = UndefValue()
		v.Heap.SetAccessor(&p, &s.Get, &s.Set)
		v.noteAccessor(key)
	} else if s.Writable {
		flags |= PropWritable
	}
	p.Flags = flags
	v.Heap.ownProps(obj)
	if old, ok := obj.Props.Get(key); ok {
		*old = p
	} else {
		obj.Props.PushNew(key, p.Value, flags)
		np, _ := obj.Props.Get(key)
		*np = p
	}
	v.reshape(obj)
	return nil
}

// definable reports whether object id, not a Proxy, takes descriptor d for own property key.
// DefineOwnProperty can still throw for one it takes: by a cycle, an invalid
// length, or what the object's model cannot hold.
func (v *Vm) definable(id Id, key Atom, d Descriptor) bool {
	if cur, exists := v.ownSlot(id, key); exists {
		return v.compatible(cur, &d)
	}
	return v.Heap.Get(id).Flags&FlagNonExtensible == 0
}

// compatible reports whether d may change the existing property cur
// (ValidateAndApplyPropertyDescriptor's checks); a configurable one may change
// in any way.
func (v *Vm) compatible(cur OwnSlot, d *Descriptor) bool {
	// A configurable property may change in any way; otherwise configurable
	// and enumerable are fixed.
	if cur.Configurable {
		return true
	}
	if d.makesConfigurable() {
		return false
	}
	if d.HasEnumerable && d.Enumerable != cur.Enumerable {
		return false
	}

	// A fixed data property may change its value only while writable.
	if !cur.Accessor {
		if d.IsAccessor() {
			return false
		}
		if cur.Writable {
			return true
		}
		return !(d.HasWritable && d.Writable) && !(d.HasValue && !v.SameValue(d.Value, cur.Value))
	}

	// A fixed accessor keeps both halves.
	if d.IsData() {
		return false
	}
	return (!d.HasGet || v.StrictEq(d.Get, cur.Get)) && (!d.HasSet || v.StrictEq(d.Set, cur.Set))
}

// applyDescriptor returns the property d makes: a new one from the fields it
// gives (false or undefined for the rest), or cur with d's fields applied,
// where a change of kind keeps only the attributes.
func applyDescriptor(cur OwnSlot, exists bool, d *Descriptor) OwnSlot {
	// created is a fresh property of d's kind with the given attributes.
	created := func(enumerable, configurable bool) OwnSlot {
		s := OwnSlot{Enumerable: enumerable, Configurable: configurable}
		if d.IsAccessor() {
			s.Accessor, s.Get, s.Set = true, d.Get, d.Set
			return s
		}
		s.Value, s.Writable = d.Value, d.Writable
		return s
	}

	// A new property takes d's fields, and false for the rest.
	if !exists {
		return created(d.makesEnumerable(), d.makesConfigurable())
	}

	// An existing property keeps any attribute d leaves out.
	enumerable, configurable := cur.Enumerable, cur.Configurable
	if d.HasEnumerable {
		enumerable = d.Enumerable
	}
	if d.HasConfigurable {
		configurable = d.Configurable
	}
	if cur.Accessor != d.IsAccessor() && (d.IsAccessor() || d.IsData()) {
		return created(enumerable, configurable)
	}

	// The same kind keeps any field d leaves out.
	s := cur
	s.Enumerable, s.Configurable = enumerable, configurable
	if s.Accessor {
		if d.HasGet {
			s.Get = d.Get
		}
		if d.HasSet {
			s.Set = d.Set
		}
		return s
	}
	if d.HasValue {
		s.Value = d.Value
	}
	if d.HasWritable {
		s.Writable = d.Writable
	}
	return s
}

// defineElement defines array element idx. Elements have no slots of their
// own, so only data with the array's shared attributes fits.
func (v *Vm) defineElement(id Id, idx int, key Atom, cur OwnSlot, exists bool, d *Descriptor) error {
	// Elements hold plain values.
	if d.IsAccessor() {
		return v.ThrowTypeError("Accessor properties are not supported on array elements; store the value or use a plain object.")
	}

	// The requested attributes must equal the array's shared ones.
	obj := v.Heap.Get(id)
	w, e, c := cur.Writable, cur.Enumerable, cur.Configurable
	if d.HasWritable {
		w = d.Writable
	}
	if d.HasEnumerable {
		e = d.Enumerable
	}
	if d.HasConfigurable {
		c = d.Configurable
	}
	frozen := obj.Flags&FlagFrozen != 0
	fixed := obj.Flags&(FlagFrozen|FlagSealed) != 0
	if w != !frozen || !e || c != !fixed {
		return v.ThrowTypeError("Array elements share their attributes; only writable, enumerable and configurable equal to the array's are supported.")
	}

	// Store the value: a far element as a sparse property, otherwise in
	// Items, padding with holes up to idx.
	if exists && !d.HasValue {
		return nil
	}
	if idx >= len(obj.Items) && (obj.Flags&FlagSparse != 0 || idx >= v.caps.arrayLen) {
		v.sparseSet(id, key, idx, d.Value)
		return nil
	}
	for len(obj.Items) < idx {
		obj.Items = v.Heap.AppendItems(obj.Items, Value{Kind: KindUninit})
	}
	if idx == len(obj.Items) {
		obj.Items = v.Heap.AppendItems(obj.Items, d.Value)
	} else {
		obj.Items[idx] = d.Value
	}
	return nil
}

// defineArrayLength defines an array's length: its value, or making it
// read-only, which the shared element attributes cannot separate.
func (v *Vm) defineArrayLength(id Id, key Atom, d *Descriptor) error {
	// Length is a data property that is never enumerable or configurable.
	if d.IsAccessor() || d.makesConfigurable() || d.makesEnumerable() {
		return v.ThrowTypeError("Cannot redefine property: " + v.Atoms.Text(key))
	}

	// Only freezing makes length read-only, since elements share attributes.
	obj := v.Heap.Get(id)
	if d.HasWritable && !d.Writable && obj.Flags&FlagFrozen == 0 {
		return v.ThrowTypeError("Making an array's length read-only is not supported; use Object.freeze.")
	}
	if !d.HasValue {
		return nil
	}

	// A new value resizes the array unless it is frozen. It converts without
	// calling program code, as psychoscript's define_array_length does.
	n, errVal := v.builtinNumber(d.Value)
	if errVal != nil {
		return v.Throw(*errVal)
	}
	if n == float64(v.arrayLen(obj)) {
		return nil
	}
	if obj.Flags&FlagFrozen != 0 {
		return v.ThrowTypeError("Cannot redefine property: " + v.Atoms.Text(key))
	}
	if r := v.setArrayLength(id, NumValue(n)); r.IsErr {
		return v.Throw(r.Err)
	}
	return nil
}

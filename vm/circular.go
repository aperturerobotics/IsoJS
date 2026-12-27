package vm

import (
	"fmt"
	"slices"
)

// A value never refers to itself through data: a write that would make a
// container reachable from the value it stores fails with a TypeError of
// diagnostic kind InvalidDataValue, as psychoscript's reject_circular does.
// The data edges are an array's elements and the data (not accessor)
// properties of arrays, ordinary objects, arguments objects and errors.
// Functions, promises, collections and other opaque objects end the walk:
// they still match the container but are not looked into.
//
// Obj.Contained is set on every object stored as an element or data
// property. An object never stored anywhere is reachable only from itself,
// so a write into it needs no walk. A missed mark can only let a cycle
// through, never reject a write that makes none.

// markContained records that val was stored in a container.
func (v *Vm) markContained(val Value) {
	if val.Kind == KindObj {
		v.Heap.Get(val.Obj()).Contained = true
	}
}

// markContainedAll records that every value of vals was stored in a container.
func (v *Vm) markContainedAll(vals []Value) {
	for _, val := range vals {
		if val.Kind == KindObj {
			v.Heap.Get(val.Obj()).Contained = true
		}
	}
}

// MarkContained records that val was stored in a container by host code
// that writes elements or properties directly.
func (v *Vm) MarkContained(val Value) { v.markContained(val) }

// RejectCircular fails when storing val into container would make
// container reachable from val, with the message "<label> contains a
// circular value.".
func (v *Vm) RejectCircular(container Id, val Value, label string) error {
	if e := v.rejectCircular(container, val, label); e != nil {
		return v.Throw(*e)
	}
	return nil
}

// rejectCircular is RejectCircular returning the error value.
func (v *Vm) rejectCircular(container Id, val Value, label string) *Value {
	if v.Limits.AllowCircular || val.Kind != KindObj {
		return nil
	}
	if val.Obj() == container || (v.Heap.Get(container).Contained && v.reachesContainer(container, val.Obj())) {
		e := v.Failure(v.Realm.TypeErrorProto, label+" contains a circular value.", DiagnosticInvalidDataValue)
		return &e
	}
	return nil
}

// checkAssignment is the circularity check of a member write o[key] = val.
// A write an accessor on o's chain takes makes no cycle, so it passes.
func (v *Vm) checkAssignment(id Id, key Atom, val Value) *Value {
	// Only an object value can close a cycle, and a Proxy leaves the check
	// to the target that takes the write.
	if val.Kind != KindObj {
		return nil
	}
	label := "Object assignment result"
	switch v.Heap.Get(id).Kind {
	case ObjArray:
		label = "Array assignment result"
	case ObjProxy:
		return nil
	}
	e := v.rejectCircular(id, val, label)
	if e != nil && v.accessorOnChain(id, key) {
		return nil
	}
	return e
}

// accessorOnChain reports whether the first property named key on id's
// prototype chain, own included, is an accessor.
func (v *Vm) accessorOnChain(id Id, key Atom) bool {
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); cur = v.Heap.Get(cur).Proto {
		if p, ok := v.Heap.Get(cur).Props.Get(key); ok {
			return p.IsAccessor()
		}
	}
	return false
}

// dataContainer reports whether kind's elements and properties are data
// edges the circularity walk follows.
func dataContainer(kind ObjKind) bool {
	switch kind {
	case ObjArray, ObjArguments, ObjOrdinary, ObjError, ObjWrapper:
		return true
	}
	return false
}

// reachesContainer walks the data edges from start, depth first, and
// reports whether it meets container. Each object is expanded once.
func (v *Vm) reachesContainer(container, start Id) bool {
	// An opaque start has no data edges to follow.
	if !dataContainer(v.Heap.Get(start).Kind) {
		return false
	}

	// Pop objects until the container is met or none are left. The first
	// objects met are kept in an array, which moves to a set once it fills.
	var few, stack [16]Id
	met, pending := few[:0], append(stack[:0], start)
	var seen IdSet
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if id == container {
			return true
		}
		if len(met) < len(few) {
			if slices.Contains(few[:len(met)], id) {
				continue
			}
			if met = append(met, id); len(met) == len(few) {
				for _, m := range met {
					seen.Add(m)
				}
			}
		} else if !seen.Add(id) {
			continue
		}

		// Opaque objects match the container but are not looked into.
		o := v.Heap.Get(id)
		if !dataContainer(o.Kind) {
			continue
		}
		for _, it := range o.Items {
			if it.Kind == KindObj {
				pending = append(pending, it.Obj())
			}
		}
		for i := range o.Props.List {
			p := &o.Props.List[i]
			if !p.IsAccessor() && p.Value.Kind == KindObj {
				pending = append(pending, p.Value.Obj())
			}
		}
	}
	return false
}

// CheckAssignment is the circularity check of a member write o[key] = val
// made by host code, as the member write opcodes make it: a write an
// accessor takes passes.
func (v *Vm) CheckAssignment(id Id, key Atom, val Value) error {
	if e := v.checkAssignment(id, key, val); e != nil {
		return v.Throw(*e)
	}
	return nil
}

// AccessorsOnChain reports whether id or any object on its prototype chain
// has an own accessor property or is a Proxy, so that a write to id may run
// program code.
func (v *Vm) AccessorsOnChain(id Id) bool {
	for cur := id; cur != NoID && int(cur) < v.Heap.Len(); cur = v.Heap.Get(cur).Proto {
		if v.hasOwnAccessor(cur) || v.Heap.Get(cur).Kind == ObjProxy {
			return true
		}
	}
	return false
}

// HasOwnAccessor reports whether id has an own accessor property.
func (v *Vm) HasOwnAccessor(id Id) bool { return v.hasOwnAccessor(id) }

// hasOwnAccessor reports whether id has an own accessor property.
func (v *Vm) hasOwnAccessor(id Id) bool {
	for i := range v.Heap.Get(id).Props.List {
		if v.Heap.Get(id).Props.List[i].IsAccessor() {
			return true
		}
	}
	return false
}

// ProgramGetter reports whether reading key on object id runs a getter the
// program defined: the first own property found along the prototype chain
// is an accessor whose getter is not native, as psychoscript's
// has_program_getter decides.
func (v *Vm) ProgramGetter(id Id, key Atom) bool {
	for cur := id; cur != NoID; cur = v.Heap.Get(cur).Proto {
		slot, ok := v.OwnSlot(cur, key)
		if !ok {
			continue
		}
		if !slot.Accessor || slot.Get.Kind != KindObj {
			return false
		}
		return v.Heap.Get(slot.Get.Obj()).Kind != ObjNative
	}
	return false
}

// UnreachableAccessor throws psychoscript's TypeError for a built-in that
// reached a program getter it cannot call.
func (v *Vm) UnreachableAccessor(key Atom) error {
	return v.Throw(v.unreachableAccessor(key))
}

// unreachableAccessor is UnreachableAccessor's TypeError value, naming a
// symbol key as psychoscript's key_text does: Symbol(Symbol.toStringTag).
func (v *Vm) unreachableAccessor(key Atom) Value {
	return v.TypeError(fmt.Sprintf("A built-in cannot call the getter or setter '%s' here; read the property into a variable first.", v.keyText(key)))
}

// keyText is a property key's text as psychoscript's atoms.text gives it,
// a well-known symbol's as Symbol(Symbol.iterator).
func (v *Vm) keyText(key Atom) string {
	if IsSymbolAtom(key) {
		return "Symbol(" + v.Atoms.Text(key) + ")"
	}
	return v.Atoms.Text(key)
}

// BuiltinRead reads key from object id as a psychoscript built-in reads
// outside with_reads (get_obj, then checked_native): a program getter is not
// called and the call fails with the unreachable accessor TypeError. That
// fault replaces whatever the built-in would return, so failing at the read
// is the same when no program code runs after it.
func (v *Vm) BuiltinRead(id Id, key Atom) (Value, error) {
	if v.ProgramGetter(id, key) {
		return UndefValue(), v.UnreachableAccessor(key)
	}
	return v.getObjProp(id, key), nil
}

// ConvertRead reads key from object id for a built-in that an operator's
// conversion may call. psychoscript runs a conversion that calls no program
// method inline, with convert_ok false (see inlineConvert), so a built-in
// there cannot read a program getter ahead (accessors.rs prefetch, 1252)
// and fails with the unreachable accessor TypeError. Anywhere else the
// getter runs, as psychoscript reads it ahead and runs the built-in again.
func (v *Vm) ConvertRead(id Id, key Atom) (Value, error) {
	if v.inlineConvert && v.ProgramGetter(id, key) {
		return UndefValue(), v.UnreachableAccessor(key)
	}
	return v.Get(id, key)
}

// HasOwnIndex reports whether id has an own property keyed by an array
// index.
func (v *Vm) HasOwnIndex(id Id) bool {
	for i := range v.Heap.Get(id).Props.List {
		if _, ok := v.Atoms.AtomIndex(v.Heap.Get(id).Props.List[i].Key); ok {
			return true
		}
	}
	return false
}

package json

import (
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// This file ports psychoscript's JSON.parse reviver walk (builtins/object.rs:
// revive_step). Each object's children are revived first, in the key order
// read when the walk reached the object; the reviver then gets the holder as
// this, the key, the value and a context. The context holds the source text
// of a primitive the revivers left as parsed.
//
// The walk spends what the reference's prelude revive does: a unit to enter
// it per value and fifty for the value's read; an object fifty more for its
// keys and a back-edge after each child; a primitive with a snapshot fifty for
// the check of it; and the reviver called as bytecode calls it.

// maxReviveDepth bounds the walk, which a reviver can deepen by replacing
// values not yet visited.
const maxReviveDepth = 10000

// reviver walks a parsed value calling a reviver.
type reviver struct {
	// v runs the reviver.
	v *jsvm.Vm
	// f is the reviver function.
	f jsvm.Value
	// source is the interned key "source" the context object uses.
	source jsvm.Atom
}

// revive revives key of holder, whose parse snapshot is snap, and returns the
// reviver's result for it.
func (r *reviver) revive(holder jsvm.Value, key jsvm.Value, snap jsvm.Value, depth int) (jsvm.Value, error) {
	// Enter revive and read the value as psychoscript's revive frame does:
	// a program getter, which a reviver may define on a later key, is not
	// called and fails the parse.
	if depth > maxReviveDepth {
		return jsvm.UndefValue(), r.v.ThrowRangeError("Maximum call stack size exceeded")
	}
	r.v.Fuel(jsvm.FnFuel)
	k, err := r.v.KeyOf(key)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	val, err := r.v.BuiltinRead(holder.Obj(), k)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	r.v.Fuel(jsvm.NativeFuel)

	// An object's children come first; a child revived to undefined is deleted.
	if val.Kind == jsvm.KindObj {
		if err := r.children(val.Obj(), snap, depth); err != nil {
			return jsvm.UndefValue(), err
		}
	}

	// The context carries a primitive's source while it is the value parsed.
	context := r.v.NewObject()
	if val.Kind != jsvm.KindObj && snap.Kind != jsvm.KindUndef {
		r.v.Fuel(jsvm.NativeFuel)
		if src, parsed, ok := r.pair(snap); ok && src.Kind != jsvm.KindObj && r.v.SameValue(val, parsed) {
			r.v.Define(context, r.source, src)
		}
	}
	return r.v.InvokeCounted(r.f, holder, []jsvm.Value{key, val, jsvm.ObjValue(context)})
}

// children revives each own enumerable key of object id, matching the
// children's snapshots while id is the object parsed.
func (r *reviver) children(id jsvm.Id, snap jsvm.Value, depth int) error {
	// Snapshots apply only while the value is the one parsed.
	kids := jsvm.NoID
	if parsed, c, ok := r.pair(snap); ok && parsed.Kind == jsvm.KindObj && parsed.Obj() == id && c.Kind == jsvm.KindObj {
		kids = c.Obj()
	}

	// The keys are read once, before any child is revived; each child
	// ends at a back-edge.
	keys := r.v.OwnKeys(id)
	r.v.Fuel(jsvm.NativeFuel)
	for _, a := range keys {
		child := jsvm.UndefValue()
		if kids != jsvm.NoID {
			if p, ok := r.v.Heap.Get(kids).Props.Get(a); ok {
				child = p.Value
			}
		}
		nv, err := r.revive(jsvm.ObjValue(id), r.v.AtomVal(a), child, depth+1)
		if err != nil {
			return err
		}
		if nv.Kind == jsvm.KindUndef {
			err = r.v.DeleteProp(id, a)
		} else {
			err = r.v.SetProp(id, a, nv)
		}
		if err != nil {
			return err
		}
		r.v.FuelStep()
	}
	return nil
}

// pair returns a snapshot's two items.
func (r *reviver) pair(snap jsvm.Value) (jsvm.Value, jsvm.Value, bool) {
	if snap.Kind != jsvm.KindObj {
		return jsvm.UndefValue(), jsvm.UndefValue(), false
	}
	items := r.v.Heap.Get(snap.Obj()).Items
	if len(items) != 2 {
		return jsvm.UndefValue(), jsvm.UndefValue(), false
	}
	return items[0], items[1], true
}

package json

import (
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// This file ports psychoscript's JSON.parse reviver walk (builtins/object.rs:
// revive_step). Each object's children are revived first, in the key order
// read when the walk reached the object; the reviver then gets the holder as
// this, the key, the value and a context. The context holds the source text
// of a primitive the revivers left as parsed.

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
	// Read the value through any getter.
	if depth > maxReviveDepth {
		return jsvm.UndefValue(), r.v.ThrowRangeError("Maximum call stack size exceeded")
	}
	k, err := r.v.KeyOf(key)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	val, err := r.v.Get(holder.Obj, k)
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// An object's children come first; a child revived to undefined is deleted.
	if val.Kind == jsvm.KindObj {
		if err := r.children(val.Obj, snap, depth); err != nil {
			return jsvm.UndefValue(), err
		}
	}

	// The context carries a primitive's source while it is the value parsed.
	context := r.v.NewObject()
	if val.Kind != jsvm.KindObj {
		if src, parsed, ok := r.pair(snap); ok && src.Kind != jsvm.KindObj && r.v.SameValue(val, parsed) {
			r.v.Define(context, r.source, src)
		}
	}
	return r.v.Invoke(r.f, holder, []jsvm.Value{key, val, jsvm.ObjValue(context)})
}

// children revives each own enumerable key of object id, matching the
// children's snapshots while id is the object parsed.
func (r *reviver) children(id jsvm.Id, snap jsvm.Value, depth int) error {
	// Snapshots apply only while the value is the one parsed.
	kids := jsvm.NoID
	if parsed, c, ok := r.pair(snap); ok && parsed.Kind == jsvm.KindObj && parsed.Obj == id && c.Kind == jsvm.KindObj {
		kids = c.Obj
	}

	// The keys are read once, before any child is revived.
	for _, a := range r.v.OwnKeys(id) {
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
	}
	return nil
}

// pair returns a snapshot's two items.
func (r *reviver) pair(snap jsvm.Value) (jsvm.Value, jsvm.Value, bool) {
	if snap.Kind != jsvm.KindObj {
		return jsvm.UndefValue(), jsvm.UndefValue(), false
	}
	items := r.v.Heap.Get(snap.Obj).Items
	if len(items) != 2 {
		return jsvm.UndefValue(), jsvm.UndefValue(), false
	}
	return items[0], items[1], true
}

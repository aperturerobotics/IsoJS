package object

import (
	"slices"

	"github.com/aperturerobotics/isojs/value"
)

// Obj is a heap object.
type Obj struct {
	// Proto is the prototype, or nil for none.
	Proto *value.Id
	// Props holds the object's own properties.
	Props Props
	// Kind is the object's kind and its state.
	Kind Kind
	// Flags holds the object flags.
	Flags uint8
	// Contained is set once a reference to this object has been stored in a
	// data container; an uncontained object can only form a cycle with itself.
	Contained bool
	// Visit is the JSON.stringify walk that last visited it.
	Visit uint32
}

// NewObj returns an object with the given prototype and kind.
func NewObj(proto *value.Id, kind Kind) Obj {
	return Obj{Proto: proto, Kind: kind}
}

// IsCallable reports whether o is a function: a closure, native, bound
// function, or a namespace path below a global.
func (o *Obj) IsCallable() bool {
	switch k := o.Kind.(type) {
	case *KindClosure, *KindNative, *KindBound:
		return true
	case *KindNamespace:
		return !k.Path.IsRoot()
	default:
		return false
	}
}

// CloneBase returns a run's copy of an object of a built-in image, whose
// kinds are the few with nothing a run owns alone. Its properties stay shared
// with o until the run writes one, so o must not change afterwards. It
// panics for any other kind, which a fresh runtime never makes.
func (o *Obj) CloneBase() Obj {
	var kind Kind
	switch k := o.Kind.(type) {
	case *KindOrdinary:
		kind = &KindOrdinary{}
	case *KindArray:
		kind = &KindArray{Items: slices.Clone(k.Items)}
	case *KindNative:
		c := *k
		kind = &c
	case *KindAccessor:
		kind = &KindAccessor{Accessor: clonePtr(k.Accessor)}
	case *KindNamespace:
		c := *k
		kind = &c
	case *KindError:
		if k.Failure != nil {
			panic("object: a fresh runtime makes no error with a failure")
		}
		kind = &KindError{}
	case *KindDate:
		c := *k
		kind = &c
	default:
		panic("object: a fresh runtime makes no object of this kind")
	}
	return Obj{
		Proto:     clonePtr(o.Proto),
		Props:     o.Props.Shared(),
		Kind:      kind,
		Flags:     o.Flags,
		Contained: true,
	}
}

// CloneBoot clones an object of a cached boot image into a fresh heap,
// keeping shared items shared and copying owned ones. It fails only for
// live runtime-only kinds a finished synchronous boot cannot leave: promises
// with pending reactions, active generators, host crossings, and async
// generators.
func (o *Obj) CloneBoot() (Obj, error) {
	kind, err := cloneBootKind(o.Kind)
	if err != nil {
		return Obj{}, err
	}
	return Obj{
		Proto:     clonePtr(o.Proto),
		Props:     o.Props.Clone(),
		Kind:      kind,
		Flags:     o.Flags,
		Contained: o.Contained,
	}, nil
}

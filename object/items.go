package object

import (
	"slices"
)

// Items holds an object's properties in insertion order: either its own
// slice, or a shared slice (such as a built-in image's) that is read in place
// and copied on the first write through Own.
type Items struct {
	props  []Prop
	shared bool
}

// IsShared reports whether the items are still read from a shared slice.
func (it *Items) IsShared() bool { return it.shared }

// Len returns the number of properties.
func (it *Items) Len() int { return len(it.props) }

// Slice returns the properties for reading. Callers must not write through
// it; use Own for writes.
func (it *Items) Slice() []Prop { return it.props }

// Own returns the properties as this object's own slice, copying them from
// the shared slice first if they are still shared.
func (it *Items) Own() *[]Prop {
	if it.shared {
		it.props = slices.Clone(it.props)
		it.shared = false
	}
	return &it.props
}

// Clone returns a copy: shared items stay shared, own items are copied.
func (it *Items) Clone() Items {
	if it.shared {
		return *it
	}
	return Items{props: slices.Clone(it.props)}
}

// capacity returns the owned capacity, or zero for shared items.
func (it *Items) capacity() int {
	if it.shared {
		return 0
	}
	return cap(it.props)
}

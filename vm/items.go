package vm

import "sync"

// valueLists holds scratch lists a builtin collects a result of unknown
// length in, such as the matches of a scan or a flattened array, before
// copying it into an array of the final length, so the growth steps of an
// append leave no garbage. A Value holds no Go pointer, so a pooled list pins
// nothing; one grown past valueListMax is dropped.
var valueLists = sync.Pool{New: func() any { return new([]Value) }}

// valueListMax is the largest capacity PutValues keeps.
const valueListMax = 1 << 14

// TakeValues returns an empty pooled scratch list.
func TakeValues() *[]Value {
	l := valueLists.Get().(*[]Value)
	*l = (*l)[:0]
	return l
}

// PutValues returns l to the pool unless it grew too large. A list an error
// path drops instead is simply collected.
func PutValues(l *[]Value) {
	if cap(*l) <= valueListMax {
		valueLists.Put(l)
	}
}

// ArrayOfValues copies l into a new array of exactly its length, carved as
// NewArrayCopy carves, and returns l to the pool.
func (v *Vm) ArrayOfValues(l *[]Value) Value {
	arr := v.NewArrayCopy(*l)
	PutValues(l)
	return ObjValue(arr)
}

// AppendItems appends vals to an array's items, doubling the capacity when it
// runs out. append alone grows a large slice by about 1.25x, so building an
// array by push allocated about five times its final size; doubling holds the
// total to about twice.
func (h *Heap) AppendItems(items []Value, vals ...Value) []Value {
	if len(items)+len(vals) > cap(items) {
		items = h.growItems(items, len(vals))
	}
	return append(items, vals...)
}

// growItems copies items into a slice with room for extra more, at least
// double the old capacity, carved from the shared literal block while it
// stays small, as growProps grows a property list.
//
//go:noinline
func (h *Heap) growItems(items []Value, extra int) []Value {
	return append(h.literalItems(max(len(items)+extra, 2*cap(items), 4)), items...)
}

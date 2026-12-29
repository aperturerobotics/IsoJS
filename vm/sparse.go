package vm

import (
	"cmp"
	"math"
	"slices"
	"strconv"
)

// sparse.go ports psychoscript's sparse arrays (ops.rs sparse_set, unsparse
// and densify). An array keeps its elements densely in Items, up to the
// array length cap (Limits.MaxArrayLength). A write at or past that bound,
// or any write past Items once the array is sparse, makes the array sparse:
// FlagSparse is set, the far element is stored as an own index property, and
// the length lives in a hidden, writable, non-enumerable "length" property,
// grown to cover every far element. Items stays the dense prefix. Setting the
// length makes the array dense again at that length, which must be within
// the cap.
// Code that walks every index first calls Densify, which fails with a
// RangeError when the length is past the cap.

// IndexValue is one far element of a sparse array.
type IndexValue struct {
	// Index is the element's array index, at least the array's len(Items).
	Index int
	// Value is the element's value.
	Value Value
}

// arrayLen returns array obj's length: its stored length when sparse,
// otherwise the length of Items.
func (v *Vm) arrayLen(obj *Obj) int {
	if obj.Flags&FlagSparse == 0 {
		return len(obj.Items)
	}
	if p, ok := obj.Props.Get(v.Names.Length); ok && p.Value.Kind == KindNum {
		return int(p.Value.Num)
	}
	return len(obj.Items)
}

// ArrayLen returns the length of array id, sparse or dense.
func (v *Vm) ArrayLen(id Id) int {
	return v.arrayLen(v.Heap.Get(id))
}

// IsSparse reports whether array id keeps elements past its dense Items.
func (v *Vm) IsSparse(id Id) bool {
	return v.Heap.Get(id).Flags&FlagSparse != 0
}

// sparseSet writes element idx of array id past its Items as an own
// property, making the array sparse and growing its length to cover idx.
func (v *Vm) sparseSet(id Id, key Atom, idx int, val Value) {
	// Read the length before the flag changes how it is stored.
	obj := v.Heap.Get(id)
	length := v.arrayLen(obj)
	v.Heap.ownProps(obj)
	obj.Flags |= FlagSparse
	obj.Props.Set(key, val, PropDefault)

	// The length covers the new element.
	if idx >= length {
		length = idx + 1
	}
	obj.Props.Set(v.Names.Length, NumValue(float64(length)), PropWritable)
}

// SparseTail returns the far elements of sparse array id in index order.
func (v *Vm) SparseTail(id Id) []IndexValue {
	// Collect every own index property.
	obj := v.Heap.Get(id)
	var tail []IndexValue
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if idx, ok := v.Atoms.AtomIndex(p.Key); ok {
			tail = append(tail, IndexValue{Index: idx, Value: p.Value})
		}
	}

	// Order them by index.
	slices.SortFunc(tail, func(a, b IndexValue) int { return cmp.Compare(a.Index, b.Index) })
	return tail
}

// unsparse makes sparse array id dense at length n, which is at most
// the array length cap: far elements below n move into Items, and the rest, the
// index properties and the stored length are dropped. The new holes are
// admitted against the heap limit first, as psychoscript's unsparse does;
// when the limit refuses them it returns false with the array unchanged
// and the run's fatal error recorded.
func (v *Vm) unsparse(id Id, n int) bool {
	// Admit the growth, then collect the far elements and drop their
	// properties and the length.
	obj := v.Heap.Get(id)
	if n > len(obj.Items) && !v.admitHeap(uint64(n-len(obj.Items))*elementBytes) {
		return false
	}
	tail := v.SparseTail(id)
	v.Heap.ownProps(obj)
	for _, e := range tail {
		obj.Props.Delete(v.Atoms.Intern(strconv.Itoa(e.Index)))
	}
	obj.Props.Delete(v.Names.Length)
	obj.Flags &^= FlagSparse

	// Resize Items to n with holes, then place the far elements.
	if n <= len(obj.Items) {
		obj.Items = obj.Items[:n]
	} else {
		v.chargeHeap(uint64(n-len(obj.Items)) * elementBytes)
		obj.Items = slices.Grow(obj.Items, n-len(obj.Items))
		for len(obj.Items) < n {
			obj.Items = v.Heap.AppendItems(obj.Items, Value{Kind: KindUninit})
		}
	}
	for _, e := range tail {
		if e.Index < n {
			obj.Items[e.Index] = e.Value
		}
	}
	return true
}

// Densify makes array id dense for code that walks its items. A sparse
// array longer than the array length cap fails with a RangeError, and one whose
// holes the heap limit refuses ends the run.
func (v *Vm) Densify(id Id) error {
	// A dense array needs nothing; a sparse one fits within the bound.
	obj := v.Heap.Get(id)
	if obj.Flags&FlagSparse == 0 {
		return nil
	}
	n := v.arrayLen(obj)
	if n > v.caps.arrayLen {
		return v.ThrowRangeError("Invalid array length.")
	}
	if !v.unsparse(id, n) {
		return v.Throw(UndefValue())
	}
	return nil
}

// farElement reads index idx of sparse array id past its Items: its own
// property, or the prototypes' data element, or undefined.
func (v *Vm) farElement(id Id, idx int) Value {
	// An index no string names is no property's key.
	key, ok := v.Atoms.LookupIndex(idx)
	if !ok {
		return UndefValue()
	}
	for cur := id; cur != NoID; cur = v.Heap.Get(cur).Proto {
		if p, ok := v.Heap.Get(cur).Props.Get(key); ok && !p.IsAccessor() {
			return p.Value
		}
	}
	return UndefValue()
}

// densifyWalked makes src dense when it is a sparse array the VM walks
// itself, as psychoscript's iterate_to_vec does before spreading or
// collecting it. A length past the array length cap is a RangeError, and holes
// the heap limit refuses end the run.
func (v *Vm) densifyWalked(src Value) *Value {
	// Only a sparse array iterated by the built-in values method qualifies.
	if src.Kind != KindObj {
		return nil
	}
	obj := v.Heap.Get(src.Obj())
	if obj.Kind != ObjArray || obj.Flags&FlagSparse == 0 || !v.arrayWalked(src.Obj()) {
		return nil
	}
	if v.arrayLen(obj) > v.caps.arrayLen {
		e := v.RangeError("Invalid array length")
		return &e
	}
	if !v.unsparse(src.Obj(), v.arrayLen(obj)) {
		e := UndefValue()
		return &e
	}
	return nil
}

// OwnFarElement reads index idx of sparse array id past its Items when the
// array holds it as its own property.
func (v *Vm) OwnFarElement(id Id, idx int) (Value, bool) {
	// Look up the index's key without interning one per probe.
	obj := v.Heap.Get(id)
	if obj.Flags&FlagSparse == 0 || idx < len(obj.Items) {
		return Value{}, false
	}
	key, ok := v.Atoms.LookupIndex(idx)
	if !ok {
		return Value{}, false
	}
	p, ok := obj.Props.Get(key)
	if !ok || p.IsAccessor() {
		return Value{}, false
	}
	return p.Value, true
}

// SparsePush appends vals to sparse array id as far elements and returns
// the new length, as psychoscript's push_sparse does. A length past
// 2**32-1 is a RangeError, worded by how many values were pushed.
func (v *Vm) SparsePush(id Id, vals []Value) (int, error) {
	n := v.ArrayLen(id)
	if uint64(n)+uint64(len(vals)) > math.MaxUint32 {
		if len(vals) == 1 {
			return 0, v.ThrowRangeError("Length exceeded the maximum array length")
		}
		return 0, v.ThrowRangeError("Invalid array length")
	}
	for k, val := range vals {
		idx := n + k
		v.sparseSet(id, v.Atoms.Intern(strconv.Itoa(idx)), idx, val)
	}
	return n + len(vals), nil
}

// SparsePop removes and returns the last element of non-empty sparse array
// id, shortening its stored length by one.
func (v *Vm) SparsePop(id Id) Value {
	// Read the last element, then drop its property.
	obj := v.Heap.Get(id)
	n := v.arrayLen(obj)
	v.Heap.ownProps(obj)
	last := UndefValue()
	if n-1 < len(obj.Items) {
		last = obj.Items[n-1]
		if last.Kind == KindUninit {
			last = UndefValue()
		}
		obj.Items = obj.Items[:n-1]
	} else if el, ok := v.OwnFarElement(id, n-1); ok {
		last = el
		obj.Props.Delete(v.Atoms.Intern(strconv.Itoa(n - 1)))
	}
	obj.Props.Set(v.Names.Length, NumValue(float64(n-1)), PropWritable)
	return last
}

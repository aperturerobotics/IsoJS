package builtins

// NativeFrame stores the slot state of an active resumable native operation.
type NativeFrame struct {
	Op     NativeOp
	Sub    int
	Callee ObjectID
	This   Value
	Slots  []Value
}

// Get returns the slot at idx.
func (f *NativeFrame) Get(idx int) Value {
	if idx < 0 || idx >= len(f.Slots) {
		return UndefValue()
	}
	return f.Slots[idx]
}

// Set writes v into slot idx.
func (f *NativeFrame) Set(idx int, v Value) {
	if idx >= 0 && idx < len(f.Slots) {
		f.Slots[idx] = v
	}
}

// Index returns the integer value stored in slot idx.
func (f *NativeFrame) Index(idx int) int {
	v := f.Get(idx)
	if v.Kind == KindNum {
		return int(v.Num)
	}
	return 0
}

// SetIndex stores an integer into slot idx.
func (f *NativeFrame) SetIndex(idx int, n int) {
	f.Set(idx, NumValue(float64(n)))
}

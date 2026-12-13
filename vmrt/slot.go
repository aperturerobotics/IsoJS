package vmrt

// Slot wraps a Value stored on the VM stack.
type Slot struct {
	v Value
}

// Get returns the unpacked Value stored in the slot.
func (s Slot) Get() Value { return s.v }

// Obj returns the object ID if the slot holds an object.
func (s Slot) Obj() (ID, bool) { return s.v.AsObj() }

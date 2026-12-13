package host

// Callee is what a program function made from the host calls.
type Callee struct {
	// Kind selects which of the remaining fields names the callee.
	Kind CalleeKind
	// Fn is the host function when Kind is CalleeFn.
	Fn *HostFunction
	// Durable is the durable function when Kind is CalleeDurable.
	Durable *DurableFunction
	// LiveID names the live session of a CalleeLocal closure.
	LiveID uint64
	// Slot is the closure slot of a CalleeLocal closure.
	Slot uint32
	// Generation is the slot generation of a CalleeLocal closure; it detects reuse.
	Generation uint32
}

// Name returns the callee's own name, or false when it is to be named by
// where it is.
func (c Callee) Name() (string, bool) {
	if c.Kind == CalleeFn && c.Fn != nil && (c.Fn.OwnName || c.Fn.Name != "") {
		return c.Fn.Name, true
	}
	return "", false
}

// Length returns the callee's length.
func (c Callee) Length() uint32 {
	if c.Kind == CalleeFn && c.Fn != nil {
		return c.Fn.Length
	}
	return 0
}

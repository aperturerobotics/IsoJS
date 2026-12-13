package host

// Callee is what a program function made from the host calls.
type Callee struct {
	Kind    CalleeKind
	Fn      *HostFunction
	Durable *DurableFunction
	// LiveID, Slot and Generation name a CalleeLocal closure.
	LiveID     uint64
	Slot       uint32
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

package hostfunc

// DurableFunction represents a host function whose work persists across suspend and resume.
type DurableFunction struct {
	// Start starts the durable work.
	Start DurableStartFunc
	// Wait waits for the durable work to finish.
	Wait DurableWaitFunc
	// Cancel cancels the durable work.
	Cancel     DurableCancelFunc
	properties []HostProperty
}

// NewDurableFunction constructs a DurableFunction from start, wait, and cancel handlers.
func NewDurableFunction(start DurableStartFunc, wait DurableWaitFunc, cancel DurableCancelFunc) *DurableFunction {
	return &DurableFunction{
		Start:  start,
		Wait:   wait,
		Cancel: cancel,
	}
}

// Properties returns a copy of the durable function with the given own properties.
func (d *DurableFunction) Properties(props ...HostProperty) *DurableFunction {
	// Copy the properties slice so later caller mutations do not affect d.
	cp := *d
	cp.properties = make([]HostProperty, len(props))
	copy(cp.properties, props)
	return &cp
}

// GetProperties returns a copy of the durable function own properties.
func (d *DurableFunction) GetProperties() []HostProperty {
	out := make([]HostProperty, len(d.properties))
	copy(out, d.properties)
	return out
}

// String implements fmt.Stringer.
func (d *DurableFunction) String() string {
	return "[DurableFunction]"
}

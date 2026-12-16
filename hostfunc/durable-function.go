package hostfunc

import "context"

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

// AsAsync is d as an asynchronous host function, for a run that is not
// suspended across the call, as psychoscript 0.9.0 runs a durable call: start
// the work, then wait for it, and a start that fails rejects the call. When
// ctx ends while the work is started, d cancels it. The function has d's
// properties, is named by where it is, and has length 0.
func (d *DurableFunction) AsAsync() *HostFunction {
	return NewAsyncHostFunction(func(ctx context.Context, args []HostValue, call *Call) HostResult {
		// Start the work, then wait for it; cancel it if the run ended.
		data, failed := d.Start(ctx, args, call)
		if failed != nil {
			return ErrResult(*failed)
		}
		dc := DurableCall{Call: call, Args: args}
		r := d.Wait(ctx, data, dc)
		if ctx.Err() != nil && d.Cancel != nil {
			d.Cancel(context.WithoutCancel(ctx), data, dc)
		}
		return r
	}).Properties(d.properties...)
}

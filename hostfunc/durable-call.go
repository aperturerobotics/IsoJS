package hostfunc

// DurableCall carries the Call metadata together with the arguments passed to a DurableFunction.
type DurableCall struct {
	*Call
	// Args are the arguments the durable function was called with.
	Args []HostValue
}

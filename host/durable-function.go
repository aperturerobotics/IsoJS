package host

// DurableFunction is a host function whose started work survives a suspend:
// Start begins it and returns its data, which Wait turns into the result and
// Cancel stops.
type DurableFunction struct {
	// Name is the function name.
	Name string
	// Length is the declared parameter count.
	Length uint32

	// Start begins the work and returns its data.
	Start func(args []HostValue, call *HostCall) HostResult
	// Wait turns the data into the call result.
	Wait func(data HostValue, call *DurableCall) HostResult
	// Cancel stops the work.
	Cancel func(data HostValue, call *DurableCall)

	// Properties are the function's own properties, crossed as values are.
	Properties []HostEntry
}

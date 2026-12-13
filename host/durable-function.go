package host

// DurableFunction is a host function whose started work survives a suspend:
// Start begins it and returns its data, which Wait turns into the result and
// Cancel stops.
type DurableFunction struct {
	Name   string
	Length uint32

	Start  func(args []HostValue, call *HostCall) HostResult
	Wait   func(data HostValue, call *DurableCall) HostResult
	Cancel func(data HostValue, call *DurableCall)

	// Properties are the function's own properties, crossed as values are.
	Properties []HostEntry
}

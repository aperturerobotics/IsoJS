package host

// DurableCall is what a durable function's Wait and Cancel get: the call and
// the arguments it was started with.
type DurableCall struct {
	// Call is the host call the work belongs to.
	Call *HostCall
	// Args are the arguments the work was started with.
	Args []HostValue
}

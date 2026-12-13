package host

// DurableCall is what a durable function's Wait and Cancel get: the call and
// the arguments it was started with.
type DurableCall struct {
	Call *HostCall
	Args []HostValue
}

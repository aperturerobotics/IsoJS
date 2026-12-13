package vm

// RunHost holds host integration state: metering, queued async calls, and settled tasks.
type RunHost struct {
	// Meter is the fuel and step counters of the run.
	Meter Meter
	// SuspendReq is set when the host asked the run to suspend at its next safe
	// point.
	SuspendReq bool
	// Queued is the host calls the program queued and the host has not launched
	// yet.
	Queued []Id
	// WaitingCnt is the number of outstanding asynchronous host operations.
	WaitingCnt int
	// ReadyTasks is the settled host tasks waiting to be polled.
	ReadyTasks []HostTask
	// Suggestions is the hint lines the host recorded for failure objects, by
	// object id.
	Suggestions map[Id][]string
	// OnSettle is called when a host promise settles and its result is delivered.
	OnSettle func(v *Vm, promise Id, s Settlement)
	// OnLaunch is called to launch the queued host calls.
	OnLaunch func(v *Vm)
	// OnNamespace is called when a namespace object is called as a function.
	OnNamespace func(v *Vm, id Id, args []Value, callee Value) Res
}

// HasReady reports whether any settled host tasks are ready to be polled.
func (h *RunHost) HasReady() bool {
	return len(h.ReadyTasks) > 0
}

// PollReady drains and returns all ready host tasks.
func (h *RunHost) PollReady() []HostTask {
	out := h.ReadyTasks
	h.ReadyTasks = nil
	return out
}

// Waiting reports whether the host has outstanding asynchronous operations.
func (h *RunHost) Waiting() bool {
	return h.WaitingCnt > 0
}

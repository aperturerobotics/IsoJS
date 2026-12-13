package vm

// RunHost holds host integration state: metering, queued async calls, and settled tasks.
type RunHost struct {
	Meter       Meter
	SuspendReq  bool
	Queued      []Id
	WaitingCnt  int
	ReadyTasks  []HostTask
	Suggestions map[Id][]string
	OnSettle    func(v *Vm, promise Id, s Settlement)
	OnLaunch    func(v *Vm)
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

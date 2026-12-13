package sessions

// HostState holds host-side tables, meters, logs, and offload state on a VM.
type HostState struct {
	// Functions is the host functions that program functions can call.
	Functions []FnEntry
	// Logs is the log lines the program has written.
	Logs []string
	// Unhandled is the rejected promises that have no handler yet.
	Unhandled []UnhandledRejection
	// Steps is the calls made through Call since the entry began, counted against
	// the step limit.
	Steps uint64
	// NextCallID is the id given to the last watched call.
	NextCallID uint64
	// SyncDepth is the number of watched synchronous host calls in flight.
	SyncDepth int
	// SuspendGuards is the number of suspend guards held, each of which refuses a
	// snapshot.
	SuspendGuards int
	// StreamingResponses is the number of streaming responses that are live, each
	// of which refuses a snapshot.
	StreamingResponses int
	// Offload is the run's offload state, created on first use.
	Offload *Offload
	// HeapBytes is the heap size recorded by the last measurement.
	HeapBytes uint64
	// Metadata is the key and value strings the host attached to the session.
	Metadata map[string]string
}

// OffloadState returns the VM's offload state, initializing it on demand.
func (h *HostState) OffloadState() *Offload {
	if h.Offload == nil {
		h.Offload = &Offload{}
	}
	return h.Offload
}

// NextCall allocates a monotonically increasing host call ID.
func (h *HostState) NextCall() uint64 {
	h.NextCallID++
	return h.NextCallID
}

// EnterSync records entry into a watched synchronous host call.
func (h *HostState) EnterSync(_ uint64, _ string) {
	h.SyncDepth++
}

// LeaveSync records exit from a watched synchronous host call.
func (h *HostState) LeaveSync() {
	if h.SyncDepth > 0 {
		h.SyncDepth--
	}
}

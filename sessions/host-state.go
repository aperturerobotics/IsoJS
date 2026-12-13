package sessions

// HostState holds host-side tables, meters, logs, and offload state on a VM.
type HostState struct {
	Functions          []FnEntry
	Logs               []string
	Unhandled          []UnhandledRejection
	Steps              uint64
	NextCallID         uint64
	SyncDepth          int
	SuspendGuards      int
	StreamingResponses int
	Offload            *Offload
	HeapBytes          uint64
	Metadata           map[string]string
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

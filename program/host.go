package program

import (
	"fmt"
	"sync/atomic"
)

// Host holds host-bridge state attached to a VM.
type Host struct {
	RunID             string
	Shared            SuspendWatch
	Calls             []*HostCall
	Queued            []func(*VM)
	Tasks             TaskQueue
	Offload           *OffloadState
	Suspending        atomic.Bool
	Interrupted       bool
	MetadataFn        func() any
	SuspendBlockersFn func(*VM) SuspendBlockers
	RoundTripBlocker  bool
	AbandonedBlocks   int
}

// Key formats the "<runId>:<callId>" key for a host call.
func (h *Host) Key(callID uint64) string {
	runID := h.RunID
	if runID == "" {
		runID = "run"
	}
	return fmt.Sprintf("%s:%d", runID, callID)
}

// EnsureOffload returns the host's OffloadState, allocating it if needed.
func (h *Host) EnsureOffload() *OffloadState {
	if h.Offload == nil {
		h.Offload = &OffloadState{}
	}
	return h.Offload
}

// Settled removes a settled call by ID from the active call slice.
func (h *Host) Settled(callID uint64) {
	for i, call := range h.Calls {
		if call.ID == callID {
			last := len(h.Calls) - 1
			copy(h.Calls[i:], h.Calls[i+1:])
			h.Calls[last] = nil
			h.Calls = h.Calls[:last]
			return
		}
	}
}

// Metadata returns the current host metadata for the run.
func (h *Host) Metadata() any {
	if h.MetadataFn != nil {
		return h.MetadataFn()
	}
	return nil
}

// HasRoundTripBlocker reports whether any host resource prevents transparent round-tripping.
func (h *Host) HasRoundTripBlocker() bool {
	return h.RoundTripBlocker
}

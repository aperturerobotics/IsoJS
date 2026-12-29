package program

import (
	"strconv"
	"sync/atomic"
)

// Host holds host-bridge state attached to a VM.
type Host struct {
	// RunID identifies the run.
	RunID string
	// Shared reports suspend requests and the sync calls being watched.
	Shared SuspendWatch
	// Calls lists the host calls in flight.
	Calls []*HostCall
	// Queued holds work queued to run on the VM.
	Queued []func(*VM)
	// Tasks holds the settled tasks to deliver.
	Tasks TaskQueue
	// Offload tracks a pending offload of the run.
	Offload *OffloadState
	// Suspending reports whether the VM is suspending.
	Suspending atomic.Bool
	// Interrupted reports whether the run was interrupted.
	Interrupted bool
	// MetadataFn returns the metadata published with the outcome.
	MetadataFn func() any
	// SuspendBlockersFn returns the reasons the VM cannot suspend now.
	SuspendBlockersFn func(*VM) SuspendBlockers
	// RoundTripBlocker reports whether a round trip is blocked.
	RoundTripBlocker bool
	// AbandonedBlocks counts blockers that were abandoned.
	AbandonedBlocks int
}

// Key formats the "<runId>:<callId>" key for a host call.
func (h *Host) Key(callID uint64) string {
	runID := h.RunID
	if runID == "" {
		runID = "run"
	}
	return runID + ":" + strconv.FormatUint(callID, 10)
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

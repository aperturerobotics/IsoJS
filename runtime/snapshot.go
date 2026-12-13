package runtime

import (
	"encoding/json"
)

// Snapshot holds serialized state of a suspended run or session.
type Snapshot struct {
	// Version is the snapshot format version.
	Version uint32 `json:"version"`
	// HostsID identifies the set of hosts the run used.
	HostsID string `json:"hosts_id"`
	// RunID identifies the run.
	RunID string `json:"run_id"`
	// Metadata is the run's metadata.
	Metadata json.RawMessage `json:"metadata,omitempty"`
	// Source is the program source text.
	Source string `json:"source"`
}

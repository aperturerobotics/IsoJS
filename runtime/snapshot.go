package runtime

import (
	"encoding/json"
)

// Snapshot holds serialized state of a suspended run or session.
type Snapshot struct {
	Version  uint32          `json:"version"`
	HostsID  string          `json:"hosts_id"`
	RunID    string          `json:"run_id"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
	Source   string          `json:"source"`
}

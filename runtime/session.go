package runtime

import (
	"encoding/json"
)

// Session represents a stateful runtime session that can be snapshotted and restored.
type Session struct {
	rt     Runtime
	run    *Run
	source string
	failed *Diagnostic
}

// Save captures a Snapshot of the session bound to this runtime's scope IDs.
func (s *Session) Save() Snapshot {
	raw, _ := json.Marshal(s.run.Metadata().ToJSON())
	return Snapshot{
		Version:  1,
		HostsID:  s.rt.ensured().hostsID(),
		RunID:    s.run.ID(),
		Metadata: raw,
		Source:   s.source,
	}
}

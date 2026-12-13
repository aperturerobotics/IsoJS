package snapshot

import (
	"fmt"
)

// Refusal explains why CaptureSnapshot could not save the VM state.
type Refusal struct {
	// Kind is the reason for the refusal.
	Kind RefusalKind
	// Running lists the host calls still running when Kind is RefusalRunning.
	Running []RunningCall
	// Message describes the refusal.
	Message string
}

// Error formats the refusal for display.
func (r *Refusal) Error() string {
	if r.Kind == RefusalRunning {
		return fmt.Sprintf("snapshot refused: %d host call(s) still running", len(r.Running))
	}
	return r.Message
}

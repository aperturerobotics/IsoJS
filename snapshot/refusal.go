package snapshot

import (
	"fmt"
)

// Refusal explains why CaptureSnapshot could not save the VM state.
type Refusal struct {
	Kind    RefusalKind
	Running []RunningCall
	Message string
}

func (r *Refusal) Error() string {
	if r.Kind == RefusalRunning {
		return fmt.Sprintf("snapshot refused: %d host call(s) still running", len(r.Running))
	}
	return r.Message
}

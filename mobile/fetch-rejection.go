package mobile

import (
	"fmt"

	"github.com/aperturerobotics/isojs/core"
)

// FetchRejection represents a structured fetch error visible to guest code.
type FetchRejection struct {
	// Kind is the category of the rejection, such as Network or Timeout.
	Kind string
	// Message is the message the program sees.
	Message string
}

// NewFetchRejection creates a FetchRejection with kind and message.
func NewFetchRejection(kind, message string) *FetchRejection {
	return &FetchRejection{Kind: kind, Message: message}
}

// Denial returns "CapabilityDenied: <message>" when the rejection is a capability denial.
func (r *FetchRejection) Denial() (string, bool) {
	if r == nil || r.Kind != "CapabilityDenied" {
		return "", false
	}
	return fmt.Sprintf("%s: %s", r.Kind, r.Message), true
}

// Value converts the rejection into a located HostError and records it on thrown.
func (r *FetchRejection) Value(thrown *Thrown) core.HostValue {
	thrown.Named(r.Kind, r.Message)
	err := core.NamedHostError(r.Kind, r.Message).
		WithField("kind", core.StringValue(r.Kind))
	return core.LocatedErrorValue(err)
}

// Error implements the standard error interface.
func (r *FetchRejection) Error() string {
	return fmt.Sprintf("%s: %s", r.Kind, r.Message)
}

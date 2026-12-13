package hostfunc

import (
	"context"
)

// Returned is the return type of a synchronous host function.
type Returned struct {
	// Kind says whether the result is available now or later.
	Kind ReturnedKind
	// Now is the result when it is available immediately.
	Now HostResult
	// Future produces the result when it is not.
	Future func(context.Context) HostResult
}

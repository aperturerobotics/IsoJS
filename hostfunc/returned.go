package hostfunc

import (
	"context"
)

// Returned is the return type of a synchronous host function.
type Returned struct {
	Kind   ReturnedKind
	Now    HostResult
	Future func(context.Context) HostResult
}

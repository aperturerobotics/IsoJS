package streaming

import (
	"context"
)

// HostFunction wraps a synchronous or asynchronous host callback exposed to the program.
type HostFunction struct {
	// Name is the function name.
	Name string
	// Arity is the number of declared parameters.
	Arity int
	// IsAsync reports whether the function returns a promise.
	IsAsync bool
	// Held keeps the VM from suspending while the function can still deliver data.
	Held    *SuspendGuard
	syncFn  func(args []HostValue) HostResult
	asyncFn func(ctx context.Context, args []HostValue) HostResult
}

// Call invokes a synchronous or asynchronous HostFunction with ctx and args.
func (f *HostFunction) Call(ctx context.Context, args ...HostValue) HostResult {
	if f.IsAsync {
		return f.asyncFn(ctx, args)
	}
	return f.syncFn(args)
}

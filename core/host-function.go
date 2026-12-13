package core

// HostFunction is a callable host function exposed to scripts.
type HostFunction struct {
	fn     func(args []HostValue) Returned
	guards []*SuspendGuard
}

// BlocksSuspend attaches a SuspendGuard to this function.
func (f *HostFunction) BlocksSuspend(guard *SuspendGuard) *HostFunction {
	f.guards = append(f.guards, guard)
	return f
}

// Guards returns the suspend guards attached to this function.
func (f *HostFunction) Guards() []*SuspendGuard {
	return f.guards
}

// Call invokes the host function and returns its Returned handle.
func (f *HostFunction) Call(args ...HostValue) Returned {
	return f.fn(args)
}

// CallAwait invokes the host function and waits for its completion.
func (f *HostFunction) CallAwait(args ...HostValue) (HostValue, error) {
	return f.fn(args).Await()
}

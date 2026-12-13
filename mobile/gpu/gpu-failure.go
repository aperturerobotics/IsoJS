package gpu

// GpuFailure is a GPU failure of a GpuSurface, or of GPU work a host draws into one.
type GpuFailure struct {
	// Kind says whose failure it is.
	Kind GpuErrorKind
	// Reason is why the work failed.
	Reason string
}

// Error returns the failure's reason.
func (f *GpuFailure) Error() string {
	return f.Reason
}

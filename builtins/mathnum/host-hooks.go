package builtins

// HostHooks holds optional host-provided capabilities.
type HostHooks struct {
	// Random supplies random numbers, and is nil when the host provides none.
	Random RandomProvider
}

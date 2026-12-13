package snapshot

// RunHost holds the host state attached to a VM instance.
type RunHost struct {
	// Run is the per-run metadata.
	Run *Run
	// Globals are the host globals bound in the VM.
	Globals []GlobalBinding
	// Functions is the table of host functions by index.
	Functions []FnEntry
	// Calls are the host calls currently in flight.
	Calls []*InFlight
	// Restarts are the calls to start again after a restore.
	Restarts []Restart
	// Restarted records restarted calls when no external executor is attached.
	Restarted []Restart // records restarted calls when no external executor is attached
	// ScopeIDs are the capability scopes granted to the run.
	ScopeIDs []string
	// BootImage is the baseline image the VM was started from, if any.
	BootImage *BootImage
	// BootDigest identifies BootImage.
	BootDigest string
	// LocalFns holds the host side closures referenced by local function values.
	LocalFns []any
	// HostData holds opaque per-run data owned by host extensions.
	HostData map[string]any
	// OnRestart is called when a call is restarted after a restore.
	OnRestart func(vm *VM, r Restart)
}

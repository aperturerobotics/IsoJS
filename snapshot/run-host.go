package snapshot

// RunHost holds the host state attached to a VM instance.
type RunHost struct {
	Run        *Run
	Globals    []GlobalBinding
	Functions  []FnEntry
	Calls      []*InFlight
	Restarts   []Restart
	Restarted  []Restart // records restarted calls when no external executor is attached
	ScopeIDs   []string
	BootImage  *BootImage
	BootDigest string
	LocalFns   []any
	HostData   map[string]any
	OnRestart  func(vm *VM, r Restart)
}

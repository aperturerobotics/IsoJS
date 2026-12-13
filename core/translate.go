package core

// Translate configures value translation between the VM and host functions.
type Translate struct {
	// Functions says how script functions cross to the host.
	Functions TranslateFunctions
}

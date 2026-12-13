package gpu

// AdapterInfo describes a graphics adapter for diagnostic messages.
type AdapterInfo struct {
	Name       string
	Backend    Backend
	Driver     string
	DriverInfo string
}

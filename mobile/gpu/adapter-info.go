package gpu

// AdapterInfo describes a graphics adapter for diagnostic messages.
type AdapterInfo struct {
	// Name is the adapter's name.
	Name string
	// Backend is the graphics API the adapter runs on.
	Backend Backend
	// Driver is the driver's name.
	Driver string
	// DriverInfo is the driver's version or extra description.
	DriverInfo string
}

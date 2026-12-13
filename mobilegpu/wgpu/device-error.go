package wgpu

// DeviceError is an error captured by an ErrorScope.
type DeviceError struct {
	// Filter is the filter of the scope that caught the error.
	Filter ErrorFilter
	// Message describes the error.
	Message string
}

// Error returns the error message.
func (e *DeviceError) Error() string { return e.Message }

package wgpu

// DeviceError is an error captured by an ErrorScope.
type DeviceError struct {
	Filter  ErrorFilter
	Message string
}

func (e *DeviceError) Error() string { return e.Message }

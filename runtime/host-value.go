package runtime

// HostValue represents a value exposed to a program as a host global.
type HostValue struct {
	// Data is the data payload of the value.
	Data Data
	// Fn is the host function, called with converted arguments, when the value is
	// a function.
	Fn func(args []Data) (Data, error)
}

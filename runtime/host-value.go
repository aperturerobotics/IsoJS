package runtime

// HostValue represents a value exposed to a program as a host global.
type HostValue struct {
	Data Data
	Fn   func(args []Data) (Data, error)
}

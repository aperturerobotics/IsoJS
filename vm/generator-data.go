package vm

// GeneratorData drives a generator object from Go. Step receives the resume
// mode (0 next, 1 return, 2 throw) and argument, and returns the produced
// value and whether the generator finished.
type GeneratorData struct {
	State HostGenState
	Step  func(m *Vm, mode uint8, arg Value) (Value, bool, error)
}

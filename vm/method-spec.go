package vm

// MethodSpec describes a built-in method installed by Methods.
type MethodSpec struct {
	Name   string
	Length int
	Fn     HostFn
}

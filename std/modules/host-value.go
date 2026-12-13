package modules

// HostValue is a host-provided value exposed to JavaScript modules.
type HostValue struct {
	Kind   HostValueKind
	Str    string
	Num    float64
	Bool   bool
	Object map[string]HostValue
	Fn     HostFunc
	Raw    any
}

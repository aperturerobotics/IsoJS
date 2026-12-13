package modules

// HostValue is a host-provided value exposed to JavaScript modules.
type HostValue struct {
	// Kind selects which of the other fields holds the value.
	Kind HostValueKind
	// Str is the value of a HostString.
	Str string
	// Num is the value of a HostNumber.
	Num float64
	// Bool is the value of a HostBool.
	Bool bool
	// Object is the properties of a HostObject.
	Object map[string]HostValue
	// Fn is the function of a HostFunction.
	Fn HostFunc
	// Raw is the opaque host value of a HostRaw.
	Raw any
}

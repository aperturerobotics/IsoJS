package streaming

// NamedMethod pairs a JavaScript property name with its HostFunction.
type NamedMethod struct {
	Name string
	Func *HostFunction
}

package strbuiltin

// MethodSpec describes one native method of a table installed by Methods.
type MethodSpec struct {
	Name   string
	Length int
	Fn     NativeFunc
}

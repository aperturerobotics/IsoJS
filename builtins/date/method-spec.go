package date

// MethodSpec describes a native method to attach to an object.
type MethodSpec struct {
	Name   string
	Length int
	Fn     NativeFn
}

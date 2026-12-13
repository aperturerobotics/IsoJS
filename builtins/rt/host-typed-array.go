package rt

// HostTypedArray describes a typed-array or ArrayBuffer view passed from host code.
type HostTypedArray struct {
	Kind  Elem
	Buf   *HostBuffer
	Start int
	Len   int
}

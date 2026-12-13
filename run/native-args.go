package run

// NativeArgs is what a native function is called with.
type NativeArgs struct {
	This      Value
	Args      []Value
	NewTarget *ID
}

package run

// NativeArgs is what a native function is called with.
type NativeArgs struct {
	// This is the receiver of the call.
	This Value
	// Args are the call's arguments.
	Args []Value
	// NewTarget is the constructor a new expression targets, or nil for a plain
	// call.
	NewTarget *ID
}

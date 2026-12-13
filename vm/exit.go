package vm

// Exit reports how Run left its base frame.
type Exit struct {
	// Kind is how the base frame was left.
	Kind ExitKind
	// Value is the returned or yielded value.
	Value Value
}

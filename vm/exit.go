package vm

// Exit reports how Run left its base frame.
type Exit struct {
	Kind  ExitKind
	Value Value
}

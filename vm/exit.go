package vm

// Exit reports how Run left its base frame.
//
// Value comes first and the struct is padded to 32 bytes so a whole Exit
// copies as two aligned 16 byte chunks, one holding Value and one the Kind
// word. A layout whose copy chunks straddle Value, as when Value sat at
// offset 8, makes every 16 byte load of Value span two stores, which cannot
// forward: 38 percent of CallbackRunner.Invoke's samples stalled reading a
// callback's result before 1e42520.
type Exit struct {
	// Value is the returned or yielded value.
	Value Value
	// Kind is how the base frame was left.
	Kind ExitKind
	// _ pads Exit to a multiple of 16 bytes.
	_ uint64
}

package vm

// Exit reports how Run left its base frame.
//
// Value comes first and the struct is padded to 48 bytes so a whole Exit
// copies as three aligned 16 byte chunks, each lying within one half of
// Value or the Kind word. At 40 bytes with Value at offset 8, the copy wrote
// chunks at offsets 0, 16 and 24, and every 16 byte load of Value spanned
// two of those stores, which cannot forward: 38 percent of
// CallbackRunner.Invoke's samples stalled reading a callback's result.
type Exit struct {
	// Value is the returned or yielded value.
	Value Value
	// Kind is how the base frame was left.
	Kind ExitKind
	// _ pads Exit to a multiple of 16 bytes.
	_ uint64
}

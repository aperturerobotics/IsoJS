package vm

// Resume describes how a generator resumed from bytecode hands its yields and completion back.
type Resume struct {
	// Tag is how the resumed generator hands values back.
	Tag ResumeKind
	// CollectID is the target array for ResumeCollect.
	CollectID Id
	// Body is the body PC of the for-of loop a ResumeLoop generator yields
	// to, the loop's op.B, so a yield jumps there without reading the op,
	// or the PC of the OpDelegateResult after the OpDelegateCall that
	// entered a ResumeDelegate generator.
	Body uint32
}

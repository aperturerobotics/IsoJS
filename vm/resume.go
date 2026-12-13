package vm

// Resume describes how a generator resumed from bytecode hands its yields and completion back.
type Resume struct {
	Tag ResumeKind
	// CollectID is the target array for ResumeCollect.
	CollectID Id
}

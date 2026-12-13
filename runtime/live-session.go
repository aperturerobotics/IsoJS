package runtime

// LiveSession represents a single-thread, non-snapshotable live VM session.
type LiveSession struct {
	rt     Runtime
	run    *Run
	source string
}

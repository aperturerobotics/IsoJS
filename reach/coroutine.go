package reach

// Coroutine represents a VM coroutine with an optional saved frame and promise.
type Coroutine struct {
	Saved   *SavedFrame
	Promise *Id
}

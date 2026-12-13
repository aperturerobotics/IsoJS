package reach

// Coroutine represents a VM coroutine with an optional saved frame and promise.
type Coroutine struct {
	// Saved is the suspended execution, or nil when there is none.
	Saved *SavedFrame
	// Promise is the promise the coroutine settles, or nil when there is none.
	Promise *Id
}

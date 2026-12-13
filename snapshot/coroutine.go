package snapshot

// Coroutine represents a suspended async/generator coroutine.
type Coroutine struct {
	// ID is the coroutine slot index.
	ID uint32
	// Saved is the suspended frame, or nil while running.
	Saved *SavedFrame
}

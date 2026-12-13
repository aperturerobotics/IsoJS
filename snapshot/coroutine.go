package snapshot

// Coroutine represents a suspended async/generator coroutine.
type Coroutine struct {
	ID    uint32
	Saved *SavedFrame
}

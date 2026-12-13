package host

// Coroutine is an async function or generator that can suspend.
type Coroutine struct {
	Saved *SavedCoroutine
	// Promise is the async function's result promise, or NoID.
	Promise   ID
	Async     bool
	Generator bool
	Running   bool
	Done      bool
}

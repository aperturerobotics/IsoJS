package host

// Coroutine is an async function or generator that can suspend.
type Coroutine struct {
	// Saved is the suspended state, or nil while running or done.
	Saved *SavedCoroutine
	// Promise is the async function's result promise, or NoID.
	Promise ID
	// Async reports that the coroutine is an async function.
	Async bool
	// Generator reports that the coroutine is a generator.
	Generator bool
	// Running reports that the coroutine is currently executing.
	Running bool
	// Done reports that the coroutine finished.
	Done bool
}

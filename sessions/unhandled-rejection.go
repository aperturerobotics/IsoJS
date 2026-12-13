package sessions

// UnhandledRejection records an unhandled rejected promise.
type UnhandledRejection struct {
	// Promise is the rejected promise.
	Promise ObjID
	// Reason is the value the promise was rejected with.
	Reason Value
}

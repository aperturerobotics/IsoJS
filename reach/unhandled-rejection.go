package reach

// UnhandledRejection pairs a rejected promise Id with its rejection reason.
type UnhandledRejection struct {
	// Promise is the rejected promise.
	Promise Id
	// Reason is the value the promise was rejected with.
	Reason Value
}

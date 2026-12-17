package vm

// PromiseData holds a promise's settlement state and registered reactions.
type PromiseData struct {
	// Status is whether the promise is pending, fulfilled, or rejected.
	Status PromiseStatus
	// Value is the fulfilled value or the rejection reason.
	Value Value
	// Reactions is the reactions waiting for the promise to settle.
	Reactions []Reaction
	// Handled reports whether a rejection handler has been attached.
	Handled bool
	// Site is where the program made the promise, psychoscript's
	// PromiseData site: a rejection whose failure reason has no site yet
	// is located there (rejectedAt). Site.Func is nil when no program
	// frame was running.
	Site CallSite
}

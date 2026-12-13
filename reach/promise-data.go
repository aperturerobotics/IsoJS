package reach

// PromiseData holds a Promise's state and pending reactions.
type PromiseData struct {
	// State is whether the promise is pending, fulfilled or rejected.
	State PromiseStateKind
	// Result is the value or reason of a settled promise.
	Result Value
	// Reactions is the reactions waiting for the promise to settle.
	Reactions []Reaction
}

package run

// PromiseData is a promise's state.
type PromiseData struct {
	State   PromiseState
	Value   Value
	Handled bool
	Thrown  *ThrowSite
}

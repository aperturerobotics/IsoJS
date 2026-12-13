package snapshot

// PromiseData holds the internal state of a JS Promise.
type PromiseData struct {
	State     PromiseState
	Result    Value
	Reactions []Reaction
	Thrown    *Thrown
}

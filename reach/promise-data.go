package reach

// PromiseData holds a Promise's state and pending reactions.
type PromiseData struct {
	State     PromiseStateKind
	Result    Value
	Reactions []Reaction
}

package vm

// PromiseData holds a promise's settlement state and registered reactions.
type PromiseData struct {
	Status    PromiseStatus
	Value     Value
	Reactions []Reaction
	Handled   bool
}

package object

// PromiseData is a promise's state, its pending reactions, and where it was
// made and rejected.
type PromiseData struct {
	State     PromiseState
	Reactions []Reaction
	// Site is where the program made it; a reason it rejects with, not located
	// yet, is thrown there.
	Site *CallSite
	// Thrown is where its rejection reason was thrown, once rejected.
	Thrown *Thrown
}

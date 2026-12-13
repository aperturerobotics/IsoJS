package object

// KindPromise is a promise.
type KindPromise struct {
	// Data holds the promise state and its reactions.
	Data *PromiseData
}

func (*KindPromise) isKind() {}

package run

// Unhandled is a rejected promise nothing handled.
type Unhandled struct {
	Promise ID
	Reason  Value
}

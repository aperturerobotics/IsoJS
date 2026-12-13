package host

// Rejection is a rejected promise nothing handled yet, with its reason.
type Rejection struct {
	Promise ID
	Reason  Value
}

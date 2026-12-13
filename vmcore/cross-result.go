package vmcore

// CrossResult is the host's answer to a crossing: data, or a failure message.
type CrossResult struct {
	// Data is the data the host answered with, when the crossing did not fail.
	Data Data
	// Failed is set when the host refused or could not take the crossing.
	Failed bool
	// Message is the failure's message, set with Failed.
	Message string
}

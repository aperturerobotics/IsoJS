package vmcore

// CrossResult is the host's answer to a crossing: data, or a failure message.
type CrossResult struct {
	Data    Data
	Failed  bool
	Message string
}

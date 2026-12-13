package reach

// UnhandledRejection pairs a rejected promise Id with its rejection reason.
type UnhandledRejection struct {
	Promise Id
	Reason  Value
}

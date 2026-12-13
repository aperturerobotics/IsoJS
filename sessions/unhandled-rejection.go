package sessions

// UnhandledRejection records an unhandled rejected promise.
type UnhandledRejection struct {
	Promise ObjID
	Reason  Value
}

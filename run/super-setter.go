package run

// SuperSetter holds a program setter, its receiver, and the assigned value returned by PutSuper.
type SuperSetter struct {
	Setter   Value
	Receiver Value
	Value    Value
}

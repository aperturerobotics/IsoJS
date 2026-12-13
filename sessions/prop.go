package sessions

// Prop is a single property slot on an object.
type Prop struct {
	Key    Atom
	Flags  uint8
	Val    Value
	Getter Value
	Setter Value
}

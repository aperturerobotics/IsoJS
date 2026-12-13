package vm

// Prop stores an object's named own property.
type Prop struct {
	Key    Atom
	Value  Value
	Flags  PropFlags
	Getter *Value
	Setter *Value
}

package run

// Names holds the atoms of property keys the VM reads by name.
type Names struct {
	Name        Atom
	Message     Atom
	Stack       Atom
	Prototype   Atom
	Constructor Atom
	Length      Atom
	Next        Atom
	Return      Atom
	Done        Atom
	Value       Atom
}

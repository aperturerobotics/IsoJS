package vm

// Names holds the atoms of property names the VM uses directly.
type Names struct {
	Length      Atom
	Name        Atom
	Prototype   Atom
	Constructor Atom
	Message     Atom
	Next        Atom
	Done        Atom
	Value       Atom
	Then        Atom
	ToString    Atom
	ValueOf     Atom
	ToJSON      Atom
	Size        Atom
	Return      Atom
	Cause       Atom
	Stack       Atom
	Status      Atom
	Reason      Atom
	Errors      Atom
	ByteLength  Atom
	ByteOffset  Atom
	Buffer      Atom
}

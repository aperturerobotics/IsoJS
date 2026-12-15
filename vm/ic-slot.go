package vm

// ICSlot caches a monomorphic property read at one instruction. It holds
// either an own data property of one object, found by its shape, or a data
// property on the receiver's direct prototype, found by the prototype's id.
//
// A prototype entry is validated in full on every hit rather than trusted: the
// receiver must have Holder as its prototype, no own properties, and not be a
// function (whose virtual properties answer before its prototype), and Holder
// must still hold the key as a plain data property at Index. Any edit to
// either object therefore only makes the entry miss. Its key is never an array
// index or length, so array and typed array receivers answer nothing first.
type ICSlot struct {
	// Shape is the object shape an own entry was filled for, or zero when the
	// slot holds no own entry.
	Shape uint32
	// Index is the position of the property in the property list of the
	// object (own entry) or of Holder (prototype entry).
	Index int32
	// Holder is the prototype a prototype entry reads from.
	Holder Id
	// Proto marks a prototype entry.
	Proto bool
}

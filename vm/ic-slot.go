package vm

// ICSlot caches a monomorphic property read at one instruction. It holds
// either an own data property of an ordinary object or a function, found by
// the receiver's shape, or a data property on the receiver's prototype or the
// prototype's prototype, found by that object's id.
//
// Shapes name key sequences (PropTable.Shape), and ordinary objects built
// with the same keys in the same order share one, so a slot filled from one
// object hits for every object built the same way. An own entry still checks
// the key and that the property is data on every hit.
//
// A prototype entry is validated in full on every hit rather than trusted: the
// receiver must have Holder as its prototype and either be an ordinary object
// with the shape the entry was filled for, which lacked the key, or have no
// own properties and not be a function (whose virtual properties answer
// before its prototype). Holder must still hold the key as a plain data
// property at Index. Any edit to either object therefore only makes the entry
// miss. Its key is never an array index or length, so array and typed array
// receivers answer nothing first.
//
// An entry with a Mid reaches one prototype further, as a method a class
// inherits from the class it extends does: the receiver's prototype must have
// the shape Mid, which lacked the key, and Holder as its own prototype.
//
// An OpNewLiteral slot instead holds the shared shape its n fields end at:
// Shape is that shape, Index is n and Holder is the tag of the heap whose
// shape tree numbered it (Heap.literalTag). Tags lie above every object id,
// and a shape of n keys has exactly n properties, so a property read never
// hits such an entry, and a literal never trusts a read entry.
type ICSlot struct {
	// Shape is the receiver shape the entry was filled for. Zero means no own
	// entry, or a prototype entry for receivers with no own properties.
	Shape uint32
	// Index is the position of the property in the property list of the
	// object (own entry) or of Holder (prototype entry).
	Index int32
	// Holder is the prototype a prototype entry reads from.
	Holder Id
	// Mid is the shape of the receiver's prototype when Holder is that
	// prototype's own prototype, and zero when it is the receiver's.
	Mid uint32
	// Proto marks a prototype entry.
	Proto bool
}

package rt

// PropFlags describes property descriptor attributes.
type PropFlags uint8

const (
	// PropWritable allows the value to be changed.
	PropWritable PropFlags = 1 << 0
	// PropEnumerable includes the property in enumeration.
	PropEnumerable PropFlags = 1 << 1
	// PropConfigurable allows the property to be deleted or redefined.
	PropConfigurable PropFlags = 1 << 2
	// PropAccessor marks a getter and setter property.
	PropAccessor PropFlags = 1 << 3

	// PropDefault is the default for an ordinary assignment: writable, enumerable
	// and configurable.
	PropDefault = PropWritable | PropEnumerable | PropConfigurable
	// PropHidden is writable and configurable but not enumerable, as built-in
	// methods are.
	PropHidden = PropWritable | PropConfigurable
	// PropFixed is no flags, which makes a property read only, hidden and
	// permanent.
	PropFixed = 0
)

// ObjFlags tracks object-level integrity and capability flags.
type ObjFlags uint8

const (
	// ObjSealed marks a sealed object.
	ObjSealed ObjFlags = 1 << 0
	// ObjFrozen marks a frozen object.
	ObjFrozen ObjFlags = 1 << 1
	// ObjNonExtensible marks an object that cannot be extended.
	ObjNonExtensible ObjFlags = 1 << 2
	// ObjHasAccessors marks an object with at least one accessor property.
	ObjHasAccessors ObjFlags = 1 << 3
	// ObjNamespace marks a module namespace object.
	ObjNamespace ObjFlags = 1 << 4
)

// ObjKind discriminates internal object slots on the VM heap.
type ObjKind uint8

const (
	// ObjPlain is an ordinary object.
	ObjPlain ObjKind = iota
	// ObjArray is an array, whose elements are in ArrayItems.
	ObjArray
	// ObjArguments is an arguments object.
	ObjArguments
	// ObjFunction is a native function.
	ObjFunction
	// ObjBound is a bound function.
	ObjBound
	// ObjError is an error object.
	ObjError
	// ObjPromise is a promise.
	ObjPromise
	// ObjMap is a Map, whose entries are in MapData.
	ObjMap
	// ObjSet is a Set, whose entries are in MapData.
	ObjSet
	// ObjWeakMap is a WeakMap.
	ObjWeakMap
	// ObjWeakSet is a WeakSet.
	ObjWeakSet
	// ObjGenerator is a generator.
	ObjGenerator
	// ObjIterHelper is an iterator helper.
	ObjIterHelper
	// ObjArrayIter is an array iterator.
	ObjArrayIter
	// ObjMapIter is a Map or Set iterator.
	ObjMapIter
	// ObjStrIter is a string iterator.
	ObjStrIter
	// ObjExoticIter is a live iterator over an array or a byte view.
	ObjExoticIter
	// ObjRegExp is a RegExp, whose state is in RegExpData.
	ObjRegExp
	// ObjDate is a Date.
	ObjDate
	// ObjBytes is an ArrayBuffer, DataView, or typed array, which BytesData
	// describes.
	ObjBytes
	// ObjStorage is the raw byte store that the byte views share, which Storage
	// holds.
	ObjStorage
	// ObjURL is a URL.
	ObjURL
	// ObjSearchParams is a URLSearchParams.
	ObjSearchParams
	// ObjHeaders is a Headers.
	ObjHeaders
	// ObjBoolean is a Boolean wrapper object, whose primitive is in PrimVal.
	ObjBoolean
	// ObjNumber is a Number wrapper object.
	ObjNumber
	// ObjString is a String wrapper object.
	ObjString
)

// IterKind selects keys, values, or entries for built-in iterators.
type IterKind uint8

const (
	// IterKeys yields the keys.
	IterKeys IterKind = iota
	// IterValues yields the values.
	IterValues
	// IterEntries yields the key and value pairs.
	IterEntries
)

// NativeFn is the signature of a built-in native function.
type NativeFn func(vm *VM, this Value, args []Value, callee Id) (Value, error)

// VM holds the heap, realm, console log buffer, and host buffer lends.
type VM struct {
	// Heap holds the objects, and slot 0 is an unused sentinel so that Id 0 means
	// null.
	Heap []*Object
	// Realm holds the ids of the well-known prototypes and global objects.
	Realm Realm
	// Logs holds the console output lines.
	Logs []string
	// ConsoleState holds the state of the console built-in.
	ConsoleState any
	// Lends records the host buffers lent to storage objects.
	Lends []HostLend
	// NextSym is the next symbol identifier to allocate, above the well-known
	// symbols.
	NextSym uint32
	// NowMS returns the current time in milliseconds when it is set, for console
	// timers.
	NowMS func() float64
	// Strings holds the interned strings, indexed by StrId.
	Strings []string
	// StringIndex maps an interned string to its StrId.
	StringIndex map[string]StrId
}

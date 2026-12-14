package strbuiltin

// VM is the execution environment: heap, globals, intrinsics, and host hooks.
type VM struct {
	// Heap holds the objects of the heap by id; slot 0 is reserved.
	Heap []*Object
	// Globals maps the names of the global bindings to their values.
	Globals map[string]Value
	// Realm holds the intrinsic prototypes.
	Realm Realm

	// Locale performs locale-sensitive comparison and formatting when set; without
	// it comparison orders by NFC code units and numbers format as ToString.
	Locale LocaleProvider
	// Random supplies Math.random values when set; otherwise a xorshift generator
	// seeded by RNG is used.
	Random RandomSource
	// RNG is the state of the fallback Math.random generator; it must be non-zero.
	RNG uint64

	// MaxStringLength bounds the strings built-ins produce.
	MaxStringLength int
	// MaxArrayLength bounds the arrays built-ins produce or read.
	MaxArrayLength int
}

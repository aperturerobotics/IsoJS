package builtins

// VM is the execution environment for String, Number, and Math builtins.
type VM struct {
	// Atoms holds the interned and allocated strings.
	Atoms *StringTable
	// Heap holds the objects, and slot 0 is a sentinel.
	Heap []*Object
	// Globals holds the global variables.
	Globals map[string]Value
	// Realm holds the ids of the built-in prototypes and objects.
	Realm Realm
	// RNG is the state of the random number generator.
	RNG uint64
	// Host holds the host-provided capabilities.
	Host HostHooks
	// Locale is the locale provider, or nil when there is none.
	Locale LocaleProvider
	// MaxStringLen is the upper bound on string length in UTF-16 code units.
	MaxStringLen int
	// MaxArrayLen is the upper bound on array length.
	MaxArrayLen int
	// Stack is the value stack.
	Stack []Value
	// Frames holds the active resumable native frames, innermost last.
	Frames []*NativeFrame
	// FuelNativeCalls counts the native calls the built-ins made, for fuel
	// accounting.
	FuelNativeCalls int
	// FuelSteps counts the steps the built-ins ran, for fuel accounting.
	FuelSteps int
	// FuelMethodCalls counts the method calls the built-ins made, for fuel
	// accounting.
	FuelMethodCalls int
	// BytecodeBuiltins counts the built-in calls that stood in for bytecode.
	BytecodeBuiltins int
}

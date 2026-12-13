package core

import "math/bits"

// Elem identifies the element kind of a typed array, ArrayBuffer, or DataView.
type Elem uint8

const (
	// ElemU8 is a Uint8Array.
	ElemU8 Elem = iota
	// ElemInt8 is an Int8Array.
	ElemInt8
	// ElemUint8Clamped is a Uint8ClampedArray.
	ElemUint8Clamped
	// ElemInt16 is an Int16Array.
	ElemInt16
	// ElemUint16 is a Uint16Array.
	ElemUint16
	// ElemInt32 is an Int32Array.
	ElemInt32
	// ElemUint32 is a Uint32Array.
	ElemUint32
	// ElemFloat16 is a Float16Array.
	ElemFloat16
	// ElemFloat32 is a Float32Array.
	ElemFloat32
	// ElemFloat64 is a Float64Array.
	ElemFloat64
	// ElemBigInt64 is a BigInt64Array.
	ElemBigInt64
	// ElemBigUint64 is a BigUint64Array.
	ElemBigUint64
	// ElemArrayBuffer is an ArrayBuffer.
	ElemArrayBuffer
	// ElemDataView is a DataView.
	ElemDataView
)

// TypedElems lists all typed array element kinds in canonical TypedProto order.
var TypedElems = [...]Elem{
	ElemU8,
	ElemInt8,
	ElemUint8Clamped,
	ElemInt16,
	ElemUint16,
	ElemInt32,
	ElemUint32,
	ElemFloat16,
	ElemFloat32,
	ElemFloat64,
	ElemBigInt64,
	ElemBigUint64,
}

// Lazy built-in group bitmasks stored in StdProtos.Loaded.
const (
	// LazyRegExp is the bit of the RegExp group.
	LazyRegExp uint16 = 1 << 0
	// LazyDate is the bit of the Date group.
	LazyDate uint16 = 1 << 1
	// LazyBytes is the bit of the group with Uint8Array, Buffer, TextEncoder,
	// TextDecoder, atob and btoa.
	LazyBytes uint16 = 1 << 2
	// LazyCollections is the bit of the group with Map, Set, Object, WeakMap and
	// WeakSet.
	LazyCollections uint16 = 1 << 3
	// LazyURI is the bit of the URI encoding and decoding functions group.
	LazyURI uint16 = 1 << 4
	// LazyWeb is the bit of the group with URL, URLSearchParams and Headers.
	LazyWeb uint16 = 1 << 5
	// LazyWebGlobals is the bit of the group with crypto and structuredClone.
	LazyWebGlobals uint16 = 1 << 6
	// LazyBigInt is the bit of the BigInt group.
	LazyBigInt uint16 = 1 << 7
	// LazyConsole is the bit of the console group.
	LazyConsole uint16 = 1 << 8
	// LazySymbols is the bit of the group with Symbol and the Object symbol
	// support.
	LazySymbols uint16 = 1 << 9
	// LazyFromAsync is the bit of the Array.fromAsync group.
	LazyFromAsync uint16 = 1 << 10
	// LazyTyped is the bit of the group with ArrayBuffer, DataView and the typed
	// arrays other than Uint8Array.
	LazyTyped uint16 = 1 << 11

	typedArraySlotCount = 11
	lazyGroupSlotCount  = 12
)

// StdProtos holds the standard-library prototype IDs beyond core Realm slots.
type StdProtos struct {
	// RegExp is the RegExp prototype.
	RegExp ID
	// Date is the Date prototype.
	Date ID
	// Uint8 is the Uint8Array prototype.
	Uint8 ID
	// Buffer is the Buffer prototype.
	Buffer ID
	// TextEncoder is the TextEncoder prototype.
	TextEncoder ID
	// TextDecoder is the TextDecoder prototype.
	TextDecoder ID
	// WeakMap is the WeakMap prototype.
	WeakMap ID
	// WeakSet is the WeakSet prototype.
	WeakSet ID
	// IteratorHelper is the iterator helper prototype.
	IteratorHelper ID
	// URIError is the URIError prototype.
	URIError ID
	// URL is the URL prototype.
	URL ID
	// Params is the URLSearchParams prototype.
	Params ID
	// Headers is the Headers prototype.
	Headers ID
	// ArrayBuffer is the ArrayBuffer prototype.
	ArrayBuffer ID
	// DataView is the DataView prototype.
	DataView ID
	// Math is the Math object.
	Math ID
	// JSON is the JSON object.
	JSON ID
	// Crypto is the crypto object.
	Crypto ID
	// BigInt is the BigInt prototype.
	BigInt ID
	// Typed holds the typed array prototypes from Int8Array through
	// BigUint64Array, indexed by element kind minus ElemInt8.
	Typed [typedArraySlotCount]ID
	// Loaded is the bitmask of lazy groups already installed.
	Loaded uint16
}

// TypedProto returns the prototype ID for a typed array element kind,
// ArrayBuffer, or DataView in O(1) time.
func (s *StdProtos) TypedProto(elem Elem) ID {
	// Dispatch directly on the element kind without scanning TypedElems.
	switch elem {
	case ElemU8:
		return s.Uint8
	case ElemArrayBuffer:
		return s.ArrayBuffer
	case ElemDataView:
		return s.DataView
	default:
		if elem >= ElemInt8 && elem <= ElemBigUint64 {
			return s.Typed[int(elem-ElemInt8)]
		}
		return s.Typed[0]
	}
}

type lazyGroupSpec struct {
	bit   uint16
	names []string
	setup func(*VM)
}

var lazyGroups = [...]lazyGroupSpec{
	{LazyRegExp, []string{"RegExp"}, setupLazyRegExp},
	{LazyDate, []string{"Date"}, setupLazyDate},
	{LazyBytes, []string{"Uint8Array", "Buffer", "TextEncoder", "TextDecoder", "atob", "btoa"}, setupLazyBytes},
	{LazyTyped, []string{
		"ArrayBuffer", "DataView",
		"Uint16Array", "Uint32Array", "Int32Array",
		"Float32Array", "Float64Array", "Int8Array",
		"Uint8ClampedArray", "Int16Array", "Float16Array",
		"BigInt64Array", "BigUint64Array",
	}, setupLazyTyped},
	{LazyCollections, []string{"Map", "Set", "Object", "WeakMap", "WeakSet"}, setupLazyCollections},
	{LazyURI, []string{"encodeURI", "encodeURIComponent", "decodeURI", "decodeURIComponent"}, setupLazyURI},
	{LazyWeb, []string{"URL", "URLSearchParams", "Headers"}, setupLazyWeb},
	{LazyWebGlobals, []string{"crypto", "structuredClone"}, setupLazyWebGlobals},
	{LazyBigInt, []string{"BigInt"}, setupLazyBigInt},
	{LazyConsole, []string{"console"}, setupLazyConsole},
	{LazySymbols, []string{"Symbol", "Object"}, setupLazySymbols},
	{LazyFromAsync, []string{"Array"}, setupLazyFromAsync},
}

// lazyBitsByGlobal maps each global name to the bits of the lazy groups it triggers.
var lazyBitsByGlobal = buildLazyBitsByGlobal()

// lazySetupBySlot maps each lazy group's bit position to its setup function.
var lazySetupBySlot = buildLazySetupBySlot()

// buildLazyBitsByGlobal builds the O(1) lookup table from global names to lazy group bitmasks.
func buildLazyBitsByGlobal() map[string]uint16 {
	table := make(map[string]uint16, 40)
	for _, g := range lazyGroups {
		for _, name := range g.names {
			table[name] |= g.bit
		}
	}
	return table
}

// buildLazySetupBySlot builds the O(1) lookup table from bit positions to group setup functions.
func buildLazySetupBySlot() [lazyGroupSlotCount]func(*VM) {
	var table [lazyGroupSlotCount]func(*VM)
	for _, g := range lazyGroups {
		slot := bits.TrailingZeros16(g.bit)
		if slot < lazyGroupSlotCount {
			table[slot] = g.setup
		}
	}
	return table
}

// Ensure installs the lazy built-in group identified by bit at most once.
func Ensure(vm *VM, bit uint16) {
	// Skip groups already loaded in this realm.
	if vm.Realm.Std.Loaded&bit != 0 {
		return
	}
	vm.Realm.Std.Loaded |= bit

	// Run the group's setup callback when bit identifies a single valid group.
	if bit != 0 && bit&(bit-1) == 0 {
		slot := bits.TrailingZeros16(bit)
		if slot < lazyGroupSlotCount && lazySetupBySlot[slot] != nil {
			vm.MakingBuiltins(lazySetupBySlot[slot])
		}
	}
}

// HasUnloadedGlobal reports whether name triggers any lazy group not yet loaded.
func HasUnloadedGlobal(vm *VM, name string) bool {
	mask := lazyBitsByGlobal[name]
	return (mask &^ vm.Realm.Std.Loaded) != 0
}

// EnsureGlobal installs all lazy groups triggered by name and reports whether any matched.
func EnsureGlobal(vm *VM, name string) bool {
	// Look up all lazy groups triggered by name and install each once.
	mask, ok := lazyBitsByGlobal[name]
	if !ok {
		return false
	}
	ensureBitMask(vm, mask)
	return true
}

// EnsureGlobals installs all lazy groups required by a slice of referenced global atoms.
func EnsureGlobals(vm *VM, globals []Atom) {
	// Resolve each atom to its lazy bitmask without intermediate slice allocations.
	for _, a := range globals {
		mask := lazyBitsByGlobal[vm.Atoms.Text(a)]
		if pending := mask &^ vm.Realm.Std.Loaded; pending != 0 {
			ensureBitMask(vm, pending)
		}
	}
}

// EnsureProgram installs all lazy groups required by program's global references,
// plus lazy members of Object and Array when the program references "constructor".
func EnsureProgram(vm *VM, program *Program) {
	EnsureGlobals(vm, program.Globals)
	if program.NamesConstructor {
		Ensure(vm, LazyCollections)
		Ensure(vm, LazySymbols)
		Ensure(vm, LazyFromAsync)
	}
}

func ensureBitMask(vm *VM, mask uint16) {
	for mask != 0 {
		bit := mask & -mask
		mask &^= bit
		Ensure(vm, bit)
	}
}

func setupLazyRegExp(vm *VM)      { vm.Hooks.RegExpSetup(vm) }
func setupLazyDate(vm *VM)        { vm.Hooks.DateSetup(vm) }
func setupLazyBytes(vm *VM)       { vm.Hooks.BytesSetup(vm); vm.Hooks.BufferSetup(vm) }
func setupLazyTyped(vm *VM)       { vm.Hooks.TypedSetup(vm) }
func setupLazyCollections(vm *VM) { vm.Hooks.SetsSetup(vm) }
func setupLazyURI(vm *VM)         { vm.Hooks.URISetup(vm) }
func setupLazyWeb(vm *VM)         { vm.Hooks.WebSetup(vm) }
func setupLazyWebGlobals(vm *VM)  { vm.Hooks.WebSetupGlobals(vm) }
func setupLazyBigInt(vm *VM)      { vm.Hooks.BigIntSetup(vm) }
func setupLazyConsole(vm *VM)     { vm.Hooks.ObjectSetupConsole(vm) }
func setupLazySymbols(vm *VM)     { vm.Hooks.ObjectSetupSymbols(vm) }
func setupLazyFromAsync(vm *VM)   { vm.Hooks.ArraySetupFromAsync(vm) }

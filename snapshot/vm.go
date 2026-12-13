package snapshot

import (
	"sync"
)

// VM is the execution state of a IsoJS virtual machine.
type VM struct {
	// Host is the host side state, or nil when no host is attached.
	Host *RunHost
	// Limits are the execution limits.
	Limits Limits
	// Atoms is the string table.
	Atoms *Strings
	// Heap holds the objects.
	Heap Heap
	// GC is the collection state of the heap.
	GC GCState
	// Cells are the variable cells captured by closures.
	Cells []Slot
	// Stack is the value stack shared by all frames.
	Stack []Slot
	// Frames is the call stack.
	Frames []*Frame
	// SpareFrames are frames kept for reuse.
	SpareFrames []*Frame
	// Handlers are the active exception handlers.
	Handlers []Handler
	// Realm holds the intrinsic prototype ids.
	Realm Realm
	// Names holds the pre-interned well known property atoms.
	Names Names
	// GlobalMap maps global names to their values.
	GlobalMap map[Atom]Value
	// Globals holds the global variable slots.
	Globals []Value
	// GlobalNames holds the atom for each entry of Globals.
	GlobalNames []Atom
	// CharStrs caches single character strings by code unit.
	CharStrs []StrID
	// Protos are the compiled function prototypes.
	Protos []*FuncProto
	// NativeProto is the prototype shared by native function closures.
	NativeProto *FuncProto
	// Consts is the constant pool.
	Consts []Value
	// Templates are the template literal sites.
	Templates []TemplateSite
	// TemplateObjs caches the template objects created for Templates.
	TemplateObjs []*ID
	// Jobs is the pending job queue.
	Jobs []Job
	// Inbox holds host call results waiting to settle promises.
	Inbox []InboxEntry
	// Coroutines are the suspended coroutines.
	Coroutines []Coroutine
	// FreeCoroutines are coroutine slots available for reuse.
	FreeCoroutines []uint32
	// Logs holds the console output.
	Logs []string
	// Console holds the console counters, timers and indentation.
	Console *ConsoleState
	// RNG is the state of the random number generator.
	RNG uint64
	// ArraysWalked records that existing arrays were converted to the dense form.
	ArraysWalked bool
	// LazyBuiltins lists the objects whose standard built-ins are installed on demand.
	LazyBuiltins []uint32
	// LoadedCode tracks the sources loaded at run time.
	LoadedCode *LoadedCodeState
	// BigInts is the BigInt intern table.
	BigInts BigIntIntern
	// Session holds the state shared across a session's evaluations.
	Session *SessionState
	// SnapshotBase records the baseline counts used to detect state created after boot.
	SnapshotBase Base
	// LineOffset is the number of lines the source is shifted by in reported positions.
	LineOffset uint32
	// StepsUsed is the number of instructions executed so far.
	StepsUsed uint64
	// Code is the program source text.
	Code string
	// Fatal is the diagnostic that stopped execution, if any.
	Fatal *Diagnostic
	// NoUpvals is the shared empty upvalue list.
	NoUpvals []uint32
	// NativeList are the registered native functions by index.
	NativeList []NativeFn
	mu         sync.Mutex
}

// NewVM initializes a fresh VM with built-in prototypes and default state.
func NewVM(host *RunHost, limits Limits, atoms *Strings) *VM {
	// Default the host and string table so a fresh VM is usable standalone.
	if host == nil {
		host = BareRunHost()
	}
	if atoms == nil {
		atoms = FreshStrings()
	}
	vm := &VM{
		Host:        host,
		Limits:      limits,
		Atoms:       atoms,
		Heap:        NewHeap(),
		GlobalMap:   make(map[Atom]Value),
		NativeProto: &FuncProto{Meta: &ProtoMeta{Name: "<native>"}},
		RNG:         1,
	}
	vm.Setup()
	return vm
}

// Setup installs the core realm intrinsics (Object.prototype, Function.prototype, Array.prototype)
// and standard built-in native functions in deterministic order.
func (vm *VM) Setup() {
	// Setup is a no-op once the heap has objects.
	if vm.Heap.Len() > 0 {
		return
	}

	// Allocate the core prototypes and record them in the realm.
	objProto := vm.Heap.Alloc(NewObj(nil, KindPlain))
	fnProto := vm.Heap.Alloc(NewObj(&objProto, KindPlain))
	arrProto := vm.Heap.Alloc(NewObj(&objProto, KindPlain))
	vm.Realm = Realm{
		ObjectProto:   objProto,
		FunctionProto: fnProto,
		ArrayProto:    arrProto,
	}

	// Intern the well known property names.
	vm.Names = Names{
		Length:  vm.Atoms.Intern("length"),
		Message: vm.Atoms.Intern("message"),
		Name:    vm.Atoms.Intern("name"),
	}

	// Allocate one object per default native function and record the baseline counts.
	vm.NativeList = defaultNatives()
	for _, n := range vm.NativeList {
		o := NewObj(&fnProto, KindNative)
		o.NativeName = n.Name
		vm.Heap.Alloc(o)
	}
	vm.SnapshotBase = BaseOf(vm)
}

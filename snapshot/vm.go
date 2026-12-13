package snapshot

import (
	"sync"
)

// VM is the execution state of a IsoJS virtual machine.
type VM struct {
	Host           *RunHost
	Limits         Limits
	Atoms          *Strings
	Heap           Heap
	GC             GCState
	Cells          []Slot
	Stack          []Slot
	Frames         []*Frame
	SpareFrames    []*Frame
	Handlers       []Handler
	Realm          Realm
	Names          Names
	GlobalMap      map[Atom]Value
	Globals        []Value
	GlobalNames    []Atom
	CharStrs       []StrID
	Protos         []*FuncProto
	NativeProto    *FuncProto
	Consts         []Value
	Templates      []TemplateSite
	TemplateObjs   []*ID
	Jobs           []Job
	Inbox          []InboxEntry
	Coroutines     []Coroutine
	FreeCoroutines []uint32
	Logs           []string
	Console        *ConsoleState
	RNG            uint64
	ArraysWalked   bool
	LazyBuiltins   []uint32
	LoadedCode     *LoadedCodeState
	BigInts        BigIntIntern
	Session        *SessionState
	SnapshotBase   Base
	LineOffset     uint32
	StepsUsed      uint64
	Code           string
	Fatal          *Diagnostic
	NoUpvals       []uint32
	NativeList     []NativeFn
	mu             sync.Mutex
}

// NewVM initializes a fresh VM with built-in prototypes and default state.
func NewVM(host *RunHost, limits Limits, atoms *Strings) *VM {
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
	if vm.Heap.Len() > 0 {
		return
	}
	objProto := vm.Heap.Alloc(NewObj(nil, KindPlain))
	fnProto := vm.Heap.Alloc(NewObj(&objProto, KindPlain))
	arrProto := vm.Heap.Alloc(NewObj(&objProto, KindPlain))
	vm.Realm = Realm{
		ObjectProto:   objProto,
		FunctionProto: fnProto,
		ArrayProto:    arrProto,
	}
	vm.Names = Names{
		Length:  vm.Atoms.Intern("length"),
		Message: vm.Atoms.Intern("message"),
		Name:    vm.Atoms.Intern("name"),
	}
	vm.NativeList = defaultNatives()
	for _, n := range vm.NativeList {
		o := NewObj(&fnProto, KindNative)
		o.NativeName = n.Name
		vm.Heap.Alloc(o)
	}
	vm.SnapshotBase = BaseOf(vm)
}

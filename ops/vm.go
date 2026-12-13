package ops

import (
	"fmt"
	"math/big"
)

// VM holds the state the operations act on.
type VM struct {
	// Heap holds every object and BigInt.
	Heap *Heap
	// Atoms is the table of interned names and string contents.
	Atoms *Strings
	// Names caches the atoms of keys the operations consult by name.
	Names Names
	// Realm holds the ids of the built-in prototypes.
	Realm Realm
	// Hooks is how the operations reach behavior that lives outside this
	// package.
	Hooks VMHooks

	// CharStrs caches the single-character ASCII strings.
	CharStrs [ASCIICacheLen]StrID

	// FuelUsed counts the work charged by operations.
	FuelUsed uint64

	// ArraysWalked holds while arrays iterate natively, i.e. no program code
	// replaced Array.prototype[Symbol.iterator] or %IteratorPrototype%.next.
	ArraysWalked bool
	// ConvertOK allows conversions that may run program code to restart.
	ConvertOK bool
	// OpAccess makes a setter hit record its setter in SetterHit instead of calling it.
	OpAccess bool
	// SetterHit is the setter an OpAccess write met instead of calling it.
	SetterHit *Value
	// ReadFault records the first key whose setter could not be called.
	ReadFault *Atom

	// HasOpened is set when OpenedNextID and OpenedNextFn hold the next method
	// of the iterator most recently opened by GetIterator, kept so its record
	// does not read it twice.
	HasOpened bool
	// OpenedNextID is the iterator whose next method OpenedNextFn holds.
	OpenedNextID ID
	// OpenedNextFn is the next method read when OpenedNextID was opened.
	OpenedNextFn Value
}

// NewVM returns a VM with an empty heap and its built-in prototypes allocated.
func NewVM() *VM {
	// Intern the atoms first, then build the VM and cache the single-character
	// strings.
	atoms := NewStrings()
	vm := &VM{
		Heap:         NewHeap(),
		Atoms:        atoms,
		Names:        newNames(atoms),
		ArraysWalked: true,
		ConvertOK:    true,
	}
	for c := range vm.CharStrs {
		vm.CharStrs[c] = atoms.AtomStr(atoms.Intern(string(rune(c))))
	}

	// Everything inherits from Object.prototype: allocate it, then the function, array, string, number and boolean prototypes.
	r := &vm.Realm
	r.ObjectProto = vm.Heap.Alloc(&Obj{})
	proto := func() ID { return vm.Heap.Alloc(&Obj{Proto: r.ObjectProto}) }
	r.FunctionProto = proto()
	r.ArrayProto = vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: r.ObjectProto})
	r.StringProto = proto()
	r.NumberProto = proto()
	r.BooleanProto = proto()

	// Allocate the symbol, BigInt, error, promise, collection, iterator and
	// generator prototypes.
	r.SymbolProto = proto()
	r.BigIntProto = proto()
	r.ErrorProto = proto()
	r.PromiseProto = proto()
	r.MapProto = proto()
	r.SetProto = proto()
	r.IterProto = proto()
	r.GeneratorProto = vm.Heap.Alloc(&Obj{Proto: r.IterProto})

	// Allocate the remaining prototypes and give Error.prototype its default name
	// and message.
	r.AsyncGeneratorProto = proto()
	r.AsyncFromSyncProto = proto()
	r.URLProto = proto()
	vm.DefineHidden(r.ErrorProto, vm.Names.Name, vm.atomVal(atoms.Intern("Error")))
	vm.DefineHidden(r.ErrorProto, vm.Names.Message, vm.atomVal(atoms.Intern("")))
	return vm
}

// NewOrdinary allocates an empty ordinary object.
func (vm *VM) NewOrdinary() ID {
	return vm.Heap.Alloc(&Obj{Proto: vm.Realm.ObjectProto})
}

// NewArray allocates an array holding items.
func (vm *VM) NewArray(items []Value) ID {
	for _, v := range items {
		vm.Heap.MarkContained(v)
	}
	return vm.Heap.Alloc(&Obj{Kind: KindArray, Proto: vm.Realm.ArrayProto, Items: items})
}

// NewString stores s as a new string value without interning it.
func (vm *VM) NewString(s string) Value { return StrVal(vm.Atoms.AllocStr(s)) }

// NewBigInt returns the BigInt n; equal values share one id.
func (vm *VM) NewBigInt(n *big.Int) Value {
	// BigInts are interned by their decimal text, so equal values share one heap
	// entry.
	text := n.String()
	if id, ok := vm.Heap.bigByText[text]; ok {
		return BigVal(id)
	}
	id := vm.Heap.Alloc(&Obj{Kind: KindBigInt})
	vm.Heap.BigInts[id] = new(big.Int).Set(n)
	vm.Heap.bigByText[text] = id
	return BigVal(id)
}

// NewNative allocates a Go function with the given name and length.
func (vm *VM) NewNative(name string, length int, fn NativeFn) ID {
	return vm.Heap.Alloc(&Obj{
		Kind:     KindNative,
		Proto:    vm.Realm.FunctionProto,
		FuncName: vm.Atoms.Intern(name),
		FuncLen:  length,
		Native:   fn,
	})
}

// NewPromise allocates a pending promise.
func (vm *VM) NewPromise() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindPromise, Proto: vm.Realm.PromiseProto})
}

// NewMap allocates an empty Map.
func (vm *VM) NewMap() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindMap, Proto: vm.Realm.MapProto, MapData: NewMapData()})
}

// NewSet allocates an empty Set.
func (vm *VM) NewSet() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindSet, Proto: vm.Realm.SetProto, MapData: NewMapData()})
}

// NewGenerator allocates a suspended generator; resuming it goes through
// [VMHooks.ResumeGenerator].
func (vm *VM) NewGenerator() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindGenerator, Proto: vm.Realm.GeneratorProto})
}

// NewAsyncGenerator allocates a suspended async generator.
func (vm *VM) NewAsyncGenerator() ID {
	return vm.Heap.Alloc(&Obj{Kind: KindAsyncGenerator, Proto: vm.Realm.AsyncGeneratorProto})
}

// NewNamespace allocates the root of a host namespace path named root.
func (vm *VM) NewNamespace(root string) ID {
	return vm.Heap.Alloc(&Obj{Kind: KindNamespace, NsRoot: vm.Atoms.Intern(root)})
}

// NewHostItems allocates an object whose missing keys are read, written and
// deleted through the host functions get, set and del.
func (vm *VM) NewHostItems(get, set, del Value) ID {
	return vm.Heap.Alloc(&Obj{
		Kind:      KindHostItems,
		Proto:     vm.Realm.ObjectProto,
		HostHooks: [3]Value{get, set, del},
	})
}

// Fuel charges n units of work.
func (vm *VM) Fuel(n int) { vm.FuelUsed += uint64(n) }

// atomVal returns atom a's string as a value.
func (vm *VM) atomVal(a Atom) Value { return StrVal(vm.Atoms.AtomStr(a)) }

// charStr returns the one-unit string holding code unit cu.
func (vm *VM) charStr(cu uint16) Value {
	if cu < ASCIICacheLen {
		return StrVal(vm.CharStrs[cu])
	}
	return vm.NewString(EncodeUTF16Unit(cu))
}

// iterResult builds an iterator result object { value, done }.
func (vm *VM) iterResult(val Value, done bool) Value {
	id := vm.NewOrdinary()
	vm.Define(id, vm.Names.Value, val)
	vm.Define(id, vm.Names.Done, BoolVal(done))
	return ObjVal(id)
}

// strictEq implements ===.
func (vm *VM) strictEq(a, b Value) bool {
	if a.Tag == TagUninit {
		a = UndefVal()
	}
	if b.Tag == TagUninit {
		b = UndefVal()
	}
	if a.Tag != b.Tag {
		return false
	}
	switch a.Tag {
	case TagUndef, TagNull:
		return true
	case TagBool:
		return a.Bool == b.Bool
	case TagNum:
		return a.Num == b.Num
	case TagStr:
		return a.Str == b.Str || vm.Atoms.Get(a.Str) == vm.Atoms.Get(b.Str)
	case TagSym:
		return a.Sym == b.Sym
	case TagBig:
		return a.ID == b.ID || vm.Heap.BigInts[a.ID].Cmp(vm.Heap.BigInts[b.ID]) == 0
	default:
		return a.ID == b.ID
	}
}

// call invokes fn with this and args.
func (vm *VM) call(fn, this Value, args []Value) (Value, error) {
	if fn.Tag != TagObj {
		return Value{}, vm.typeError(fmt.Sprintf("%s is not a function.", vm.DescribeData(fn)))
	}
	o := vm.Heap.Get(fn.ID)
	switch o.Kind {
	case KindNative:
		return o.Native(vm, this, args)
	case KindBound:
		all := append(append([]Value(nil), o.BoundArgs...), args...)
		return vm.call(o.BoundFn, o.BoundThis, all)
	case KindClosure:
		if vm.Hooks.CallClosure != nil {
			return vm.Hooks.CallClosure(vm, fn, this, args)
		}
		return UndefVal(), nil
	default:
		return Value{}, vm.typeError(fmt.Sprintf("%s is not a function.", vm.DescribeData(fn)))
	}
}

// callCounted invokes fn as a program call would, charging one unit of fuel.
func (vm *VM) callCounted(fn, this Value, args []Value) (Value, error) {
	vm.Fuel(1)
	return vm.call(fn, this, args)
}

// callsClosure reports whether calling fn runs a program closure.
func (vm *VM) callsClosure(fn Value) bool {
	for fn.Tag == TagObj {
		o := vm.Heap.Get(fn.ID)
		switch o.Kind {
		case KindClosure:
			return true
		case KindBound:
			fn = o.BoundFn
		default:
			return false
		}
	}
	return false
}

// newError raises an error of kind with msg, as an Error object.
func (vm *VM) newError(kind ErrorKind, msg string) *ThrownError {
	id := vm.Heap.Alloc(&Obj{Kind: KindError, Proto: vm.Realm.ErrorProto})
	vm.DefineHidden(id, vm.Names.Name, vm.atomVal(vm.Atoms.Intern(kind.name())))
	vm.DefineHidden(id, vm.Names.Message, vm.NewString(msg))
	return &ThrownError{Val: ObjVal(id), Kind: kind, Msg: msg}
}

func (vm *VM) typeError(msg string) *ThrownError { return vm.newError(DiagTypeError, msg) }

func (vm *VM) rangeError(msg string) *ThrownError { return vm.newError(DiagRangeError, msg) }

func (vm *VM) invalidData(msg string) *ThrownError {
	return vm.newError(DiagInvalidDataValue, msg)
}

// atSite attributes err to site, when it is an error the operations raised.
func (vm *VM) atSite(err error, site Site) error {
	if te, ok := err.(*ThrownError); ok {
		te.Site = site
	}
	return err
}

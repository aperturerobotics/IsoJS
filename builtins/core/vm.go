package core

import (
	"math"
)

// VM holds the runtime state required by built-in setup and operations.
type VM struct {
	Atoms         Strings
	Heap          Heap
	Realm         Realm
	Names         Names
	GlobalMap     map[Atom]Value
	CharStrs      []StrID
	Stack         []Value
	Handlers      []Handler
	RestrictedHit bool
	Fatal         error

	// Metering hooks for budget_point.
	HeapMeter   func(delta int)
	ReplayMeter func(delta int)
	TimeChecker func() error

	// Optional override hooks for VM operations.
	OnDensify        func(vm *VM, id ID) error
	OnGetCalling     func(vm *VM, id ID, key Atom) (Value, error)
	OnSetupAsyncIter func(vm *VM)
	OnMakingBuiltins func(vm *VM, fn func(*VM))
	OnSymbolAccessor func(vm *VM, this ID, key Atom) bool
	OnStringOf       func(vm *VM, v Value) (StrID, error)
	OnNumberOf       func(vm *VM, v Value) (float64, error)
	Hooks            ModuleHooks
}

// Alloc allocates an object on the VM heap and returns its ID.
func (vm *VM) Alloc(o Obj) ID {
	return vm.Heap.Alloc(o)
}

// NewObject allocates a plain object inheriting from Object.prototype.
func (vm *VM) NewObject() ID {
	proto := vm.Realm.ObjectProto
	return vm.Alloc(NewObj(&proto, ObjOrdinary))
}

// DefineHidden inserts a non-enumerable, writable, configurable property.
func (vm *VM) DefineHidden(target ID, key Atom, v Value) {
	vm.Heap.MarkContained(v)
	vm.Heap.Get(target).Props.Insert(key, v, HiddenFlags)
}

// GetObj walks the prototype chain to read a data property without invoking getters.
func (vm *VM) GetObj(id ID, key Atom) Value {
	cur := &id
	for cur != nil {
		obj := vm.Heap.Get(*cur)
		if v, ok := obj.Props.Get(key); ok {
			return v
		}
		cur = obj.Proto
	}
	return UndefValue()
}

// GetCalling reads a property from an object, delegating to OnGetCalling if set.
func (vm *VM) GetCalling(id ID, key Atom) (Value, error) {
	if vm.OnGetCalling != nil {
		return vm.OnGetCalling(vm, id, key)
	}
	return vm.GetObj(id, key), nil
}

// Text returns the text for a StrID.
func (vm *VM) Text(s StrID) string {
	return vm.Atoms.StrText(s)
}

// Densify ensures an array's backing storage is dense before iteration.
func (vm *VM) Densify(id ID) error {
	if vm.OnDensify != nil {
		return vm.OnDensify(vm, id)
	}
	return nil
}

// MakingBuiltins runs fn in built-in construction mode.
func (vm *VM) MakingBuiltins(fn func(*VM)) {
	if vm.OnMakingBuiltins != nil {
		vm.OnMakingBuiltins(vm, fn)
		return
	}
	fn(vm)
}

// CheckTime checks whether the execution time budget has been exceeded.
func (vm *VM) CheckTime() error {
	if vm.TimeChecker != nil {
		return vm.TimeChecker()
	}
	return nil
}

// HeapPoint reports a heap metering checkpoint.
func (vm *VM) HeapPoint(delta int) {
	if vm.HeapMeter != nil {
		vm.HeapMeter(delta)
	}
}

// SetupAsyncIteration runs async-iteration setup hooks.
func (vm *VM) SetupAsyncIteration() {
	if vm.OnSetupAsyncIter != nil {
		vm.OnSetupAsyncIter(vm)
	}
}

// SymbolAccessor reports whether (this, key) targets Symbol.prototype.description.
func (vm *VM) SymbolAccessor(this ID, key Atom) bool {
	if vm.OnSymbolAccessor != nil {
		return vm.OnSymbolAccessor(vm, this, key)
	}
	if key != vm.Names.Description {
		return false
	}
	cur := &this
	for cur != nil {
		if *cur == vm.Realm.SymbolProto {
			return true
		}
		cur = vm.Heap.Get(*cur).Proto
	}
	return false
}

// TypeOf returns the JS typeof string for v.
func (vm *VM) TypeOf(v Value) string {
	switch v.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "object"
	case KindBool:
		return "boolean"
	case KindNum:
		return "number"
	case KindStr:
		return "string"
	case KindSymbol:
		return "symbol"
	case KindBigInt:
		return "bigint"
	case KindObj:
		if vm.Heap.Get(v.ObjID).IsCallable() {
			return "function"
		}
		return "object"
	default:
		return "undefined"
	}
}

// StringOf converts a primitive value to an interned StrID.
func (vm *VM) StringOf(v Value) (StrID, error) {
	if vm.OnStringOf != nil {
		return vm.OnStringOf(vm, v)
	}
	switch v.Kind {
	case KindUndef, KindUninit:
		return vm.Atoms.InternStr("undefined"), nil
	case KindNull:
		return vm.Atoms.InternStr("null"), nil
	case KindBool:
		if v.Bool {
			return vm.Atoms.InternStr("true"), nil
		}
		return vm.Atoms.InternStr("false"), nil
	case KindNum:
		return vm.Atoms.InternStr(formatJSNumber(v.Num)), nil
	case KindStr:
		return v.Str, nil
	case KindBigInt:
		return vm.Atoms.InternStr(v.BigInt), nil
	case KindSymbol:
		return 0, &ThrownError{Value: vm.TypeError("Cannot convert a Symbol value to a string")}
	default:
		return vm.Atoms.InternStr("[object Object]"), nil
	}
}

// NumberOf converts a primitive value to a float64 following JS ToNumber rules.
func (vm *VM) NumberOf(v Value) (float64, error) {
	if vm.OnNumberOf != nil {
		return vm.OnNumberOf(vm, v)
	}
	switch v.Kind {
	case KindUndef, KindUninit:
		return math.NaN(), nil
	case KindNull:
		return 0, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindNum:
		return v.Num, nil
	case KindStr:
		return StrToNum(vm.Text(v.Str)), nil
	case KindSymbol:
		return 0, &ThrownError{Value: vm.TypeError("Cannot convert a Symbol value to a number")}
	case KindBigInt:
		return 0, &ThrownError{Value: vm.TypeError("Cannot convert a BigInt value to a number")}
	default:
		return math.NaN(), nil
	}
}

// TypeError allocates a TypeError object with the given message.
func (vm *VM) TypeError(msg string) Value {
	return vm.newError(vm.Realm.TypeErrorProto, "TypeError", msg)
}

// RangeError allocates a RangeError object with the given message.
func (vm *VM) RangeError(msg string) Value {
	return vm.newError(vm.Realm.RangeErrorProto, "RangeError", msg)
}

func (vm *VM) newError(proto ID, name, msg string) Value {
	var p *ID
	if vm.Heap.Len() > int(proto) {
		p = &proto
	}
	id := vm.Alloc(NewObj(p, ObjError))
	obj := vm.Heap.Get(id)
	obj.Props.Insert(vm.Names.Name, StrValue(vm.Atoms.InternStr(name)), HiddenFlags)
	obj.Props.Insert(vm.Names.Message, StrValue(vm.Atoms.InternStr(msg)), HiddenFlags)
	return ObjValue(id)
}

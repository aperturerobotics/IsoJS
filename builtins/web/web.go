package web

import (
	"fmt"
)

// Setup installs the URL, URLSearchParams, and Headers constructors and prototypes on vm.
func Setup(vm *VM) {
	if vm.WebSetupDone {
		return
	}
	vm.WebSetupDone = true

	// Register URL constructor, static helpers, and prototype methods.
	op := vm.Std.ObjectProto
	up := vm.Plain(op)
	vm.Std.UrlProto = up
	urlCtorID := vm.DefineCtor("URL", urlCtor, up, Undef())
	vm.Methods(urlCtorID, []struct {
		Name string
		Fn   NativeFunc
	}{
		{"canParse", urlCanParse},
		{"parse", urlParse},
	})
	installURLAccessors(vm, up)
	vm.Methods(up, []struct {
		Name string
		Fn   NativeFunc
	}{
		{"toString", urlToString},
		{"toJSON", urlToString},
	})

	// Register URLSearchParams constructor, methods, and Symbol.iterator alias.
	pp := vm.Plain(op)
	vm.Std.ParamsProto = pp
	vm.DefineCtor("URLSearchParams", paramsCtor, pp, Undef())
	vm.DefineAccessor(pp, vm.Intern("size"), func(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		id, err := thisParams(vm, this, "size")
		if err != nil {
			return Undef(), err
		}
		return NumVal(float64(ParamsSize(vm, id))), nil
	}, nil)
	vm.Methods(pp, []struct {
		Name string
		Fn   NativeFunc
	}{
		{"append", paramsAppend},
		{"delete", paramsDelete},
		{"get", paramsGet},
		{"getAll", paramsGetAll},
		{"has", paramsHas},
		{"set", paramsSet},
		{"sort", paramsSort},
		{"keys", paramsKeys},
		{"values", paramsValues},
		{"entries", paramsEntries},
		{"toString", paramsToString},
		{"forEach", paramsForEach},
	})
	vm.DefineHidden(pp, SymIterator, vm.GetObj(pp, vm.Intern("entries")))

	// Register Headers constructor, methods, and Symbol.iterator alias.
	hp := vm.Plain(op)
	vm.Std.HeadersProto = hp
	vm.DefineCtor("Headers", headersCtor, hp, Undef())
	vm.Methods(hp, []struct {
		Name string
		Fn   NativeFunc
	}{
		{"append", headersAppend},
		{"delete", headersDelete},
		{"get", headersGet},
		{"getSetCookie", headersGetSetCookie},
		{"has", headersHas},
		{"set", headersSet},
		{"keys", headersKeys},
		{"values", headersValues},
		{"entries", headersEntries},
		{"forEach", headersForEach},
	})
	vm.DefineHidden(hp, SymIterator, vm.GetObj(hp, vm.Intern("entries")))
}

func arg(args []Value, idx int) Value {
	if idx < len(args) {
		return args[idx]
	}
	return Undef()
}

func requiresNew(vm *VM, this Value, name string) error {
	if this.Kind == ValUninit {
		return nil
	}
	return vm.TypeError(fmt.Sprintf("Constructor %s requires 'new'.", name))
}

func requiresArgs(vm *VM, args []Value, what, name string, count int) error {
	if len(args) >= count {
		return nil
	}
	suffix := "s"
	if count == 1 {
		suffix = ""
	}
	return vm.TypeError(fmt.Sprintf("%s.%s requires %d argument%s.", what, name, count, suffix))
}

func incompatible(vm *VM, method string, this Value) error {
	return vm.TypeError(fmt.Sprintf("%s called on incompatible receiver %s.", method, vm.DescribeValue(this)))
}

func requireCallback(vm *VM, v Value, label string) (Value, error) {
	if id, ok := v.AsObj(); ok {
		if o := vm.Obj(id); o != nil && o.Kind == KindFunc && o.Fn != nil {
			return v, nil
		}
	}
	return Undef(), vm.TypeError(fmt.Sprintf("%s callback must be a function.", label))
}

func strArg(vm *VM, args []Value, idx int) (string, error) {
	return vm.StringOf(arg(args, idx))
}

// usvText converts v to a USVString, replacing lone surrogates with U+FFFD.
func usvText(vm *VM, v Value) (string, error) {
	s, err := vm.StringOf(v)
	if err != nil {
		return "", err
	}
	return sanitizeUSV(s), nil
}

func usvArg(vm *VM, args []Value, idx int) (string, error) {
	return usvText(vm, arg(args, idx))
}

// usvPair normalizes name and value as USVStrings for URLSearchParams, or preserves raw text for Headers.
func usvPair(headers bool, name, value string) Pair {
	if headers {
		return Pair{Name: name, Value: value}
	}
	return Pair{Name: sanitizeUSV(name), Value: sanitizeUSV(value)}
}

func isRuntimeReference(vm *VM, v Value) bool {
	id, ok := v.AsObj()
	if !ok {
		return false
	}
	o := vm.Obj(id)
	if o == nil {
		return false
	}
	return o.Kind != KindOrdinary && o.Kind != KindArray && o.Kind != KindError
}

func isIterable(vm *VM, v Value) bool {
	if v.Kind == ValStr {
		return true
	}
	id, ok := v.AsObj()
	if !ok {
		return false
	}
	o := vm.Obj(id)
	if o == nil {
		return false
	}
	switch o.Kind {
	case KindArray, KindMap, KindSet:
		return true
	}
	return vm.hasPropGetter(id, SymIterator) || !vm.GetObj(id, SymIterator).IsNullish()
}

func pairsLabel(headers bool) string {
	if headers {
		return "new Headers(...)"
	}
	return "new URLSearchParams(...)"
}

// collectIterable drains an iterable value (Array, Map, Set, or custom Symbol.iterator) into a slice.
func collectIterable(vm *VM, v Value) ([]Value, error) {
	if v.Kind == ValStr {
		// Strings yield each rune as a single-character string.
		var out []Value
		for _, r := range v.Str {
			out = append(out, StrVal(string(r)))
		}
		return out, nil
	}
	id, ok := v.AsObj()
	if !ok {
		return nil, vm.TypeError("Value is not iterable.")
	}
	o := vm.Obj(id)
	if o == nil {
		return nil, vm.TypeError("Value is not iterable.")
	}

	// Fast paths for built-in collections when no custom Symbol.iterator overrides them.
	if o.Kind == KindArray && !vm.HasOwnProp(id, SymIterator) {
		out := make([]Value, len(o.Items))
		for i, item := range o.Items {
			if item.Kind == ValUninit {
				out[i] = Undef()
			} else {
				out[i] = item
			}
		}
		return out, nil
	}
	if o.Kind == KindMap && !vm.HasOwnProp(id, SymIterator) {
		out := make([]Value, 0, len(o.Map.Entries))
		for _, e := range o.Map.Entries {
			out = append(out, vm.NewArray([]Value{e.Key, e.Value}))
		}
		return out, nil
	}
	if o.Kind == KindSet && !vm.HasOwnProp(id, SymIterator) {
		out := make([]Value, 0, len(o.Map.Entries))
		for _, e := range o.Map.Entries {
			out = append(out, e.Key)
		}
		return out, nil
	}

	// Generic Symbol.iterator protocol.
	iterMethod, err := vm.GetProp(id, SymIterator)
	if err != nil {
		return nil, err
	}
	iterVal, err := vm.Call(iterMethod, v)
	if err != nil {
		return nil, err
	}
	var out []Value
	for {
		step, err := vm.CallMethod(iterVal, "next")
		if err != nil {
			return nil, err
		}
		stepID, ok := step.AsObj()
		if !ok {
			return nil, vm.TypeError("Iterator result is not an object.")
		}
		doneVal, err := vm.GetProp(stepID, vm.Intern("done"))
		if err != nil {
			return nil, err
		}
		if doneVal.IsTruthy() {
			break
		}
		val, err := vm.GetProp(stepID, vm.Intern("value"))
		if err != nil {
			return nil, err
		}
		out = append(out, val)
	}
	return out, nil
}

// readPairs reads [name, value] pairs from an iterable or an object's own enumerable properties.
func readPairs(vm *VM, init Value, headers bool) ([]Pair, error) {
	if isIterable(vm, init) {
		// Drain outer iterable and validate each inner pair has exactly two stringifiable elements.
		rows, err := collectIterable(vm, init)
		if err != nil {
			return nil, err
		}
		out := make([]Pair, 0, len(rows))
		for _, row := range rows {
			if !isIterable(vm, row) || row.Kind == ValStr {
				return nil, vm.TypeError(fmt.Sprintf("%s expects iterable [name, value] pairs.", pairsLabel(headers)))
			}
			parts, err := collectIterable(vm, row)
			if err != nil {
				return nil, err
			}
			if len(parts) != 2 {
				return nil, vm.TypeError(fmt.Sprintf("%s expects iterable [name, value] pairs.", pairsLabel(headers)))
			}
			name, err := vm.StringOf(parts[0])
			if err != nil {
				return nil, err
			}
			val, err := vm.StringOf(parts[1])
			if err != nil {
				return nil, err
			}
			out = append(out, usvPair(headers, name, val))
		}
		return out, nil
	}

	// Reject non-objects and exotic runtime references that are not iterable.
	if init.Kind != ValObj || isRuntimeReference(vm, init) {
		if headers {
			return nil, vm.TypeError("new Headers(...) expects a record of names to values, iterable [name, value] pairs, or Headers.")
		}
		if !isRuntimeReference(vm, init) {
			return nil, vm.TypeError("new URLSearchParams(...) expects a query string, data object, iterable pairs, or URLSearchParams.")
		}
		return nil, vm.TypeError("new URLSearchParams(...) expects a query string, data object, or synchronous iterable pairs.")
	}

	// Extract own enumerable properties from a plain record object.
	entries := vm.OwnEntries(init.Obj)
	out := make([]Pair, 0, len(entries))
	for _, e := range entries {
		name := vm.AtomText(e.Key)
		val, err := vm.StringOf(e.Val)
		if err != nil {
			return nil, err
		}
		out = append(out, usvPair(headers, name, val))
	}
	return out, nil
}

func pairsForEach(vm *VM, this Value, args []Value, pairs []Pair, label string) (Value, error) {
	fn, err := requireCallback(vm, arg(args, 0), label)
	if err != nil {
		return Undef(), err
	}
	thisArg := arg(args, 1)
	for _, p := range pairs {
		if _, err := vm.Call(fn, thisArg, StrVal(p.Value), StrVal(p.Name), this); err != nil {
			return Undef(), err
		}
	}
	return Undef(), nil
}

// exoticIter allocates a live iterator object over a URLSearchParams or Headers target.
func exoticIter(vm *VM, target ObjID, kind IterKind) Value {
	id := vm.Alloc(&Obj{
		Proto: vm.Std.IteratorProto,
		Kind:  KindIterator,
		Iter:  &IterData{Target: target, Pos: 0, Kind: kind},
	})
	nextFn := vm.NativeFn("next", iterNext, Undef())
	vm.DefineHidden(id, vm.Intern("next"), nextFn)
	return ObjVal(id)
}

func iterNext(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	id, ok := this.AsObj()
	if !ok {
		return Undef(), vm.TypeError("Iterator.prototype.next called on incompatible receiver.")
	}
	o := vm.Obj(id)
	if o == nil || o.Kind != KindIterator || o.Iter == nil {
		return Undef(), vm.TypeError("Iterator.prototype.next called on incompatible receiver.")
	}

	// Advance the live iterator by one step and wrap in an IteratorResult object.
	val, more := IterStep(vm, o.Iter.Target, o.Iter.Pos, o.Iter.Kind)
	res := vm.NewObject()
	if !more {
		vm.Define(res, vm.Intern("value"), Undef())
		vm.Define(res, vm.Intern("done"), BoolVal(true))
		return ObjVal(res), nil
	}
	o.Iter.Pos++
	vm.Define(res, vm.Intern("value"), val)
	vm.Define(res, vm.Intern("done"), BoolVal(false))
	return ObjVal(res), nil
}

// IterStep advances one step of a live iterator over URLSearchParams or Headers.
func IterStep(vm *VM, target ObjID, pos int, kind IterKind) (Value, bool) {
	o := vm.Obj(target)
	if o == nil || pos < 0 {
		return Undef(), false
	}
	var pair Pair
	switch o.Kind {
	case KindSearchParams:
		if o.Params == nil || pos >= len(o.Params.List) {
			return Undef(), false
		}
		pair = o.Params.List[pos]
	case KindHeaders:
		if o.Headers == nil {
			return Undef(), false
		}
		entries := HeaderEntries(o.Headers.List)
		if pos >= len(entries) {
			return Undef(), false
		}
		pair = entries[pos]
	default:
		return Undef(), false
	}

	// Project the pair according to the iterator kind.
	switch kind {
	case IterKeys:
		return StrVal(pair.Name), true
	case IterValues:
		return StrVal(pair.Value), true
	default:
		return vm.NewArray([]Value{StrVal(pair.Name), StrVal(pair.Value)}), true
	}
}

package run

import (
	"math"
	"strings"
)

// formatDepth is how deep FormatValue shows nested objects before abbreviating them.
const formatDepth = 2

// ---------------------------------------------------------------------------
// Strings of values
// ---------------------------------------------------------------------------

// QuietString converts v to a string without running program code: primitives as ToString does, arrays
// joined with commas, errors as Error.prototype.toString, functions as native source, other objects as
// "[object Object]".
func (vm *VM) QuietString(v Value) string {
	return vm.quietString(v, map[ID]bool{})
}

// quietString is QuietString with the arrays being joined, so cycles join as empty.
func (vm *VM) quietString(v Value, joining map[ID]bool) string {
	switch v.Kind {
	case ValUndef, ValUninit:
		return "undefined"
	case ValNull:
		return "null"
	case ValBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case ValNum:
		return NumberToString(v.Num)
	case ValStr:
		return vm.Text(v.Str)
	case ValSym:
		return "Symbol(" + vm.symbolDescription(v.Sym) + ")"
	}

	// Objects by kind.
	id := v.Obj
	o := vm.Heap[id]
	switch {
	case o.Kind == KindArray:
		if joining[id] {
			return ""
		}
		joining[id] = true
		defer delete(joining, id)
		parts := make([]string, len(o.ArrayItems))
		for i, item := range o.ArrayItems {
			if !item.IsNullish() && item.Kind != ValUninit {
				parts[i] = vm.quietString(item, joining)
			}
		}
		return strings.Join(parts, ",")
	case o.Kind == KindError:
		return vm.ErrorToString(id)
	case o.IsCallable():
		return "function " + vm.ownName(id) + "() { [native code] }"
	default:
		return "[object Object]"
	}
}

// symbolDescription is a symbol's description.
func (vm *VM) symbolDescription(a Atom) string {
	if a <= SymLast {
		return strings.TrimSuffix(strings.TrimPrefix(SymbolShown(a), "["), "]")
	}
	return vm.Atoms.Text(a)
}

// DescribeValue names v in a message: primitives as their string, functions as FormatValue shows them,
// other objects as "#<Name>" after their constructor.
func (vm *VM) DescribeValue(v Value) string {
	// Quote strings and print other primitives quietly; only objects fall through.
	switch v.Kind {
	case ValStr:
		return "\"" + vm.Text(v.Str) + "\""
	case ValObj:
	default:
		return vm.QuietString(v)
	}
	o := vm.Heap[v.Obj]
	if o.IsCallable() {
		return vm.FormatValue(v)
	}
	if o.Kind == KindArray {
		return vm.FormatValue(v)
	}
	name, ok := vm.InstanceClassName(v.Obj)
	if !ok || name == "" {
		name = "Object"
	}
	return "#<" + name + ">"
}

// FormatValue shows v as a console shows it: strings quoted, objects and arrays spelled out to a depth,
// functions and classes by name, errors by their stack, cycles as [Circular].
func (vm *VM) FormatValue(v Value) string {
	return vm.formatValue(v, 0, map[ID]bool{})
}

// formatValue is FormatValue at nesting depth with the objects being shown in seen.
func (vm *VM) formatValue(v Value, depth int, seen map[ID]bool) string {
	// Format primitives directly; only objects fall through to the kind cases.
	switch v.Kind {
	case ValStr:
		return "'" + strings.ReplaceAll(vm.Text(v.Str), "'", "\\'") + "'"
	case ValNum:
		if v.Num == 0 && math.Signbit(v.Num) {
			return "-0"
		}
		return NumberToString(v.Num)
	case ValObj:
	default:
		return vm.QuietString(v)
	}

	// Objects by kind.
	id := v.Obj
	o := vm.Heap[id]
	if seen[id] {
		return "[Circular]"
	}
	switch o.Kind {
	case KindError:
		stack := vm.Peek(id, vm.Names.Stack)
		if stack.Kind == ValStr && vm.Text(stack.Str) != "" {
			return vm.Text(stack.Str)
		}
		return vm.ErrorToString(id)
	case KindClosure, KindNative:
		if vm.ClassOf(v) != ClassNone {
			return vm.ClassShown(id)
		}
		name := vm.ownName(id)
		if name == "" {
			return "[Function (anonymous)]"
		}
		return "[Function: " + name + "]"
	case KindPromise:
		return "Promise { <" + promiseStateText(o.Promise) + "> }"
	}
	if depth > formatDepth {
		if o.Kind == KindArray {
			return "[Array]"
		}
		return "[Object]"
	}
	seen[id] = true
	defer delete(seen, id)

	// Arrays show their items; other objects their enumerable string-keyed properties.
	var parts []string
	if o.Kind == KindArray {
		for _, item := range o.ArrayItems {
			if item.Kind == ValUninit {
				parts = append(parts, "<1 empty item>")
				continue
			}
			parts = append(parts, vm.formatValue(item, depth+1, seen))
		}
	}
	for _, p := range o.Props.Items {
		if p.Flags&PropHidden != 0 || p.Key <= SymLast {
			continue
		}
		shown := "[Getter/Setter]"
		if p.Flags&PropAccessor == 0 {
			shown = vm.formatValue(p.Val, depth+1, seen)
		}
		parts = append(parts, vm.formatKey(p.Key)+": "+shown)
	}
	if o.Kind == KindArray {
		if len(parts) == 0 {
			return "[]"
		}
		return "[ " + strings.Join(parts, ", ") + " ]"
	}
	prefix := ""
	if name, ok := vm.InstanceClassName(id); ok && name != "" && name != "Object" {
		prefix = name + " "
	}
	if len(parts) == 0 {
		return prefix + "{}"
	}
	return prefix + "{ " + strings.Join(parts, ", ") + " }"
}

// formatKey shows a property key: identifiers bare, other keys quoted.
func (vm *VM) formatKey(key Atom) string {
	text := vm.Atoms.Text(key)
	if isIdentifier(text) {
		return text
	}
	return "'" + text + "'"
}

// isIdentifier reports whether text is an ASCII identifier.
func isIdentifier(text string) bool {
	if text == "" {
		return false
	}
	for i, c := range text {
		letter := c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// promiseStateText names a promise's state as a console shows it.
func promiseStateText(p *PromiseData) string {
	if p == nil {
		return "pending"
	}
	switch p.State {
	case PromiseFulfilled:
		return "fulfilled"
	case PromiseRejected:
		return "rejected"
	default:
		return "pending"
	}
}

// HoldsRuntimeReference reports whether v is or holds something that only means anything inside the run:
// promises, generators, iterators, and accessors.
func (vm *VM) HoldsRuntimeReference(v Value) bool {
	return vm.holdsRuntimeReference(v, map[ID]bool{})
}

// holdsRuntimeReference is HoldsRuntimeReference with the objects already visited.
func (vm *VM) holdsRuntimeReference(v Value, seen map[ID]bool) bool {
	// Stop at non-objects and objects already visited, and flag runtime-only
	// kinds.
	id, ok := v.AsObj()
	if !ok || int(id) >= len(vm.Heap) || seen[id] {
		return false
	}
	seen[id] = true
	o := vm.Heap[id]
	switch o.Kind {
	case KindPromise, KindGenerator, KindArrayIter, KindMapIter, KindStrIter, KindListIter,
		KindIterHelper, KindExoticIter, KindAccessorPair:
		return true
	}

	// Look through what it holds.
	for _, item := range o.ArrayItems {
		if vm.holdsRuntimeReference(item, seen) {
			return true
		}
	}
	for _, p := range o.Props.Items {
		if p.Flags&PropAccessor != 0 || vm.holdsRuntimeReference(p.Val, seen) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Data conversion
// ---------------------------------------------------------------------------

// ToData converts a run's value to host data: undefined and null become null, arrays and plain objects
// convert deeply, errors become their string. Symbols, functions, and cycles cannot convert.
func (vm *VM) ToData(v Value) (Data, error) {
	return vm.toData(v, map[ID]bool{})
}

// toData is ToData with the objects being converted.
func (vm *VM) toData(v Value, seen map[ID]bool) (Data, error) {
	// Convert primitives directly; only objects fall through.
	switch v.Kind {
	case ValUndef, ValNull, ValUninit:
		return NullData(), nil
	case ValBool:
		return BoolData(v.Bool), nil
	case ValNum:
		return NumberData(v.Num), nil
	case ValStr:
		return StringData(HostString(vm.Text(v.Str))), nil
	case ValSym:
		return Data{}, ThrowValue(vm.TypeError("Cannot convert a Symbol value to data"))
	}

	// Objects by kind, refusing cycles.
	id := v.Obj
	o := vm.Heap[id]
	if o.IsCallable() {
		return Data{}, ThrowValue(vm.TypeError("Cannot convert a function to data"))
	}
	if o.Kind == KindError {
		return StringData(HostString(vm.ErrorToString(id))), nil
	}
	if seen[id] {
		return Data{}, ThrowValue(vm.TypeError("Converting circular structure to data"))
	}
	seen[id] = true
	defer delete(seen, id)

	// Convert arrays element by element.
	if o.Kind == KindArray {
		items := make([]Data, len(o.ArrayItems))
		for i, item := range o.ArrayItems {
			d, err := vm.toData(item, seen)
			if err != nil {
				return Data{}, err
			}
			items[i] = d
		}
		return ArrayData(items), nil
	}

	// Convert plain objects from their visible string-keyed properties.
	var fields []DataField
	for _, p := range o.Props.Items {
		if p.Flags&(PropHidden|PropAccessor) != 0 || p.Key <= SymLast {
			continue
		}
		d, err := vm.toData(p.Val, seen)
		if err != nil {
			return Data{}, err
		}
		fields = append(fields, DataField{Key: HostString(vm.Atoms.Text(p.Key)), Value: d})
	}
	return ObjectData(fields), nil
}

// FromData makes a run's value from host data.
func (vm *VM) FromData(d Data) Value {
	switch d.Kind {
	case DataBool:
		return BoolValue(d.Bool)
	case DataNumber:
		return NumValue(d.Number)
	case DataString:
		return vm.StrVal(d.Str.ToRunText())
	case DataArray:
		items := make([]Value, len(d.Items))
		for i, item := range d.Items {
			items[i] = vm.FromData(item)
		}
		proto := vm.Realm.ArrayProto
		return ObjValue(vm.Alloc(&Obj{Proto: &proto, Kind: KindArray, ArrayItems: items}))
	case DataObject:
		proto := vm.Realm.ObjectProto
		id := vm.Alloc(&Obj{Proto: &proto, Kind: KindOrdinary})
		for _, f := range d.Fields {
			vm.DefineFlags(id, vm.Atoms.Intern(f.Key.ToRunText()), vm.FromData(f.Value), 0)
		}
		return ObjValue(id)
	default:
		return NullValue()
	}
}

// ---------------------------------------------------------------------------
// Promises
// ---------------------------------------------------------------------------

// SettlePromise settles a pending promise as s says. A rejection nothing handles is recorded as unhandled;
// an interrupted settlement rejects with an interruption error.
func (vm *VM) SettlePromise(id ID, s Settlement) {
	// Ignore ids outside the heap and promises that are already settled.
	if int(id) >= len(vm.Heap) {
		return
	}
	p := vm.Heap[id].Promise
	if p == nil || p.State != PromisePending {
		return
	}
	switch s.Kind {
	case SettleFulfilled:
		p.State = PromiseFulfilled
		p.Value = s.Value
	case SettleRejected, SettleInterrupted:
		reason := s.Value
		if s.Kind == SettleInterrupted {
			reason = vm.errorWith(vm.Realm.ErrorProto, ErrInterrupted.Error())
		}
		p.State = PromiseRejected
		p.Value = reason
		if !p.Handled && vm.Host != nil {
			vm.Host.Unhandled = append(vm.Host.Unhandled, Unhandled{Promise: id, Reason: reason})
		}
	}
	vm.markContained(p.Value)
}

// ---------------------------------------------------------------------------
// Globals and programs
// ---------------------------------------------------------------------------

// HasHostGlobal reports whether the host provides a global named name.
func (vm *VM) HasHostGlobal(name string) bool {
	if vm.Host == nil {
		return false
	}
	_, ok := vm.Host.Globals[name]
	return ok
}

// DefineHostGlobalByName binds the host's global name, when it has one.
func (vm *VM) DefineHostGlobalByName(name string) {
	if vm.Host == nil {
		return
	}
	if v, ok := vm.Host.Globals[name]; ok {
		vm.GlobalMap[vm.Atoms.Intern(name)] = v
	}
}

// InstallHostGlobals binds every host global among the names a program uses.
func (vm *VM) InstallHostGlobals(names []Atom) {
	for _, a := range names {
		vm.DefineHostGlobalByName(vm.Atoms.Text(a))
	}
}

// Load installs a program's function bodies and entry.
func (vm *VM) Load(prog *Program) {
	vm.Protos = prog.Protos
	vm.Entry = prog.Entry
}

// AppendProgramAfterBoot appends a program compiled against its own atom table after the boot image's
// function bodies, moving its names into the VM's table. It returns the program's entry body and the number
// of globals bound before it.
func (vm *VM) AppendProgramAfterBoot(program *Program, programAtoms *Strings) (int, int) {
	// Remember how many globals are bound before the program's.
	globalBase := len(vm.GlobalMap)

	// The boot image's global values come first.
	if vm.Host != nil && vm.Host.Boot != nil {
		boot := vm.Host.Boot
		for i, a := range boot.GlobalNames {
			if i < len(boot.Globals) {
				if _, ok := vm.GlobalMap[a]; !ok {
					vm.GlobalMap[a] = boot.Globals[i]
				}
			}
		}
	}

	// Program bodies follow the boot bodies with names re-interned.
	base := len(vm.Protos)
	for _, p := range program.Protos {
		c := *p
		if programAtoms != nil && c.Name > SymLast {
			c.Name = vm.Atoms.Intern(programAtoms.AtomText(c.Name))
		}
		vm.Protos = append(vm.Protos, &c)
	}
	vm.Entry = base + program.Entry
	return vm.Entry, globalBase
}

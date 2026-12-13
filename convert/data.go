// Package convert implements host-boundary Data conversion, JSON.stringify,
// JSON.parse, and console value formatting.
package convert

import (
	"fmt"
	"slices"
	"strconv"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

// DefaultValueDepth is the default maximum nesting depth for host-boundary
// conversions and the fast JSON.stringify path.
const DefaultValueDepth = 32

// MaxValueDepthLimit is the upper bound for Limits.MaxValueDepth.
const MaxValueDepthLimit = 256

const (
	walkDepth       = 100
	maxConsoleDepth = 32
	maxJSONDepth    = 512
)

// ValueDepth returns the effective maximum value depth for vm.
func ValueDepth(vm *rt.VM) int {
	if vm.Limits.MaxValueDepth != nil {
		return *vm.Limits.MaxValueDepth
	}
	return DefaultValueDepth
}

// WalkDepth returns the nesting depth permitted by the general stringify walk.
func WalkDepth(vm *rt.VM) int {
	return max(ValueDepth(vm), walkDepth)
}

// KeyKind identifies how a property key is represented during serialization.
type KeyKind uint8

const (
	// KeyEmpty marks the empty key of the root value.
	KeyEmpty KeyKind = iota
	// KeyIndex marks an array index key.
	KeyIndex
	// KeyAtom marks a property atom key.
	KeyAtom
)

// Key represents the key a value is serialized under, materialized as a VM
// string only when a toJSON method or replacer needs it.
type Key struct {
	// Kind selects which of Index and Atom is meaningful.
	Kind KeyKind
	// Index is the array index when Kind is KeyIndex.
	Index int
	// Atom is the property name when Kind is KeyAtom.
	Atom pstr.Atom
}

func keyValue(vm *rt.VM, k Key) rt.Value {
	switch k.Kind {
	case KeyEmpty:
		return vm.StaticStr("")
	case KeyIndex:
		return vm.StringVal(strconv.FormatUint(uint64(k.Index), 10))
	case KeyAtom:
		return vm.AtomVal(k.Atom)
	default:
		return vm.StaticStr("")
	}
}

// FromDataBounded converts host Data into a fresh VM Value, returning a
// TypeError if nesting exceeds ValueDepth(vm).
func FromDataBounded(vm *rt.VM, d rt.Data) (rt.Value, *rt.Value) {
	return fromDataAt(vm, d, 0)
}

func fromDataAt(vm *rt.VM, d rt.Data, depth int) (rt.Value, *rt.Value) {
	// Enforce configured depth bound before descending into containers.
	limit := ValueDepth(vm)
	if depth > limit {
		err := vm.TypeError(fmt.Sprintf("Value exceeds the maximum value depth of %d.", limit))
		return rt.Undef(), &err
	}
	switch d.Tag {
	case rt.DataArray:
		vals := make([]rt.Value, 0, len(d.Items))
		for _, item := range d.Items {
			v, thrown := fromDataAt(vm, item, depth+1)
			if thrown != nil {
				return rt.Undef(), thrown
			}
			vals = append(vals, v)
		}
		return vm.NewArray(vals), nil
	case rt.DataObject:
		id := vm.NewObject()
		for _, f := range d.Fields {
			v, thrown := fromDataAt(vm, f.Value, depth+1)
			if thrown != nil {
				return rt.Undef(), thrown
			}
			a := vm.Atoms.Intern(f.Key.ToRunText())
			vm.Define(id, a, v)
		}
		return rt.ObjVal(id), nil
	default:
		return leafFromData(vm, d), nil
	}
}

func leafFromData(vm *rt.VM, d rt.Data) rt.Value {
	switch d.Tag {
	case rt.DataNull:
		return rt.Null()
	case rt.DataFunctionMarker:
		return rt.Undef()
	case rt.DataBool:
		return rt.BoolVal(d.Bool)
	case rt.DataNumber:
		return rt.NumVal(d.AsFloat64())
	case rt.DataString:
		return vm.StringVal(d.Str.ToRunText())
	default:
		return rt.Undef()
	}
}

// FromData converts host Data into a fresh VM Value without a depth bound.
func FromData(vm *rt.VM, d rt.Data) rt.Value {
	// Recursively materialize arrays, objects, and scalar values.
	switch d.Tag {
	case rt.DataArray:
		vals := make([]rt.Value, len(d.Items))
		for i, item := range d.Items {
			vals[i] = FromData(vm, item)
		}
		return vm.NewArray(vals)
	case rt.DataObject:
		id := vm.NewObject()
		for _, f := range d.Fields {
			a := vm.Atoms.Intern(f.Key.ToRunText())
			vm.Define(id, a, FromData(vm, f.Value))
		}
		return rt.ObjVal(id)
	default:
		return leafFromData(vm, d)
	}
}

// ToData converts a VM Value into host Data, preserving object property order
// and enforcing cycle and depth checks.
func ToData(vm *rt.VM, v rt.Value) (rt.Data, *rt.Value) {
	// Track active ancestor containers to detect circular references.
	var stack []rt.ID
	d, ok, thrown := toDataInner(vm, v, Key{Kind: KeyEmpty}, &stack)
	if thrown != nil {
		return rt.NullData(), thrown
	}
	if !ok {
		return rt.NullData(), nil
	}
	return d, nil
}

func toDataInner(vm *rt.VM, v rt.Value, key Key, stack *[]rt.ID) (rt.Data, bool, *rt.Value) {
	// Invoke toJSON if applicable, then convert scalar or container kinds.
	v, thrown := applyToJSON(vm, v, key, nil)
	if thrown != nil {
		return rt.NullData(), false, thrown
	}

	switch v.Tag {
	case rt.ValNull:
		return rt.NullData(), true, nil
	case rt.ValBool:
		return rt.BoolData(v.B), true, nil
	case rt.ValNum:
		return rt.NumberData(v.Num), true, nil
	case rt.ValStr:
		return rt.StrData(rt.HostStringFromRunText(vm.Text(v.ID))), true, nil
	case rt.ValUndef, rt.ValUninit, rt.ValSym:
		return rt.NullData(), false, nil
	case rt.ValBig:
		err := vm.BigIntJSONError()
		return rt.NullData(), false, &err
	case rt.ValObj:
		return objToData(vm, v.ID, stack)
	default:
		return rt.NullData(), false, nil
	}
}

func objToData(vm *rt.VM, id rt.ID, stack *[]rt.ID) (rt.Data, bool, *rt.Value) {
	// Check callables, circularity, and maximum nesting depth.
	obj := &vm.Heap[id]
	if obj.IsCallable() {
		if vm.MarkFunctions {
			return rt.FunctionMarkerData(), true, nil
		}
		return rt.NullData(), false, nil
	}
	if slices.Contains(*stack, id) {
		err := vm.TypeError("Converting circular structure to JSON")
		return rt.NullData(), false, &err
	}
	if len(*stack) >= ValueDepth(vm) {
		err := vm.TypeError(fmt.Sprintf("Data is nested more than %d levels deep.", ValueDepth(vm)))
		return rt.NullData(), false, &err
	}

	// Track the object on the active stack for the duration of the walk.
	*stack = append(*stack, id)
	defer func() { *stack = (*stack)[:len(*stack)-1] }()

	// Convert the object's contents according to its kind.
	switch obj.Kind {
	case rt.KindArray:
		items := append([]rt.Value(nil), obj.Items...)
		out := make([]rt.Data, len(items))
		for i, item := range items {
			d, ok, thrown := toDataInner(vm, item, Key{Kind: KeyIndex, Index: i}, stack)
			if thrown != nil {
				return rt.NullData(), false, thrown
			}
			if !ok {
				d = rt.NullData()
			}
			out[i] = d
		}
		return rt.ArrayData(out), true, nil

	case rt.KindSet:
		entries := append([]rt.MapEntry(nil), obj.Entries...)
		out := make([]rt.Data, len(entries))
		for i, e := range entries {
			d, ok, thrown := toDataInner(vm, e.Key, Key{Kind: KeyIndex, Index: i}, stack)
			if thrown != nil {
				return rt.NullData(), false, thrown
			}
			if !ok {
				d = rt.NullData()
			}
			out[i] = d
		}
		return rt.ArrayData(out), true, nil

	case rt.KindError:
		name, message := ErrorParts(vm, id)
		fields := []rt.DataField{
			{Key: rt.NewHostString("name"), Value: rt.StrData(rt.HostStringFromRunText(name))},
			{Key: rt.NewHostString("message"), Value: rt.StrData(rt.HostStringFromRunText(message))},
		}
		for _, entry := range vm.OwnEntries(id) {
			ks := vm.Atoms.Text(entry.Key)
			if ks == "__proto__" || ks == "name" || ks == "message" {
				continue
			}
			d, ok, thrown := toDataInner(vm, entry.Value, Key{Kind: KeyAtom, Atom: entry.Key}, stack)
			if thrown != nil {
				return rt.NullData(), false, thrown
			}
			if ok {
				fields = append(fields, rt.DataField{Key: rt.HostStringFromRunText(ks), Value: d})
			}
		}
		return rt.ObjectData(fields), true, nil

	case rt.KindOrdinary, rt.KindHostItems, rt.KindArguments:
		fields := make([]rt.DataField, 0, len(obj.Props))
		for _, entry := range vm.OwnEntries(id) {
			ks := vm.Atoms.Text(entry.Key)
			if ks == "__proto__" {
				continue
			}
			d, ok, thrown := toDataInner(vm, entry.Value, Key{Kind: KeyAtom, Atom: entry.Key}, stack)
			if thrown != nil {
				return rt.NullData(), false, thrown
			}
			if ok {
				fields = append(fields, rt.DataField{Key: rt.HostStringFromRunText(ks), Value: d})
			}
		}
		return rt.ObjectData(fields), true, nil

	default:
		return rt.ObjectData(nil), true, nil
	}
}

// ErrorParts reads an Error object's name and message without invoking user code.
func ErrorParts(vm *rt.VM, id rt.ID) (name, message string) {
	// Default missing name to "Error" and missing message to "".
	nv := vm.Peek(id, vm.Names.Name)
	if nv.Tag == rt.ValUndef {
		name = "Error"
	} else {
		name = vm.QuietString(nv)
	}
	mv := vm.Peek(id, vm.Names.Message)
	if mv.Tag != rt.ValUndef {
		message = vm.QuietString(mv)
	}
	return name, message
}

// ErrorToString formats an Error object per Error.prototype.toString.
func ErrorToString(vm *rt.VM, id rt.ID) string {
	// Combine non-empty name and message with ": ".
	name, message := ErrorParts(vm, id)
	if message == "" {
		return name
	}
	if name == "" {
		return message
	}
	return name + ": " + message
}

// HoldsRuntimeReference reports whether v or any reachable nested value
// contains a non-data runtime reference (function, promise, iterator, Map,
// Set, Error, etc.).
func HoldsRuntimeReference(vm *rt.VM, v rt.Value) bool {
	// Perform an O(n) iterative traversal using a visited set.
	seen := make(map[rt.ID]struct{})
	pending := []rt.Value{v}
	for len(pending) > 0 {
		cur := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		id, ok := cur.AsObj()
		if !ok {
			continue
		}
		if _, visited := seen[id]; visited {
			continue
		}
		seen[id] = struct{}{}

		o := &vm.Heap[id]
		switch o.Kind {
		case rt.KindOrdinary:
		case rt.KindArray, rt.KindArguments:
			pending = append(pending, o.Items...)
		default:
			return true
		}
		for _, p := range o.Props {
			if p.Flags&rt.PropAccessor == 0 {
				pending = append(pending, p.Value)
			}
		}
	}
	return false
}

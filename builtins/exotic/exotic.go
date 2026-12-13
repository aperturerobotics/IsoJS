// Package exotic implements object-model hooks for standard-library exotic kinds:
// accessor properties, indexed elements, console inspection, and JSON forms.
package exotic

import (
	"fmt"

	"github.com/aperturerobotics/isojs/builtins/date"
)

const (
	// WeakMapInspectText is the console representation of a WeakMap.
	WeakMapInspectText = "WeakMap { <items unknown> }"
	// WeakSetInspectText is the console representation of a WeakSet.
	WeakSetInspectText = "WeakSet { <items unknown> }"

	propEncoding  = "encoding"
	propFatal     = "fatal"
	propIgnoreBOM = "ignoreBOM"

	// jsonFormLazyMask covers the optional built-in groups that define custom JSON forms.
	jsonFormLazyMask = LazyBytes | LazyTyped | LazyWeb
)

// IsExotic reports whether kind provides custom property hooks through this package.
func IsExotic(kind Kind) bool {
	switch kind {
	case KindRegExp, KindBytes, KindTextDecoder, KindURL, KindSearchParams, KindMap, KindSet:
		return true
	default:
		return false
	}
}

// Get reads an own accessor or indexed element of an exotic object when key names one.
// The second return value is false when key should fall through to ordinary property lookup.
func Get(vm *VM, id ObjID, key Atom) (Value, bool) {
	switch vm.Heap[id].Kind {
	case KindRegExp:
		return vm.Hooks.RegExp.GetProp(vm, id, key)
	case KindBytes:
		return vm.Hooks.Bytes.GetProp(vm, id, key)
	case KindTextDecoder:
		return vm.Hooks.Bytes.DecoderProp(vm, id, key)
	case KindURL:
		return vm.Hooks.Web.URLGet(vm, id, key)
	case KindSearchParams:
		if key == vm.Names.Size {
			return NumberValue(float64(vm.Hooks.Web.ParamsSize(vm, id))), true
		}
		return Value{}, false
	default:
		return Value{}, false
	}
}

// Set writes an exotic accessor or indexed element.
// It returns handled=false when key is an ordinary property; when handled=true,
// a non-nil error carries the thrown runtime exception.
func Set(vm *VM, id ObjID, key Atom, val Value) (bool, error) {
	switch vm.Heap[id].Kind {
	case KindRegExp:
		return vm.Hooks.RegExp.SetProp(vm, id, key, val)
	case KindBytes:
		return vm.Hooks.Bytes.SetProp(vm, id, key, val)
	case KindURL:
		return vm.Hooks.Web.URLSet(vm, id, key, val)
	case KindSearchParams, KindMap, KindSet:
		if key == vm.Names.Size {
			return true, vm.OnlyGetter(ObjValue(id), key)
		}
		return false, nil
	case KindTextDecoder:
		if isTextDecoderReadOnlyProp(vm.Atoms.Text(key)) {
			return true, vm.OnlyGetter(ObjValue(id), key)
		}
		return false, nil
	default:
		return false, nil
	}
}

// isTextDecoderReadOnlyProp reports whether name is one of TextDecoder's getter-only properties.
func isTextDecoderReadOnlyProp(name string) bool {
	switch name {
	case propEncoding, propFatal, propIgnoreBOM:
		return true
	default:
		return false
	}
}

// HasOwn reports whether key is an own indexed element of an exotic object.
func HasOwn(vm *VM, id ObjID, key Atom) bool {
	if vm.Heap[id].Kind == KindBytes {
		return vm.Hooks.Bytes.HasOwn(vm, id, key)
	}
	return false
}

// Delete removes an exotic indexed element when applicable.
// It returns handled=false when key is an ordinary property.
func Delete(vm *VM, id ObjID, key Atom) (deleted bool, handled bool, err error) {
	if vm.Heap[id].Kind == KindBytes && vm.Hooks.Bytes.HasOwn(vm, id, key) {
		propName := vm.Atoms.Text(key)
		return false, true, vm.TypeError(fmt.Sprintf("Cannot delete property '%s'.", propName))
	}
	return false, false, nil
}

// IndexLen returns the number of indexed own elements listed before ordinary keys.
func IndexLen(vm *VM, id ObjID) int {
	if vm.Heap[id].Kind == KindBytes {
		return vm.Hooks.Bytes.IndexLen(vm, id)
	}
	return 0
}

// PrefersString reports whether default ToPrimitive conversion prefers a string hint, as for Dates.
func PrefersString(vm *VM, id ObjID) bool {
	return vm.Heap[id].Kind == KindDate
}

// Inspect returns the console representation of an exotic object, or ("", false) when none applies.
func Inspect(vm *VM, id ObjID) (string, bool) {
	obj := &vm.Heap[id]
	switch obj.Kind {
	case KindRegExp:
		return vm.Hooks.RegExp.Inspect(vm, id), true
	case KindDate:
		if vm.Hooks.Date != nil {
			return vm.Hooks.Date.Display(obj.DateMillis), true
		}
		return date.Display(obj.DateMillis), true
	case KindBytes:
		return vm.Hooks.Bytes.Inspect(vm, id), true
	case KindWeakMap:
		return WeakMapInspectText, true
	case KindURL:
		return vm.Hooks.Web.URLHref(vm, id), true
	case KindSearchParams:
		return vm.Hooks.Web.ParamsText(vm, id), true
	case KindHeaders:
		return vm.Hooks.Web.HeadersInspect(vm, id), true
	case KindWeakSet:
		return WeakSetInspectText, true
	default:
		return "", false
	}
}

// MayHaveJSONForms reports whether this realm has loaded any standard-library group
// whose objects define a custom JSON serialization form.
func MayHaveJSONForms(vm *VM) bool {
	return vm.Realm.Std.Loaded&jsonFormLazyMask != 0
}

// HasJSONForm reports whether kind serializes through JSONValue rather than as its own keys.
func HasJSONForm(kind Kind) bool {
	switch kind {
	case KindBytes, KindHeaders, KindSearchParams:
		return true
	default:
		return false
	}
}

// JSONValue returns the replacement value serialized in place of an exotic object after toJSON.
// When boundary is true, serialization is crossing the host boundary.
func JSONValue(vm *VM, v Value, boundary bool) (Value, error) {
	if v.IsObj() && HasJSONForm(vm.Heap[v.Obj].Kind) {
		return jsonSpecial(vm, v.Obj, v, boundary)
	}
	return v, nil
}

// jsonSpecial dispatches custom JSON serialization for kinds where HasJSONForm is true.
func jsonSpecial(vm *VM, id ObjID, v Value, boundary bool) (Value, error) {
	switch vm.Heap[id].Kind {
	case KindBytes:
		return vm.Hooks.Bytes.JSONValue(vm, id, boundary)
	case KindHeaders:
		return vm.Hooks.Web.HeadersObject(vm, id), nil
	case KindSearchParams:
		if boundary {
			return vm.StringVal(vm.Hooks.Web.ParamsText(vm, id)), nil
		}
	}
	return v, nil
}

package vm

import (
	"fmt"
	"strings"
)

// This file builds the TypeErrors and value descriptions shared by property
// writes and the Object built-ins, and the Object.prototype.toString tags,
// ported from psychoscript's accessors.rs and builtins/object.rs.

// readOnlyError is the TypeError for a write to a read-only property.
func (v *Vm) readOnlyError(key Atom) Value {
	return v.TypeError(fmt.Sprintf("Cannot assign to read only property '%s'.", v.Atoms.Text(key)))
}

// notExtensibleError is the TypeError for a new property on a non-extensible object.
func (v *Vm) notExtensibleError(key Atom) Value {
	return v.TypeError(fmt.Sprintf("Cannot add property %s, object is not extensible.", v.Atoms.Text(key)))
}

// onlyGetterError is the TypeError for a write to an accessor without a setter.
func (v *Vm) onlyGetterError(receiver Value, key Atom) Value {
	return v.TypeError(fmt.Sprintf("Cannot set property '%s' of %s which has only a getter.", v.Atoms.Text(key), v.DescribeValue(receiver)))
}

// byteKindNames names each byte view kind by its element code, in the order
// of builtins/bytes.Elem.
var byteKindNames = [NumByteKinds]string{
	"Uint8Array", "Uint16Array", "Uint32Array", "Int32Array", "Float32Array", "Float64Array",
	"ArrayBuffer", "DataView", "Int8Array", "Uint8ClampedArray", "Int16Array", "Float16Array",
	"BigInt64Array", "BigUint64Array",
}

// Tagged is implemented by the Data payload of host objects that report their
// own Object.prototype.toString tag, such as RegExp and Date instances.
type Tagged interface {
	// JSTag returns the tag, such as "RegExp", without the brackets.
	JSTag() string
}

// TagOf returns the intrinsic tag of val's kind, as psychoscript's tag_of.
func (v *Vm) TagOf(val Value) string {
	// Primitives map straight to a tag; an object's depends on its kind.
	switch val.Kind {
	case KindUndef, KindUninit:
		return "Undefined"
	case KindNull:
		return "Null"
	case KindNum:
		return "Number"
	case KindStr:
		return "String"
	case KindBool:
		return "Boolean"
	case KindSym:
		return "Symbol"
	case KindBig:
		return "BigInt"
	case KindObj:
	default:
		return "Object"
	}
	obj := v.Heap.Get(val.Obj())
	if t, ok := obj.Data().(Tagged); ok {
		return t.JSTag()
	}
	switch obj.Kind {
	case ObjArray:
		return "Array"
	case ObjArguments:
		return "Arguments"
	case ObjWrapper:
		// A Symbol or BigInt wrapper has only its prototype's tag.
		switch prim := obj.Items[0]; prim.Kind {
		case KindStr, KindNum, KindBool:
			return v.TagOf(prim)
		}
		return "Object"
	case ObjClosure, ObjNative, ObjBound:
		return "Function"
	case ObjError:
		return "Error"
	case ObjPromise:
		return "Promise"
	case ObjMap:
		return "Map"
	case ObjSet:
		return "Set"
	case ObjWeakMap:
		return "WeakMap"
	case ObjWeakSet:
		return "WeakSet"
	case ObjWeakRef:
		return "WeakRef"
	case ObjFinalization:
		return "FinalizationRegistry"
	case ObjGenerator, ObjIterHelper:
		return "Generator"
	case ObjMapIter:
		if obj.MapIter() != nil && obj.MapIter().Target != NoID && v.Heap.Get(obj.MapIter().Target).Kind == ObjSet {
			return "Set Iterator"
		}
		return "Map Iterator"
	case ObjBytes:
		if obj.Bytes() != nil && int(obj.Bytes().Elem) < NumByteKinds {
			return byteKindNames[obj.Bytes().Elem]
		}
	case ObjExoticIter:
		if obj.Exotic() != nil && obj.Exotic().Str {
			return "String Iterator"
		}
		if obj.Exotic() != nil {
			if src, ok := v.Heap.Get(obj.Exotic().Target).Data().(ExoticSource); ok {
				return src.IterTag()
			}
		}
		return "Array Iterator"
	}
	if obj.Failure() != nil {
		return "Error"
	}
	return "Object"
}

// ClassTag returns the tag Object.prototype.toString reports when val has no
// string Symbol.toStringTag: Math's and JSON's, which objects inheriting from
// them report too, then a generator or async function's, then its kind's.
func (v *Vm) ClassTag(val Value) string {
	// Math, JSON, crypto and the TextEncoder and TextDecoder prototypes are
	// tagged by identity, for themselves and every object inheriting from
	// them, as psychoscript's class_tag does.
	if val.Kind != KindObj {
		return v.TagOf(val)
	}
	r := &v.Realm
	tagged := [...]struct {
		id  Id
		tag string
	}{
		{r.MathObj, "Math"}, {r.JSONObj, "JSON"}, {r.CryptoObj, "Crypto"},
		{r.EncoderProto, "TextEncoder"}, {r.DecoderProto, "TextDecoder"},
	}
	for cur := val.Obj(); cur != NoID; cur = v.Heap.Get(cur).Proto {
		for _, t := range tagged {
			if t.id != NoID && t.id == cur {
				return t.tag
			}
		}
	}
	obj := v.Heap.Get(val.Obj())
	if obj.Kind == ObjClosure && obj.Closure() != nil && obj.Closure().Proto != nil {
		fp := obj.Closure().Proto
		switch {
		case fp.IsGen && fp.IsAsync:
			return "AsyncGeneratorFunction"
		case fp.IsGen:
			return "GeneratorFunction"
		case fp.IsAsync:
			return "AsyncFunction"
		}
	}

	// Array.fromAsync is an async function in psychoscript.
	if preludeNative(obj) {
		return "AsyncFunction"
	}
	return v.TagOf(val)
}

// preludeNative reports whether obj is a native standing for a function of
// psychoscript's prelude, Array.fromAsync, which reads and constructs as the
// program function it is there.
func preludeNative(obj *Obj) bool {
	return obj.Kind == ObjNative && obj.Native() != nil && obj.Native().Name == "fromAsync"
}

// DescribeValue names val the way psychoscript's diagnostics do: "a number",
// "an array", "a data object", "a Date".
func (v *Vm) DescribeValue(val Value) string {
	switch val.Kind {
	case KindUndef, KindUninit:
		return "undefined"
	case KindNull:
		return "null"
	case KindObj:
		obj := v.Heap.Get(val.Obj())
		switch obj.Kind {
		case ObjArray:
			return "an array"
		case ObjArguments:
			return "an Arguments"
		case ObjNamespace:
			return "a namespace reference"
		case ObjClosure, ObjNative, ObjBound:
			return "a function"
		case ObjPromise:
			return "an un-awaited Promise"
		case ObjGenerator:
			return "a generator"
		case ObjMapIter, ObjExoticIter:
			return "an iterator"
		}
		tag := v.TagOf(val)
		if tag == "Object" {
			return "a data object"
		}
		if strings.IndexByte("AEIO", tag[0]) >= 0 {
			return "an " + tag
		}
		return "a " + tag
	default:
		return "a " + v.typeofStr(val)
	}
}

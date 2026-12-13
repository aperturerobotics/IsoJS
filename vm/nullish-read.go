package vm

import "strings"

// nullish-read.go words the TypeError for reading a property of null or
// undefined, ported from psychoscript's ops.rs (nullish_read, key_text,
// key_message). The message names the key without running program code.

// nullishRead returns the TypeError for reading key of the nullish base,
// which points at the member's object.
func (v *Vm) nullishRead(base Value, key string) Value {
	return v.atSite(v.TypeError("Cannot read properties of "+nullishName(base)+" (reading '"+key+"')."), SiteObject)
}

// deletePrimitive is psychoscript's failure for deleting key of primitive
// val: a nullish base fails as a read of key does, and any other primitive
// holds no data fields.
func (v *Vm) deletePrimitive(val Value, key Atom) Value {
	if val.Kind == KindUndef || val.Kind == KindNull || val.Kind == KindUninit {
		return v.nullishRead(val, v.atomText(key))
	}
	return v.InvalidData("Only data fields may be deleted.")
}

// atomText is a property key's text, "Symbol(Symbol.iterator)" for a symbol.
func (v *Vm) atomText(key Atom) string {
	if IsSymbolAtom(key) {
		return v.SymbolText(SymValue(uint32(key)))
	}
	return v.Atoms.Text(key)
}

// keyMessage is a computed key's text for a message, made without calling
// the program: an array joins its elements, an error is "Name: message", and
// any other object is "[object Object]".
func (v *Vm) keyMessage(k Value) string {
	switch k.Kind {
	case KindSym:
		return v.SymbolText(k)
	case KindObj:
	default:
		s, _ := v.primitiveText(k)
		return s
	}
	obj := v.Heap.Get(k.Obj)
	switch obj.Kind {
	case ObjArray:
		parts := make([]string, len(obj.Items))
		for i, it := range obj.Items {
			if it.Kind != KindUndef && it.Kind != KindNull && it.Kind != KindUninit {
				parts[i] = v.keyMessage(it)
			}
		}
		return strings.Join(parts, ",")
	case ObjError:
		return v.describeThrown(k)
	}
	return "[object Object]"
}

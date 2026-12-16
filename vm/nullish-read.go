package vm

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
// the program: an object's is its BuiltinText, empty when that fails, as
// psychoscript's key_message.
func (v *Vm) keyMessage(k Value) string {
	// A symbol and a primitive have their own text.
	switch k.Kind {
	case KindSym:
		return v.SymbolText(k)
	case KindObj:
	default:
		s, _ := v.primitiveText(k)
		return s
	}

	// An object converts through the bytes built-in when it is installed.
	if v.BuiltinText == nil {
		return "[object " + v.TagOf(k) + "]"
	}
	s, err := v.BuiltinText(v, k)
	if err != nil {
		return ""
	}
	return s
}

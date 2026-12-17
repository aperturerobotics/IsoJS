package vm

// writeKey checks computed member key k of object o as the target of an
// assignment or update and returns it as a property key, as psychoscript's
// write_key does for its WriteKey instruction. A nullish o fails as a read
// does, naming k unconverted. A number, string or symbol key is returned
// unchanged, so element fast paths still see a number. Any other key converts
// once here, and the read and write that follow reuse it. A primitive accepts
// only a key its chain has a setter for, and only when converting the key
// called no program code. A namespace refuses
// a key that is not a string, and a promise refuses a member it does not have.
func (v *Vm) writeKey(o, k Value) (Value, *Value) {
	// A nullish base fails before the key converts.
	if o.Kind == KindUndef || o.Kind == KindNull || o.Kind == KindUninit {
		e := v.nullishRead(o, v.keyMessage(k))
		return Value{}, &e
	}

	// Convert any key that is not already a property key.
	key := k
	runs := v.closureRuns
	if k.Kind != KindNum && k.Kind != KindStr && k.Kind != KindSym {
		a, thrown := v.propKey(k)
		if thrown != nil {
			return Value{}, thrown
		}
		if IsSymbolAtom(a) {
			key = SymValue(uint32(a))
		} else {
			key = v.StrVal(v.Atoms.Text(a))
		}
	}

	// A primitive, a namespace or a promise checks the member before it is
	// read or written.
	if o.Kind != KindObj {
		a, thrown := v.propKey(key)
		if thrown != nil {
			return Value{}, thrown
		}
		if e := v.primitiveWritable(o, a); e != nil {
			return Value{}, e
		}

		// A key whose conversion called the program leaves psychoscript's
		// check of the setter recorded as one a built-in reached, which
		// fails its conversion step (conversion.rs WRITE_KEY).
		if v.closureRuns != runs {
			e := v.unreachableAccessor(a)
			return Value{}, &e
		}
		return key, nil
	}
	if key.Kind != KindStr && v.IsNamespace(o) {
		e := v.namespaceKeyError(o.Obj())
		return Value{}, &e
	}
	if v.Heap.Get(o.Obj()).Kind == ObjPromise {
		a, thrown := v.propKey(key)
		if thrown != nil {
			return Value{}, thrown
		}
		if !v.hasProperty(o.Obj(), a) {
			e := v.unawaited()
			return Value{}, &e
		}
	}
	return key, nil
}

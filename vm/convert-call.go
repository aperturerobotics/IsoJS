package vm

// operandCalls reports whether converting an operator's operand val calls
// the program for either hint, as psychoscript's operand_calls decides
// whether the operation runs where its conversions can restart
// (conversion.rs 268-272). One that does not converts inline.
func (v *Vm) operandCalls(val Value) bool {
	return val.Kind == KindObj && (v.convertsByCall(val, HintNumber, 0) || v.convertsByCall(val, HintString, 0))
}

// maxConvertsByCallDepth bounds the arrays convertsByCall looks into, as
// psychoscript's converts_by_call_at does, so one that holds itself ends.
const maxConvertsByCallDepth = 8

// convertsByCall is psychoscript's converts_by_call_at (conversion.rs
// 208-261): whether ToPrimitive of val with hint calls a method that is not
// a native, or a program getter for one, looking through an array's built-in
// toString and join to its elements. It reads only data properties and
// native accessors, so it runs no program code.
//
// Each call looks up Symbol.toPrimitive and at most two methods along the
// prototype chain, plus join and each element, to depth 8, for an array.
func (v *Vm) convertsByCall(val Value, hint Hint, depth int) bool {
	// An opaque value converts without its methods.
	if val.Kind != KindObj || v.OpaqueOperand(val) {
		return false
	}
	id := val.Obj()
	o := v.Heap.Get(id)
	if hint == HintDefault && o.Kind == ObjDate {
		hint = HintString
	}

	// Symbol.toPrimitive, when present, is the only method called.
	if v.ProgramGetter(id, SymToPrimitive) {
		return true
	}
	if ex := v.getObjProp(id, SymToPrimitive); ex.Kind != KindUndef && ex.Kind != KindNull && ex.Kind != KindUninit {
		return v.programCallable(ex)
	}

	// Otherwise valueOf and toString in the hint's order.
	names := [2]Atom{v.Names.ValueOf, v.Names.ToString}
	if hint == HintString {
		names = [2]Atom{v.Names.ToString, v.Names.ValueOf}
	}
	for _, name := range names {
		if v.methodCalls(id, o, name, depth) {
			return true
		}
	}
	return false
}

// methodCalls is convertsByCall's test of one method name on object id.
func (v *Vm) methodCalls(id Id, o *Obj, name Atom, depth int) bool {
	// A program getter for the method is program code.
	if v.ProgramGetter(id, name) {
		return true
	}
	f := v.getObjProp(id, name)
	r := &v.Realm

	// The arrays' toString calls the receiver's join, a program one calling
	// the program.
	if v.isNativeId(f, r.ArrayToString) {
		if v.ProgramGetter(id, v.Names.Join) {
			return true
		}
		if j := v.getObjProp(id, v.Names.Join); !v.isNativeId(j, r.ArrayJoin) {
			return v.programCallable(j)
		}
	}

	// The built-in join converts each element with the string hint.
	if v.isNativeId(f, r.ArrayToString) || v.isNativeId(f, r.ArrayJoin) {
		if o.Kind != ObjArray || depth >= maxConvertsByCallDepth {
			return false
		}
		for _, e := range o.Items {
			if v.convertsByCall(e, HintString, depth+1) {
				return true
			}
		}
		return false
	}
	return v.programCallable(f)
}

// programCallable reports whether f is callable and not a native function,
// as psychoscript tells a method that calls the program.
func (v *Vm) programCallable(f Value) bool {
	return v.IsCallable(f) && v.Heap.Get(f.Obj()).Kind != ObjNative
}

// isNativeId reports whether f is the built-in function id.
func (v *Vm) isNativeId(f Value, id Id) bool {
	return id != NoID && f.Kind == KindObj && f.Obj() == id
}

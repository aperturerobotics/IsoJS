package vm

// Operators take data. A function, promise, namespace, generator or iterator
// is opaque to them, and psychoscript refuses it as an operand before running
// any conversion (ops.rs is_opaque_operand, data_operands, data_operand). The
// refusal is an invalid data failure, named TypeError.

const (
	// binaryNotData is the failure for a binary operator with an opaque operand.
	binaryNotData = "Binary operators require data values."
	// unaryNotData is the failure for -, + or ~ on an opaque operand.
	unaryNotData = "Unary operators require data values."
	// incNotData is the failure for ++ on an opaque operand.
	incNotData = "'++' requires a data value."
	// decNotData is the failure for -- on an opaque operand.
	decNotData = "'--' requires a data value."
	// unawaitedMsg is the failure for a member a promise does not have.
	unawaitedMsg = "This value is an un-awaited Promise; await it first - e.g. `const result = await load(...)`."
)

// OpaqueOperand reports whether val is opaque to operators: a callable, or
// an object kind that crosses to a host only as a handle (cross.rs opaque).
// Standard JavaScript converts every object but a host's namespace.
func (v *Vm) OpaqueOperand(val Value) bool {
	if val.Kind != KindObj || int(val.Obj()) >= v.Heap.Len() {
		return false
	}
	switch v.Heap.Get(val.Obj()).Kind {
	case ObjNamespace:
		return true
	case ObjClosure, ObjNative, ObjBound, ObjPromise, ObjGenerator,
		ObjAsyncGenerator, ObjMapIter, ObjExoticIter, ObjIterHelper, ObjAsyncFromSync:
		return !v.Standard()
	}
	return false
}

// dataOperand returns the failure msg when val is opaque, else nil.
func (v *Vm) dataOperand(val Value, msg string) *Value {
	if !v.OpaqueOperand(val) {
		return nil
	}
	e := v.InvalidData(msg)
	return &e
}

// dataOperands returns the failure for a binary operator when a or b is
// opaque, else nil. Only an object can be opaque, so it stays small enough to
// inline and two primitive operands skip the heap lookups.
func (v *Vm) dataOperands(a, b Value) *Value {
	if a.Kind != KindObj && b.Kind != KindObj {
		return nil
	}
	return v.objDataOperands(a, b)
}

// objDataOperands is dataOperands for a pair with at least one object.
func (v *Vm) objDataOperands(a, b Value) *Value {
	if e := v.dataOperand(a, binaryNotData); e != nil {
		return e
	}
	return v.dataOperand(b, binaryNotData)
}

// binaryOperands checks a binary operator's operands as psychoscript does
// for code: === and instanceof take anything, == compares two objects or a
// nullish value without coercion, and in reads a non-opaque key of any
// object but a namespace.
func (v *Vm) binaryOperands(code OpCode, a, b Value) *Value {
	switch code {
	case OpStrictEq, OpStrictNe, OpInstanceOf:
		return nil
	case OpEq, OpNe:
		if (a.Kind == KindObj && b.Kind == KindObj) || isNullish(a) || isNullish(b) {
			return nil
		}
	case OpIn:
		if !v.OpaqueOperand(a) && !(b.Kind == KindObj && v.Heap.Get(b.Obj()).Kind == ObjNamespace) {
			return nil
		}
	}
	return v.dataOperands(a, b)
}

// opaqueString converts an opaque val to text without consulting its
// methods, as psychoscript's string_of: a function to its source text, any
// other kind to "[object <tag>]" by opaque_text's tags.
func (v *Vm) opaqueString(val Value) (string, *Value) {
	switch v.Heap.Get(val.Obj()).Kind {
	case ObjClosure, ObjNative, ObjBound:
		s, err := v.FuncText(val.Obj())
		if err != nil {
			e := v.ErrorValue(err)
			return "", &e
		}
		return s, nil
	case ObjNamespace:
		return "[object Object]", nil
	case ObjPromise:
		return "[object Promise]", nil
	case ObjGenerator, ObjAsyncGenerator, ObjIterHelper:
		return "[object Generator]", nil
	case ObjAsyncFromSync:
		return "[object AsyncFromSyncIterator]", nil
	}
	switch tag := v.TagOf(val); tag {
	case "Array Iterator", "Map Iterator", "Set Iterator", "String Iterator",
		"URLSearchParams Iterator", "Headers Iterator":
		return "[object " + tag + "]", nil
	}
	return "[object Iterator]", nil
}

// notInspectable is the failure for reading the members of a promise as
// data where label reads them, as psychoscript's enumerable_source.
func (v *Vm) notInspectable(label string) Value {
	return v.InvalidData(label + " received an un-awaited Promise; await it before inspecting the result.")
}

// pushRes pushes r's value or throws its error.
func (v *Vm) pushRes(r Res) execStatus {
	if r.IsErr {
		return v.throwOp(r.Err)
	}
	v.push(r.Value)
	return execContinue
}

// isNullish reports whether val is null or undefined.
func isNullish(val Value) bool {
	return val.Kind == KindNull || val.Kind == KindUndef || val.Kind == KindUninit
}

// updateNotData is the failure for ++ when dec is false, else for --.
func updateNotData(dec bool) string {
	if dec {
		return decNotData
	}
	return incNotData
}

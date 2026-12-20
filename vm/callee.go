package vm

import "sort"

// callee.go names the callee of a failed call or new, ported from
// psychoscript's vm.rs (callee_name, not_a_constructor). The compiler records
// a name for each call and new instruction whose callee is an identifier,
// member or call; the VM reads it back only when the call fails.

// calleeFallback names a callee without a recorded name.
const calleeFallback = "The called value"

// calleeName returns the recorded name of the callee of the instruction the
// innermost frame is executing. The frame's PC has already moved past it.
func (v *Vm) calleeName() string {
	// Binary search the innermost frame's records for the failing instruction.
	if len(v.Frames) == 0 {
		return calleeFallback
	}
	f := v.Frames[len(v.Frames)-1]
	at := uint32(f.PC - 1)
	cs := f.Func.Callees
	i := sort.Search(len(cs), func(i int) bool { return cs[i][0] >= at })
	if i < len(cs) && cs[i][0] == at {
		return v.Atoms.Text(Atom(cs[i][1]))
	}
	return calleeFallback
}

// notAFunction returns the TypeError for calling a value that is not
// callable, which points at the callee.
func (v *Vm) notAFunction() Value {
	return v.atSite(v.TypeError(v.calleeName()+" is not a function."), SiteObject)
}

// canConstruct reports whether new may be applied to f: only class
// constructors and natives flagged as constructors can be constructed.
func (v *Vm) canConstruct(f Value) bool {
	if f.Kind != KindObj {
		return false
	}
	obj := v.Heap.Get(f.Obj())
	switch obj.Kind {
	case ObjClosure:
		if obj.Closure() == nil {
			return false
		}
		p := obj.Closure().Proto
		return p.IsCtor || (v.Limits.AllowFunctionConstructors && !p.IsArrow && !p.IsAsync && !p.IsGen)
	case ObjNative:
		return obj.Flags&FlagConstructor != 0
	case ObjProxy:
		if pd, ok := obj.Payload.(*ProxyData); ok && pd != nil {
			return v.canConstruct(ObjValue(pd.Target))
		}
	}
	return false
}

// notAConstructor returns the TypeError for applying new to f, which
// canConstruct rejected. A native is told to drop new, a plain function is
// told only classes construct, and any other value is simply refused.
func (v *Vm) notAConstructor(f Value) Value {
	name := v.calleeName()
	if f.Kind == KindObj {
		obj := v.Heap.Get(f.Obj())
		switch {
		case obj.Kind == ObjNative && !preludeNative(obj):
			return v.TypeError("new " + name + "(...) is not supported; call " + name + "(...) without new instead.")
		case obj.Kind == ObjNative || obj.Kind == ObjClosure:
			return v.TypeError(name + " is not a constructor: only classes can be constructed with new. " +
				"Use a class, or call it as a function that returns an object.")
		}
	}
	return v.TypeError(name + " is not a constructor.")
}

// CalleeName names the call the innermost program frame is making, as an
// error about it names it: the recorded callee text, or "The called value".
func (v *Vm) CalleeName() string { return v.calleeName() }

package compiler

// private.go compiles private class members. Each evaluation of a class makes
// a new private name for every #x it declares, held in a hidden binding named
// "#x" that the class's functions capture; no identifier can spell it. The
// analyzer resolves o.#x to the innermost such binding, so an inner class
// shadows an outer one as the standard's private environments do. The VM
// keeps the members of a name under the name and not on the object (see
// vm/private.go).

// Operations of OpPrivate, held in its Flags.
const (
	// PrivateNew makes the private name whose text is atom A: [] -> [name].
	PrivateNew uint8 = iota
	// PrivateMethod gives a name its method, or the accessor half that the
	// OpDefineMethod flags in C select: [ctor, proto, fn] -> [ctor, proto].
	PrivateMethod
	// PrivateAdd adds the member to an object: [obj, value] -> [].
	PrivateAdd
	// PrivateGet reads the member: [obj] -> [value].
	PrivateGet
	// PrivateSet writes the member: [obj, value] -> [value].
	PrivateSet
	// PrivateHas tests for the member: [obj] -> [bool].
	PrivateHas
)

// Bits of OpPrivate's C. An operation but PrivateNew takes its name from slot
// A, a local, a cell or an upvalue as the storageKind in B says.
const (
	// PrivateThis takes the object from the frame's this and not the stack.
	PrivateThis uint32 = 1 << iota
	// PrivateDrop makes PrivateSet push nothing.
	PrivateDrop
	// PrivateKeep makes PrivateGet push the object over the value, as a
	// method call needs them.
	PrivateKeep
)

// privateOp returns operation flags on the private name bound to sid. The
// name's binding is set before any code that can name it runs, so the operation
// reads it unchecked.
func (c *bytecodeCompiler) privateOp(flags uint8, sid symID, bits uint32) Op {
	st := c.resolveStore(sid)
	return Op{Code: OpPrivate, Flags: flags, A: st.index, B: uint32(st.kind), C: bits}
}

// emitPrivate emits operation flags on private member m, whose name a caller
// has found bound.
func (c *bytecodeCompiler) emitPrivate(flags uint8, m *MemberExpr, bits uint32) {
	sid := symID(m.Property.(*PrivateNameExpr).sym - 1)
	c.emitMember(c.privateOp(flags, sid, bits), m.Object, m.Property)
}

// privateMember reports whether m is a private member, and the error of one
// whose name no enclosing class declares.
func (c *bytecodeCompiler) privateMember(m *MemberExpr) (bool, *CompileError) {
	name, priv := m.Property.(*PrivateNameExpr)
	if !priv {
		return false, nil
	}
	_, err := c.privateSym(name)
	return true, err
}

// privateOnThis reports whether m is a private member of the frame's own
// this, which its operations read themselves. A derived constructor's this is
// always a binding, checked where the member expression evaluates it, so a
// super() in the value of a write comes too late.
func (c *bytecodeCompiler) privateOnThis(m *MemberExpr) bool {
	// An arrow's this is bound in the function around it, not the frame.
	_, priv := m.Property.(*PrivateNameExpr)
	_, isThis := unwrapParens(m.Object).(*ThisExpr)
	if !priv || !isThis {
		return false
	}
	_, bound := c.thisBinding()
	return !bound
}

// privateSym returns the binding of private name e, or the error of a name no
// enclosing class declares.
func (c *bytecodeCompiler) privateSym(e *PrivateNameExpr) (symID, *CompileError) {
	if e.sym == 0 {
		return 0, unsupportedAt("Private fields", e.Use)
	}
	return symID(e.sym - 1), nil
}

// classInitialized reports whether an initializer function handles m: a
// field, a static block, or a private method or accessor, which each
// instance gets before its fields.
func classInitialized(m *ClassMember) bool {
	return !classErased(m) && (m.Kind == ClassField || m.Kind == ClassStaticBlock || m.Private)
}

// declarePrivateNames declares a hidden binding for each private name members
// declare, in a scope inside scopeID that it returns, and records it in
// nodeSym under each member. Without one it returns scopeID.
func (a *analyzer) declarePrivateNames(members []ClassMember, scopeID int) int {
	// Lazily open an inner scope when the class defines any private member.
	inner := -1
	var static map[string]bool
	for i := range members {
		m := &members[i]
		if !a.standard || !m.Private || classErased(m) {
			continue
		}
		if inner < 0 {
			inner = a.pushScope(scopeID, false)
			static = make(map[string]bool)
		}

		// A getter and a setter share their name, and must both be static or
		// neither.
		sc := &a.info.scopes[inner]
		sid, ok := sc.lookupBinding(m.KeyName)
		if !ok {
			sid = a.declareHidden(inner, m.KeyName, VarKindLet, false, true, false)
			sc.setBinding(m.KeyName, sid, &a.bindingSlab)
			static[m.KeyName] = m.Static
		} else if static[m.KeyName] != m.Static {
			a.classErr(parseErrorAt("Identifier '"+m.KeyName+"' has already been declared", m.Sp.Start))
		}
		m.sym = uint32(sid) + 1
	}
	if inner < 0 {
		return scopeID
	}
	return inner
}

// initPrivateNames makes the private names of a class that is about to be
// defined and binds them.
func (c *bytecodeCompiler) initPrivateNames(members []ClassMember) {
	c.eachPrivateName(members, func(m *ClassMember, sid symID) {
		c.initLexicalSlot(sid)
		c.emit(Op{Code: OpPrivate, Flags: PrivateNew, A: uint32(c.atom(m.KeyName))})
		c.emitSetSym(sid, true)
	})
}

// eachPrivateName calls f once for each private name members declare.
func (c *bytecodeCompiler) eachPrivateName(members []ClassMember, f func(*ClassMember, symID)) {
	var seen map[symID]bool
	for i := range members {
		m := &members[i]
		if !m.Private || classErased(m) || m.sym == 0 {
			continue
		}
		sid := symID(m.sym - 1)
		if !seen[sid] {
			if seen == nil {
				seen = make(map[symID]bool)
			}
			seen[sid] = true
			f(m, sid)
		}
	}
}

// emitPrivateMethods adds the private methods and accessors among members to
// this, each accessor pair once.
func (c *bytecodeCompiler) emitPrivateMethods(members []*ClassMember) {
	var seen map[symID]bool
	for _, m := range members {
		if !m.Private || m.Kind == ClassField || m.sym == 0 {
			continue
		}
		sid := symID(m.sym - 1)
		if seen[sid] {
			continue
		}
		if seen == nil {
			seen = make(map[symID]bool)
		}
		seen[sid] = true
		c.emit(Op{Code: OpUndef})
		c.emit(c.privateOp(PrivateAdd, sid, PrivateThis))
	}
}

// compileStaticBlock runs static block m as a method of the class, whose
// constructor is this in the initializer being compiled.
func (c *bytecodeCompiler) compileStaticBlock(m *ClassMember) *CompileError {
	// Push the constructor under the block's closure, then call it.
	c.emit(Op{Code: OpThis})
	idx, err := c.compileFunction(m.StaticBody, "<static_initializer>", nil, m.StaticBody, nil, false, false, false, false, false, m.Sp)
	if err != nil {
		return err
	}
	c.emit(Op{Code: OpClosure, A: idx})
	c.emit(Op{Code: OpInitStatic})
	c.emit(Op{Code: OpPop})
	return nil
}

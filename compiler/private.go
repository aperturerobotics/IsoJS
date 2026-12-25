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
	// OpDefineMethod flags in B select: [ctor, proto, fn, name] -> [ctor, proto].
	PrivateMethod
	// PrivateAdd adds the member to an object: [obj, name, value] -> [].
	PrivateAdd
	// PrivateGet reads the member: [obj, name] -> [value].
	PrivateGet
	// PrivateSet writes the member: [obj, name, value] -> [value].
	PrivateSet
	// PrivateHas tests for the member: [name, obj] -> [bool].
	PrivateHas
)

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
	inner, static := -1, make(map[string]bool)
	for i := range members {
		m := &members[i]
		if !a.standard || !m.Private || classErased(m) {
			continue
		}
		if inner < 0 {
			inner = a.pushScope(scopeID, false)
		}

		// A getter and a setter share their name, and must both be static or
		// neither.
		names := a.info.scopes[inner].bindings
		if _, ok := names[m.KeyName]; !ok {
			names[m.KeyName] = a.declareHidden(inner, m.KeyName, VarKindLet, false, true, false)
			static[m.KeyName] = m.Static
		} else if static[m.KeyName] != m.Static {
			a.classErr(parseErrorAt("Identifier '"+m.KeyName+"' has already been declared", m.Sp.Start))
		}
		a.info.nodeSym[m] = names[m.KeyName]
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
	seen := make(map[symID]bool)
	for i := range members {
		m := &members[i]
		if !m.Private || classErased(m) {
			continue
		}
		if sid := c.sem.nodeSym[m]; !seen[sid] {
			seen[sid] = true
			f(m, sid)
		}
	}
}

// emitPrivateMethods adds the private methods and accessors among members to
// this, each accessor pair once.
func (c *bytecodeCompiler) emitPrivateMethods(members []*ClassMember) {
	seen := make(map[symID]bool)
	for _, m := range members {
		sid := c.sem.nodeSym[m]
		if !m.Private || m.Kind == ClassField || seen[sid] {
			continue
		}
		seen[sid] = true
		c.emit(Op{Code: OpThis})
		c.emitGetSym(sid)
		c.emit(Op{Code: OpUndef})
		c.emit(Op{Code: OpPrivate, Flags: PrivateAdd})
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

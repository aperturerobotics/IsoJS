package compiler

import "math"

// class.go compiles classes as psychoscript's compile_class does. The class
// is its constructor closure; OpClass gives it a prototype and leaves [ctor,
// proto] on the stack while the methods are defined on one or the other. The
// instance fields compile to one initializer function, which the VM runs on
// each new instance, and the static fields to another, run once on the
// constructor after the class name is bound. A computed field key is
// evaluated once, in member order, into a hidden binding the initializer
// captures (see visitClassMembers).

// With Options.Standard a class also has private members, which private.go
// compiles, and static blocks, which run among the static fields.

// Messages of the class syntax psychoscript refuses when the class runs.
const (
	staticBlockUnsupported = "Class static blocks are not supported. Assign static fields instead."
	privateUnsupported     = "Private class members (#name) are not supported. Use a regular property instead."
	superArrowUnsupported  = "super() inside an arrow function is not supported. Call super() directly in the constructor."
	superUnsupported       = "'super' is only supported in class methods."
	// superDestructureUnsupported is thrown by a super member used as a
	// destructuring or for-in/of target.
	superDestructureUnsupported = "Destructuring into super.x is not supported."
)

// compileClassDecl compiles a class declaration, binding its name before the
// static fields run.
func (c *bytecodeCompiler) compileClassDecl(cl *ClassDecl) *CompileError {
	// Start the name in its dead zone, unless its block did, and bind it once
	// the class is built.
	sid, ok := c.sem.nodeSym[cl]
	if ok && !c.sem.hoisted[cl] {
		c.initLexicalSlot(sid)
	}
	bind := func() {
		if ok {
			c.emit(Op{Code: OpDup})
			c.emitSetSym(sid, true)
		}
	}
	if err := c.compileClass(cl.Name, cl.Super, cl.Members, cl.Sp, bind); err != nil {
		return err
	}
	c.emit(Op{Code: OpPop})
	return nil
}

// compileClassExpr compiles class expression e named name; a named class
// expression binds its own name inside the class.
func (c *bytecodeCompiler) compileClassExpr(e *ClassExpr, name string) *CompileError {
	// Start the inner name in its dead zone and bind it once the class is
	// built.
	sid, ok := c.sem.nodeSym[e]
	if ok {
		c.initLexicalSlot(sid)
	}
	bind := func() {
		if ok {
			c.emit(Op{Code: OpDup})
			c.emitSetSym(sid, true)
		}
	}
	return c.compileClass(name, e.Super, e.Members, e.Sp, bind)
}

// classErased reports whether m is a TypeScript member with no runtime form.
func classErased(m *ClassMember) bool {
	return m.Declare || m.Abstract
}

// compileClass emits class name and leaves its constructor on the stack. bind
// stores a copy of the constructor, on top, into the class's name binding.
func (c *bytecodeCompiler) compileClass(name string, super Expr, members []ClassMember, sp Span, bind func()) *CompileError {
	// psychoscript refuses static blocks, private members and auto-accessor
	// fields when the class is defined, naming the first one it meets.
	for i := range members {
		switch {
		case members[i].AutoAccessor:
			c.emitAt(members[i].Sp.Start, Op{Code: OpThrowUnsupported, A: uint32(c.atom(syntaxUnsupported("ClassHeritage")))})
			return nil
		case c.Standard:
		case members[i].Kind == ClassStaticBlock:
			c.emitAt(members[i].Sp.Start, Op{Code: OpThrowUnsupported, A: uint32(c.atom(staticBlockUnsupported))})
			return nil
		case members[i].Private:
			c.emitAt(members[i].Sp.Start, Op{Code: OpThrowUnsupported, A: uint32(c.atom(privateUnsupported))})
			return nil
		}
	}

	// Sort the members: the constructor, and the instance and static ones an
	// initializer runs, whose first member keys the initializer's scope.
	c.initPrivateNames(members)
	var ctor *FuncExpr
	var instance, statics []*ClassMember
	for i := range members {
		m := &members[i]
		switch {
		case classErased(m):
		case m.Kind == ClassMethod && !m.Static && !m.Computed && m.KeyName == "constructor":
			ctor = m.Method
		case classInitialized(m) && m.Static:
			statics = append(statics, m)
		case classInitialized(m):
			instance = append(instance, m)
		}
		if m.Kind == ClassField && m.Computed && !classErased(m) {
			c.initLexicalSlot(c.sem.nodeSym[m])
		}
	}

	// Push the parent, if any.
	isDerived := super != nil
	if isDerived {
		if err := c.compileExpr(super); err != nil {
			return err
		}
	}

	// Compile the constructor, or the default one, and define the class.
	var ctorIdx uint32
	var err *CompileError
	if ctor != nil {
		c.namesConstructor = true
		ctorIdx, err = c.compileFunction(ctor, name, ctor.Params, ctor.Body, nil, false, false, false, true, isDerived, sp)
	} else {
		body := &BlockStmt{Sp: sp}
		c.defaultCtor = body
		ctorIdx, err = c.compileFunction(body, name, nil, body, nil, false, false, false, true, isDerived, sp)
		c.defaultCtor = nil
	}
	if err != nil {
		return err
	}
	c.emit(Op{Code: OpClosure, A: ctorIdx})

	// Define the class at its heritage, where an extends value that is not a
	// constructor fails, or at the class.
	derived := uint32(0)
	if isDerived {
		derived = 1
	}
	at := sp.Start
	if isDerived {
		at = unwrapParens(super).Span().Start
	}
	c.emitAt(at, Op{Code: OpClass, B: derived})

	// Define the methods and accessors and evaluate computed field keys, in
	// member order.
	for i := range members {
		m := &members[i]
		if classErased(m) || m.Kind == ClassStaticBlock || m.Method == ctor && ctor != nil {
			continue
		}
		if err := c.compileClassElement(m); err != nil {
			return err
		}
	}

	// Record the instance initializer, drop the prototype, bind the name and
	// run the static initializer on the constructor.
	if len(instance) > 0 {
		idx, err := c.compileFieldsFn(instance, "<instance_members_initializer>", sp)
		if err != nil {
			return err
		}
		c.emit(Op{Code: OpClosure, A: idx})
		c.emit(Op{Code: OpSetFields})
	}
	c.emit(Op{Code: OpPop})
	bind()
	if len(statics) > 0 {
		idx, err := c.compileFieldsFn(statics, "<static_initializer>", sp)
		if err != nil {
			return err
		}
		c.emit(Op{Code: OpDup})
		c.emit(Op{Code: OpClosure, A: idx})
		c.emit(Op{Code: OpInitStatic})
		c.emit(Op{Code: OpPop})
	}
	return nil
}

// compileClassElement emits class member m with [ctor, proto] on the stack: a
// method or accessor is defined on one of them, and a computed field key is
// stored into its binding.
func (c *bytecodeCompiler) compileClassElement(m *ClassMember) *CompileError {
	// A computed key is converted once, when the class is defined.
	if m.Computed {
		if err := c.compileExpr(m.Key); err != nil {
			return err
		}
		c.emitAt(unwrapParens(m.Key).Span().Start, Op{Code: OpToKey})
	}
	if m.Kind == ClassField {
		if m.Computed {
			c.emitSetSym(c.sem.nodeSym[m], true)
		}
		return nil
	}

	// Choose the definition's flags from the member's kind.
	flags := MethodClass
	if m.Static {
		flags |= MethodStatic
	}
	key := uint32(0)
	if m.Computed {
		flags |= MethodComputed
	} else {
		key = uint32(c.atom(m.KeyName))
	}
	switch m.Kind {
	case ClassGetter:
		flags |= MethodGetter
	case ClassSetter:
		flags |= MethodSetter
	}

	// Compile the method and define it.
	fnIdx, err := c.compileFunction(m.Method, m.KeyName, m.Method.Params, m.Method.Body, nil,
		m.Method.Async, m.Method.Generator, false, false, false, m.Method.Sp)
	if err != nil {
		return err
	}
	c.emit(Op{Code: OpClosure, A: fnIdx})
	if m.Private {
		c.emitGetSym(c.sem.nodeSym[m])
		c.emit(Op{Code: OpPrivate, Flags: PrivateMethod, B: uint32(flags)})
		return nil
	}
	c.emit(Op{Code: OpDefineMethod, A: key, Flags: flags})
	return nil
}

// compileFieldsFn compiles an initializer for members on this, with the
// scope the analyzer keyed by the first one. It gives this the private
// methods and accessors, then defines the fields and runs the static blocks in
// order. Each public field is defined as an own data property, as
// CreateDataPropertyOrThrow does.
func (c *bytecodeCompiler) compileFieldsFn(members []*ClassMember, name string, sp Span) (uint32, *CompileError) {
	// Open the initializer's function state.
	f := &fnState{
		fnScope: c.sem.fnScopeOf[members[0]],
		stores:  make(map[symID]symStore),
	}
	c.fns = append(c.fns, f)

	// Add the private methods, then define each field: [this, key, value].
	c.emitPrivateMethods(members)
	for _, m := range members {
		if m.Kind == ClassStaticBlock {
			if err := c.compileStaticBlock(m); err != nil {
				return 0, err
			}
			continue
		}
		if m.Kind != ClassField {
			continue
		}
		c.emit(Op{Code: OpThis})
		hint := ""
		if m.Private {
			hint = m.KeyName
			c.emitGetSym(c.sem.nodeSym[m])
		} else if m.Computed {
			c.emitGetSym(c.sem.nodeSym[m])
		} else {
			hint = m.KeyName
			c.emit(Op{Code: OpConst, A: c.addStrConst(m.KeyName)})
		}
		if m.Value != nil {
			if err := c.compileNamed(m.Value, hint); err != nil {
				return 0, err
			}
			// A computed key names an anonymous function value when the
			// field is defined, as psychoscript's class_field does.
			if m.Computed && isAnonymousFn(m.Value) {
				c.emitAt(unwrapParens(m.Value).Span().Start, Op{Code: OpNameByKey, A: nameByKeyPlain})
			}
		} else {
			c.emit(Op{Code: OpUndef})
		}
		if m.Private {
			c.emit(Op{Code: OpPrivate, Flags: PrivateAdd})
			continue
		}
		c.emit(Op{Code: OpDefineClassField})
		c.emit(Op{Code: OpPop})
	}

	// Return undefined and close the initializer.
	c.emit(Op{Code: OpUndef})
	c.emit(Op{Code: OpReturn})
	c.fns = c.fns[:len(c.fns)-1]
	return c.finishProto(f, protoShape{name: name, text: [2]uint32{sp.Start, sp.End}}), nil
}

// compileSuperCall emits super(...args) in a derived constructor: the
// arguments, as one array when any is spread, then OpSuperCall, which leaves
// the bound this.
func (c *bytecodeCompiler) compileSuperCall(args []Expr) *CompileError {
	// Refuse super() outside a derived constructor's own body.
	f := c.cur()
	if f.isArrow {
		c.emit(Op{Code: OpThrowUnsupported, A: uint32(c.atom(superArrowUnsupported))})
		return nil
	}
	if !f.isCtor || !f.isDerived {
		c.emit(Op{Code: OpThrowUnsupported, A: uint32(c.atom(superUnsupported))})
		return nil
	}

	// Pass plain arguments on the stack.
	hasSpread := false
	for _, a := range args {
		if _, ok := a.(*SpreadExpr); ok {
			hasSpread = true
		}
	}
	if !hasSpread {
		for _, a := range args {
			if err := c.compileExpr(a); err != nil {
				return err
			}
		}
		c.emit(Op{Code: OpSuperCall, A: uint32(len(args)), B: f.ntLocal})
		c.bindSuperThis(f)
		return nil
	}

	// Push the spread arguments and their count.
	if err := c.compileSpreadArgs(args); err != nil {
		return err
	}
	c.emit(Op{Code: OpSuperCall, A: math.MaxUint32, B: f.ntLocal})
	c.bindSuperThis(f)
	return nil
}

// bindSuperThis copies the this super() left on the stack into derived
// constructor f's this binding. The binding keeps its checks (keepCheck),
// since super() may run conditionally.
func (c *bytecodeCompiler) bindSuperThis(f *fnState) {
	if f.hasThis {
		c.emit(Op{Code: OpDup})
		c.emitSetSym(f.thisSym, true)
	}
}

// emitSuperBase pushes the home object, this and, for a computed member, the
// key of super member m, and returns the atom and flags its OpGetSuper or
// OpPutSuper takes.
func (c *bytecodeCompiler) emitSuperBase(m *MemberExpr) (uint32, uint8, *CompileError) {
	// Mark the function as reading its home and push [home, this, (key)].
	c.markHome()
	c.emit(Op{Code: OpHome})
	c.emitThis()
	if m.Computed {
		// The key converts once, here, as psychoscript's super_ref converts it.
		if err := c.compileExpr(m.Property); err != nil {
			return 0, 0, err
		}
		c.emitAt(unwrapParens(m.Property).Span().Start, Op{Code: OpToKey})
		return 0, SuperComputed, nil
	}
	return uint32(c.atom(m.Property.(*IdentExpr).Name)), 0, nil
}

// emitSuperRead emits a read of super member m; with SuperKeep in keep, this
// stays above the value as a call's receiver.
func (c *bytecodeCompiler) emitSuperRead(m *MemberExpr, keep uint8) *CompileError {
	key, flags, err := c.emitSuperBase(m)
	if err != nil {
		return err
	}
	c.emit(Op{Code: OpGetSuper, A: key, Flags: flags | keep})
	return nil
}

// syntaxUnsupported is the failure for a statement kind psychoscript parses
// but does not run, named by its ESTree kind.
func syntaxUnsupported(kind string) string {
	return "Syntax '" + kind + "' is not supported. " + SupportedSyntax
}

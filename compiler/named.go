package compiler

// named.go names anonymous functions and classes from where they are bound,
// ported from psychoscript's compiler.rs (expr_named, pattern_name,
// is_anonymous_fn and Op::NameByKey). A binding, a default, an assignment to
// an identifier and a static property key name the function at compile time;
// a computed key names it at run time through OpNameByKey.

// Name modes of OpNameByKey's A operand.
const (
	// nameByKeyPlain names the function by its key.
	nameByKeyPlain uint32 = iota
	// nameByKeyGetter names a getter "get <key>".
	nameByKeyGetter
	// nameByKeySetter names a setter "set <key>".
	nameByKeySetter
)

// compileNamed compiles e, naming it name when it is an anonymous function,
// arrow or class expression; parentheses around it do not matter.
func (c *bytecodeCompiler) compileNamed(e Expr, name string) *CompileError {
	if name != "" {
		switch fe := unwrapParens(e).(type) {
		case *FuncExpr:
			if fe.Name == "" {
				return c.compileFuncExpr(fe, name)
			}
		case *ArrowExpr:
			return c.compileArrowExpr(fe, name)
		case *ClassExpr:
			if fe.Name == "" {
				return c.compileClass(name, fe.Super, fe.Members, fe.Sp)
			}
		}
	}
	return c.compileExpr(e)
}

// compileFuncExpr emits a closure for function expression e named name.
func (c *bytecodeCompiler) compileFuncExpr(e *FuncExpr, name string) *CompileError {
	idx, err := c.compileFunction(e, name, e.Params, e.Body, nil, e.Async, e.Generator, false, false, false, e.Sp)
	if err != nil {
		return err
	}
	c.emit(Op{Code: OpClosure, A: idx})
	return nil
}

// compileArrowExpr emits a closure for arrow function e named name.
func (c *bytecodeCompiler) compileArrowExpr(e *ArrowExpr, name string) *CompileError {
	idx, err := c.compileFunction(e, name, e.Params, e.BodyStmt, e.BodyExpr, e.Async, false, true, false, false, e.Sp)
	if err != nil {
		return err
	}
	c.emit(Op{Code: OpClosure, A: idx})
	return nil
}

// compilePropValue compiles the value of an object literal property with a
// static key: an accessor is named "get <key>" or "set <key>", a method
// keeps the key the parser gave it, and an anonymous value takes the key.
func (c *bytecodeCompiler) compilePropValue(prop ObjProp) *CompileError {
	fe, isFn := prop.Value.(*FuncExpr)
	switch {
	case prop.Kind == ObjPropGet && isFn:
		return c.compileFuncExpr(fe, "get "+prop.KeyName)
	case prop.Kind == ObjPropSet && isFn:
		return c.compileFuncExpr(fe, "set "+prop.KeyName)
	case prop.Kind == ObjPropInit:
		return c.compileNamed(prop.Value, prop.KeyName)
	}
	return c.compileExpr(prop.Value)
}

// nameByKeyMode is OpNameByKey's mode for an object literal property kind.
func nameByKeyMode(kind ObjPropKind) uint32 {
	switch kind {
	case ObjPropGet:
		return nameByKeyGetter
	case ObjPropSet:
		return nameByKeySetter
	}
	return nameByKeyPlain
}

// isAnonymousFn reports whether e is a function, arrow or class expression
// without a name of its own; a computed-key method has none.
func isAnonymousFn(e Expr) bool {
	switch fe := unwrapParens(e).(type) {
	case *ArrowExpr:
		return true
	case *FuncExpr:
		return fe.Name == ""
	case *ClassExpr:
		return fe.Name == ""
	}
	return false
}

// patternName is the name a binding pattern gives a default or initializer:
// a plain identifier's, and none for a destructuring pattern.
func patternName(p Pattern) string {
	if id, ok := p.(*IdentPattern); ok {
		return id.Name
	}
	return ""
}

// targetName is the name an assignment target gives the assigned value: a
// plain identifier's, and none for a member or a pattern.
func targetName(e Expr) string {
	if id, ok := unwrapParens(e).(*IdentExpr); ok {
		return id.Name
	}
	return ""
}

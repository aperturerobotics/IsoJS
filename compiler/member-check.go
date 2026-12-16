package compiler

// member-check.go ports the member checks oxc's parser records once it has
// read a class member or an object accessor (oxc_parser js/class.rs
// check_method_definition, check_getter, check_setter and
// parse_property_declaration). Each is recoverable: the parse goes on, so
// an earlier recoverable error or a later lexical error comes first.

// checkClassMemberName records the first error in the name of a class
// member with key keyExpr, static name keyName and key offset keyAt: a
// special constructor, a static prototype or a field named constructor.
// A computed or private key has no static name. A repeated constructor is
// a semantic error, which the early checks report.
func (p *parser) checkClassMemberName(kind ClassMemberKind, isStatic, computed, private bool, keyExpr Expr, keyName string, keyAt uint32, isAsync, isGen bool) {
	if computed || private {
		return
	}
	switch {
	case kind == ClassField && keyName == "constructor":
		p.recoverAt(parseErrorAt("Classes can't have a field named 'constructor'", keyAt))
	case isStatic && keyName == "prototype" && p.inAmbient == 0:
		p.recoverAt(parseErrorAt("Classes can't have a static field named 'prototype'", keyAt))
	case isStatic || keyName != "constructor":
	case kind == ClassGetter || kind == ClassSetter:
		p.recoverAt(parseErrorAt("Constructor can't have get/set modifier", keyAt))
	case isAsync:
		p.recoverAt(parseErrorAt("Constructor can't be an async method", keyAt))
	case isGen:
		p.recoverAt(parseErrorAt("Constructor can't be a generator", keyAt))
	}
}

// constructorField fails on a field whose key is the identifier
// constructor: oxc reads it as the constructor method and stops at the
// token after it, so no later error is lexed. It reports whether it
// failed.
func (p *parser) constructorField(isStatic, computed, private bool, keyExpr Expr, keyName string) bool {
	// Only an instance field's plain key names the constructor.
	if isStatic || computed || private || keyName != "constructor" {
		return false
	}
	if _, ident := keyExpr.(*IdentExpr); !ident {
		return false
	}

	// Fail at the token after the key.
	at := nextTokenStart(p.lex.src, keyExpr.Span().End)
	p.fail(unexpectedToken(p.lex.src, at), at)
	return true
}

// checkAccessor records the first error in an accessor's parameters, whose
// list opens at paramsAt: a getter takes none, a setter exactly one that is
// no rest.
func (p *parser) checkAccessor(getter bool, params []FuncParam, paramsAt uint32) {
	switch {
	case getter && len(params) != 0:
		p.recoverAt(parseErrorAt("getter should have no params", paramsAt))
	case getter:
	case len(params) != 1:
		p.recoverAt(parseErrorAt("setter should have exactly one param", paramsAt))
	case params[0].Rest:
		p.recoverAt(parseErrorAt("Setter cannot use rest params", params[0].Sp.Start))
	}
}

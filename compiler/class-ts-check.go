package compiler

// class-ts-check.go ports the class checks oxc's semantic pass runs on a
// TypeScript class (oxc_semantic checker/typescript.rs check_class and
// check_method_definition). They need the members the parser erases:
// overload signatures, abstract and declare members, index signatures.

// tsMemberKind classifies a class element for the TypeScript class checks.
type tsMemberKind uint8

const (
	// tsOther is an index signature or a static block.
	tsOther tsMemberKind = iota
	// tsMethod is a method, accessor or constructor, with or without a body.
	tsMethod
	// tsProperty is a field.
	tsProperty
)

// tsSig classifies a bodiless method for the TypeScript class checks.
type tsSig uint8

const (
	// sigNone is a member that is no bare signature: it has a body, is
	// abstract, or is not a method.
	sigNone tsSig = iota
	// sigOverload is a bodiless method, constructor or optional-free
	// signature that needs an implementation after it.
	sigOverload
	// sigAccessor is a bodiless getter or setter that is not abstract.
	sigAccessor
)

// methodSig classifies a method: bodyless reports no body, accessor a
// getter or setter, abstract and optional their modifiers. An optional
// method needs no implementation; an optional accessor still needs a body.
func methodSig(bodyless, accessor, abstract, optional bool) tsSig {
	switch {
	case !bodyless || abstract:
		return sigNone
	case accessor:
		return sigAccessor
	case optional:
		return sigNone
	}
	return sigOverload
}

// tsMember is what the TypeScript class checks know of one class element.
type tsMember struct {
	// kind classifies the element.
	kind tsMemberKind
	// sig classifies a bodiless method.
	sig tsSig
	// abstract reports the abstract modifier.
	abstract bool
	// ctor reports a constructor.
	ctor bool
	// named reports whether the key has a static name (oxc's static_name):
	// an identifier, a string, number or null literal, or a template with
	// no substitutions or a regular expression, computed or not. A private
	// name has none.
	named bool
	// name is the static name when named.
	name string
	// keyAt is where the key starts.
	keyAt uint32
}

// classTSError returns the first error oxc's semantic pass reports for a
// TypeScript class with members, or nil. abstract reports an abstract
// class and ambient a class in an ambient context.
func classTSError(members []tsMember, abstract, ambient bool) *CompileError {
	// Only an abstract class has abstract members.
	if !abstract {
		for _, m := range members {
			if m.abstract {
				what := "methods"
				if m.kind == tsProperty {
					what = "properties"
				}
				return parseErrorAt("Abstract "+what+" can only appear within an abstract class.", m.keyAt)
			}
		}
	}

	// Outside ambient code, each overload signature is followed by another
	// with the same name or by the implementation. A run of signatures with
	// no static name reports only its last. A bodiless accessor is left to
	// the accessor check below, as the reference reports it.
	if !ambient {
		group := false
		for i, a := range members {
			if a.sig != sigOverload {
				group = false
				continue
			}
			if i+1 < len(members) && members[i+1].kind == tsMethod &&
				members[i+1].named == a.named && members[i+1].name == a.name {
				group = true
				continue
			}
			if a.named || group {
				if a.ctor {
					return parseErrorAt("Constructor implementation is missing.", a.keyAt)
				}
				return parseErrorAt("Function implementation is missing or not immediately following the declaration.", a.keyAt)
			}
			group = false
		}
	}

	// An accessor needs a body unless it is abstract or ambient.
	if ambient {
		return nil
	}
	for _, m := range members {
		if m.sig == sigAccessor {
			return parseErrorAt("Getters and setters must have an implementation.", m.keyAt)
		}
	}
	return nil
}

// staticKeyName returns the static name of computed key e, as oxc's
// PropertyKey::static_name gives it, and whether it has one.
func staticKeyName(e Expr) (string, bool) {
	switch k := unwrapParens(e).(type) {
	case *StrLit:
		return k.Val, true
	case *NumLit:
		return NumToString(k.Val), true
	case *BigIntLit:
		return k.Val.String(), true
	case *NullLit:
		return "null", true
	case *RegExpLit:
		return "/" + k.Pattern + "/" + k.Flags, true
	case *TemplateExpr:
		if len(k.Exprs) == 0 && (len(k.QuasisValid) == 0 || k.QuasisValid[0]) {
			return k.Quasis[0], true
		}
	}
	return "", false
}

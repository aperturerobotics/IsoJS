package compiler

import "strings"

// cover-target.go ports oxc's cover grammar (oxc_parser js/grammar.rs),
// which turns an expression the parser has read into an assignment target
// where an assignment operator, an update operator or a for-in or for-of
// head shows it is one. oxc reports what it cannot convert there, during
// the parse: some errors stop the parse, others are recorded and the parse
// goes on, so a later lexical error still comes first.

// coverAssign converts the left side of an assignment with operator op.
// A parenthesized pattern and a pattern with a compound operator are
// recoverable errors; oxc drops parentheses, so the target inside them is
// converted.
func (p *parser) coverAssign(left Expr, op string) {
	// Record a parenthesized pattern and a pattern with a compound operator.
	inner := unwrapParens(left)
	_, arr := inner.(*ArrayExpr)
	_, obj := inner.(*ObjectExpr)
	if (arr || obj) && inner != left {
		p.recoverAt(p.invalidAssignment(left.Span()))
	}
	if (arr || obj) && op != "=" {
		p.recoverAt(parseErrorAt("Invalid left-hand side in assignment", inner.Span().Start))
	}

	// Convert the target inside the parentheses.
	p.coverTarget(left, false)
}

// coverTarget converts e to an assignment target. simple requires a simple
// target, an identifier or member, as an update operand does; otherwise an
// array or object literal converts to a pattern.
func (p *parser) coverTarget(e Expr, simple bool) {
	switch t := unwrapParens(e).(type) {
	case *IdentExpr, *MemberExpr:
	case *ArrayExpr:
		if simple {
			p.fail(p.invalidAssignment(t.Sp).Message, t.Sp.Start)
			return
		}
		p.coverArray(t)
	case *ObjectExpr:
		if simple {
			p.fail(p.invalidAssignment(t.Sp).Message, t.Sp.Start)
			return
		}
		p.coverObject(t)
	default:
		sp := t.Span()
		if fn, ok := t.(*FuncExpr); ok && fn.Method {
			sp.Start = fn.ParamsAt
		}
		p.fail(p.invalidAssignment(sp).Message, sp.Start)
	}
}

// coverArray converts an array literal to a pattern: only the last element
// may be a spread, whose argument is an identifier, member or pattern and
// which no comma follows.
func (p *parser) coverArray(a *ArrayExpr) {
	for i, el := range a.Elems {
		sp, spread := el.(*SpreadExpr)
		switch {
		case el == nil:
			continue
		case !spread:
			p.coverElement(el)
		case i != len(a.Elems)-1:
			p.fail("Spread must be last element", sp.Sp.Start)
		default:
			switch unwrapParens(sp.Arg).(type) {
			case *IdentExpr, *MemberExpr, *ArrayExpr, *ObjectExpr:
			default:
				p.recoverAt(parseErrorAt("Invalid rest element target in destructuring assignment", sp.Arg.Span().Start))
			}
			p.restComma(a.SpreadComma)
			p.coverTarget(sp.Arg, false)
		}
		if p.err != nil {
			return
		}
	}
}

// coverObject converts an object literal to a pattern: only the last
// property may be a spread, whose argument is an identifier or member and
// which no comma follows. A shorthand property is already a target.
func (p *parser) coverObject(o *ObjectExpr) {
	for i := range o.Props {
		pr := &o.Props[i]
		switch {
		case pr.Kind != ObjPropSpread:
			if !pr.Shorthand {
				p.coverElement(pr.Value)
			}
		case i != len(o.Props)-1:
			p.fail("Spread must be last element", pr.Sp.Start)
		default:
			switch unwrapParens(pr.Value).(type) {
			case *IdentExpr, *MemberExpr:
			default:
				p.recoverAt(parseErrorAt("Invalid rest element target in destructuring assignment", pr.Value.Span().Start))
			}
			p.restComma(o.SpreadComma)
			p.coverTarget(pr.Value, false)
		}
		if p.err != nil {
			return
		}
	}
}

// coverElement converts a pattern element, which may carry a default. The
// target of a default was converted when its assignment was read; a
// compound operator there is a recoverable error.
func (p *parser) coverElement(e Expr) {
	if a, ok := e.(*AssignExpr); ok {
		if a.Op != "=" {
			p.recoverAt(parseErrorAt("Only '=' operator can be used for specifying default value", a.Sp.Start))
		}
		return
	}
	p.coverTarget(e, false)
}

// restComma records a comma after a pattern's last element, a rest, which
// oxc parses past.
func (p *parser) restComma(sc *SpreadComma) {
	if sc != nil && sc.Trailing {
		p.recoverAt(parseErrorAt("Comma is not permitted after the rest element", sc.Comma))
	}
}

// invalidAssignment is the reference's error for an expression in span
// that is no assignment target: it names optional chaining when the
// expression's text has one.
func (p *parser) invalidAssignment(sp Span) *CompileError {
	if strings.Contains(p.lex.src[sp.Start:sp.End], "?.") {
		return parseErrorAt("Optional chaining cannot appear in left-hand side", sp.Start)
	}
	return parseErrorAt("Assigning to rvalue", sp.Start)
}

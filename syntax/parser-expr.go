package syntax

import "strconv"

func (p *Parser) parseExpr() Expr {
	// Parse comma-separated sequence expression.
	first := p.parseAssignExpr()
	if first == nil || p.cur.Kind != TokComma {
		return first
	}
	exprs := []Expr{first}
	for p.cur.Kind == TokComma && p.err == nil {
		p.next()
		exprs = append(exprs, p.parseAssignExpr())
	}
	end := first.GetSpan().End
	if last := exprs[len(exprs)-1]; last != nil {
		end = last.GetSpan().End
	}
	return &SeqExpr{Exprs: exprs, Span: Span{Start: first.GetSpan().Start, End: end}}
}

func (p *Parser) parseAssignExpr() Expr {
	// Guard recursion depth and handle yield, arrow functions, conditional, and assignments.
	if !p.enterDepth() {
		return nil
	}
	defer p.leaveDepth()

	// Parse a yield expression when inside a generator.
	if p.cur.Kind == TokYield && p.inGen > 0 {
		return p.parseYieldExpr()
	}

	// Check for single-param or parenthesized arrow functions.
	if arrow, ok := p.tryParseArrow(); ok {
		return arrow
	}

	// Parse the conditional expression and return it unless an assignment operator follows.
	left := p.parseCondExpr()
	if left == nil || !p.cur.Kind.IsAssignOp() {
		return left
	}

	// Parse the right operand and compute the end of the assignment span.
	op := p.next().Kind
	right := p.parseAssignExpr()
	end := left.GetSpan().End
	if right != nil {
		end = right.GetSpan().End
	}

	// Convert array/object literal LHS into a destructuring pattern for plain '='.
	if op == TokAssign {
		if pat, ok := exprToAssignPat(left); ok {
			return &AssignExpr{Op: op, LeftPat: pat, Right: right, Span: Span{Start: left.GetSpan().Start, End: end}}
		}
	}
	return &AssignExpr{Op: op, Left: left, Right: right, Span: Span{Start: left.GetSpan().Start, End: end}}
}

func (p *Parser) parseYieldExpr() Expr {
	// Parse "yield [expr]" or "yield* expr".
	start := p.expect(TokYield).Span.Start
	if p.cur.LineBreak || p.cur.Kind == TokSemi || p.cur.Kind == TokRBrace || p.cur.Kind == TokRParen || p.cur.Kind == TokRBracket || p.cur.Kind == TokComma ||
		p.cur.Kind == TokColon || p.cur.Kind == TokEOF {
		return &YieldExpr{Span: Span{Start: start, End: p.cur.Span.Start}}
	}
	delegate := false
	if p.cur.Kind == TokStar {
		delegate = true
		p.next()
	}
	arg := p.parseAssignExpr()
	end := start
	if arg != nil {
		end = arg.GetSpan().End
	}
	return &YieldExpr{Arg: arg, Delegate: delegate, Span: Span{Start: start, End: end}}
}

func (p *Parser) tryParseArrow() (*ArrowFuncExpr, bool) {
	// Detect "async? x => ...", "async? (params) => ...", or "<T>(params) => ...".
	isAsync := false
	savedPos := p.lex.Pos()
	savedCur := p.cur
	savedPeek := p.peek
	savedHasPeek := p.hasPeek
	savedErr, savedLexErr, savedLexErrPos := p.err, p.lex.err, p.lex.errPos

	// Build a closure that rewinds the lexer and parser to the saved state.
	restore := func() {
		// Reinstate each saved parser field, including any speculative lexer error.
		p.lex.SetPos(savedPos)
		p.cur = savedCur
		p.peek = savedPeek
		p.hasPeek = savedHasPeek
		p.err, p.lex.err, p.lex.errPos = savedErr, savedLexErr, savedLexErrPos
	}

	// Detect an async prefix before the parameters.
	start := p.cur.Span.Start
	if p.isIdentWord("async") && !p.peekTok().LineBreak {
		pk := p.peekTok().Kind
		if pk == TokLParen || pk == TokIdent || pk == TokAwait || pk == TokYield || (p.opts.TypeScript && pk == TokLt) {
			isAsync = true
			p.next()
		}
	}

	// Single identifier parameter: "x => ..."
	if (p.cur.Kind == TokIdent || p.cur.Kind == TokAwait || p.cur.Kind == TokYield) && p.peekTok().Kind == TokArrow && !p.peekTok().LineBreak {
		idTok := p.next()
		p.next() // consume '=>'
		params := []Param{{Pat: &IdentPat{Name: idTok.Value, SymbolID: NoSymbol, Span: idTok.Span}, Span: idTok.Span}}
		return p.parseArrowBody(start, isAsync, params), true
	}

	// Optional TS type parameters before '(': "<T>(x: T) => ..."
	if p.opts.TypeScript && p.cur.Kind == TokLt {
		p.skipTSTypeParams()
		if p.cur.Kind != TokLParen {
			restore()
			return nil, false
		}
	}

	// Parenthesized parameter list: "(...) [: RetType] => ..."
	if p.cur.Kind == TokLParen {
		if !p.looksLikeArrowParams() {
			restore()
			return nil, false
		}
		params := p.parseParamList(false)
		if p.err != nil {
			restore()
			return nil, false
		}
		if p.opts.TypeScript && p.cur.Kind == TokColon {
			p.next()
			p.skipTSType()
		}
		if p.cur.Kind != TokArrow || p.cur.LineBreak {
			restore()
			return nil, false
		}
		p.next() // consume '=>'
		return p.parseArrowBody(start, isAsync, params), true
	}

	// No arrow function matched, so rewind and report failure.
	restore()
	return nil, false
}

func (p *Parser) looksLikeArrowParams() bool {
	// Quick balanced scan to check whether "(...)" is followed by "=>" or ": Type =>".
	savedPos := p.lex.Pos()
	savedCur := p.cur
	savedPeek := p.peek
	savedHasPeek := p.hasPeek
	savedErr, savedLexErr, savedLexErrPos := p.err, p.lex.err, p.lex.errPos
	defer func() {
		// A failed lookahead must not leave its errors for the real parse.
		p.lex.SetPos(savedPos)
		p.cur = savedCur
		p.peek = savedPeek
		p.hasPeek = savedHasPeek
		p.err, p.lex.err, p.lex.errPos = savedErr, savedLexErr, savedLexErrPos
	}()

	// Skip the parenthesized parameters and an optional TypeScript return type annotation.
	p.skipBalanced(TokLParen, TokRParen)
	if p.opts.TypeScript && p.cur.Kind == TokColon {
		p.next()
		p.skipTSType()
	}
	return p.cur.Kind == TokArrow && !p.cur.LineBreak
}

func (p *Parser) parseArrowBody(start uint32, isAsync bool, params []Param) *ArrowFuncExpr {
	// Parse block body or concise expression body for an arrow function.
	p.inFunc++
	if isAsync {
		p.inAsync++
	}

	// Parse either a block body or a concise expression body.
	var block *BlockStmt
	var bodyExpr Expr
	var end uint32
	isExpr := false
	if p.cur.Kind == TokLBrace {
		block = p.parseBlockStmt()
		end = block.Span.End
	} else {
		isExpr = true
		bodyExpr = p.parseAssignExpr()
		if bodyExpr != nil {
			end = bodyExpr.GetSpan().End
		}
	}

	// Close the function context and build the arrow node.
	if isAsync {
		p.inAsync--
	}
	p.inFunc--
	return &ArrowFuncExpr{
		Params:     params,
		BodyBlock:  block,
		BodyExpr:   bodyExpr,
		Async:      isAsync,
		Expression: isExpr,
		Span:       Span{Start: start, End: end},
	}
}

func (p *Parser) parseCondExpr() Expr {
	// Parse ternary conditional "test ? cons : alt".
	test := p.parseBinaryExpr(1)
	if test == nil || p.cur.Kind != TokQuestion {
		return test
	}

	// Parse the consequent with the in operator allowed.
	p.next()
	savedNoIn := p.noIn
	p.noIn = false
	cons := p.parseAssignExpr()
	p.noIn = savedNoIn
	p.expect(TokColon)

	// Parse the alternate and compute the end of the span.
	alt := p.parseAssignExpr()
	end := test.GetSpan().End
	if alt != nil {
		end = alt.GetSpan().End
	}
	return &CondExpr{Test: test, Consequent: cons, Alternate: alt, Span: Span{Start: test.GetSpan().Start, End: end}}
}

func (p *Parser) parseBinaryExpr(minPrec int) Expr {
	// Precedence-climbing parser for logical, bitwise, relational, and arithmetic binary operators.
	left := p.parseUnaryExpr()
	for p.err == nil {
		// Handle TypeScript "expr as Type" and "expr satisfies Type".
		if p.opts.TypeScript && !p.cur.LineBreak && (p.isIdentWord("as") || p.isIdentWord("satisfies")) && minPrec <= 7 {
			isAs := p.isIdentWord("as")
			p.next()
			p.skipTSType()
			span := Span{Start: left.GetSpan().Start, End: p.cur.Span.Start}
			if isAs {
				left = &TSAsExpr{Expr: left, Span: span}
			} else {
				left = &TSSatisfiesExpr{Expr: left, Span: span}
			}
			continue
		}

		prec, rightAssoc := binaryPrec(p.cur.Kind, p.noIn)
		if prec < minPrec {
			break
		}
		op := p.next().Kind
		nextMin := prec + 1
		if rightAssoc {
			nextMin = prec
		}
		right := p.parseBinaryExpr(nextMin)
		end := left.GetSpan().End
		if right != nil {
			end = right.GetSpan().End
		}
		span := Span{Start: left.GetSpan().Start, End: end}
		if op == TokAmpAmp || op == TokPipePipe || op == TokQuestionQ {
			left = &LogicalExpr{Op: op, Left: left, Right: right, Span: span}
		} else {
			left = &BinaryExpr{Op: op, Left: left, Right: right, Span: span}
		}
	}
	return left
}

func binaryPrec(kind TokenKind, noIn bool) (int, bool) {
	// Return precedence level (1..11) and right-associativity flag.
	switch kind {
	case TokQuestionQ:
		return 1, false
	case TokPipePipe:
		return 2, false
	case TokAmpAmp:
		return 3, false
	case TokPipe:
		return 4, false
	case TokCaret:
		return 5, false
	case TokAmp:
		return 6, false
	case TokEqEq, TokBangEq, TokEqEqEq, TokBangEqEq:
		return 7, false
	case TokLt, TokLtEq, TokGt, TokGtEq, TokInstanceof:
		return 8, false
	case TokIn:
		if noIn {
			return 0, false
		}
		return 8, false
	case TokLtLt, TokGtGt, TokGtGtGt:
		return 9, false
	case TokPlus, TokMinus:
		return 10, false
	case TokStar, TokSlash, TokPercent:
		return 11, false
	case TokStarStar:
		return 12, true
	default:
		return 0, false
	}
}

func (p *Parser) parseUnaryExpr() Expr {
	// Parse prefix unary operators, prefix update (++ / --), and await.
	switch p.cur.Kind {
	case TokDelete, TokVoid, TokTypeof, TokPlus, TokMinus, TokTilde, TokBang:
		tok := p.next()
		arg := p.parseUnaryExpr()
		end := tok.Span.End
		if arg != nil {
			end = arg.GetSpan().End
		}
		return &UnaryExpr{Op: tok.Kind, Arg: arg, Span: Span{Start: tok.Span.Start, End: end}}
	case TokPlusPlus, TokMinusMinus:
		tok := p.next()
		arg := p.parseUnaryExpr()
		end := tok.Span.End
		if arg != nil {
			end = arg.GetSpan().End
		}
		return &UpdateExpr{Op: tok.Kind, Arg: arg, Prefix: true, Span: Span{Start: tok.Span.Start, End: end}}
	case TokAwait:
		if p.inAsync > 0 || p.inFunc == 0 {
			tok := p.next()
			arg := p.parseUnaryExpr()
			end := tok.Span.End
			if arg != nil {
				end = arg.GetSpan().End
			}
			return &AwaitExpr{Arg: arg, Span: Span{Start: tok.Span.Start, End: end}}
		}
	}
	return p.parseUpdateExpr()
}

func (p *Parser) parseUpdateExpr() Expr {
	// Parse left-hand side expression followed by optional postfix ++ / --.
	expr := p.parseLeftHandSideExpr()
	if expr != nil && !p.cur.LineBreak && (p.cur.Kind == TokPlusPlus || p.cur.Kind == TokMinusMinus) {
		tok := p.next()
		return &UpdateExpr{Op: tok.Kind, Arg: expr, Prefix: false, Span: Span{Start: expr.GetSpan().Start, End: tok.Span.End}}
	}
	return expr
}

func (p *Parser) parseLeftHandSideExpr() Expr {
	// Parse primary/new expression and chain member accesses, calls, optional chains, and templates.
	var expr Expr
	if p.cur.Kind == TokNew {
		expr = p.parseNewExpr()
	} else {
		expr = p.parsePrimaryExpr()
	}
	if expr == nil {
		return nil
	}
	return p.parsePostfixChain(expr, true)
}

func (p *Parser) parseNewExpr() Expr {
	// Parse "new.target" or "new Callee(args...)".
	start := p.expect(TokNew).Span.Start
	if p.cur.Kind == TokDot {
		p.next()
		prop := p.next()
		return &MetaPropExpr{Meta: "new", Prop: prop.Value, Span: Span{Start: start, End: prop.Span.End}}
	}

	// Parse the callee and its member chain.
	var callee Expr
	if p.cur.Kind == TokNew {
		callee = p.parseNewExpr()
	} else {
		callee = p.parsePrimaryExpr()
	}
	callee = p.parsePostfixChain(callee, false)

	// Parse the optional argument list.
	var args []Expr
	end := start
	if callee != nil {
		end = callee.GetSpan().End
	}
	if p.cur.Kind == TokLParen {
		args, end = p.parseCallArgs()
	}
	return &NewExpr{Callee: callee, Args: args, Span: Span{Start: start, End: end}}
}

func (p *Parser) parsePostfixChain(expr Expr, allowCall bool) Expr {
	// Attach member accesses, calls, optional chaining, tagged templates, and TS non-null assertions.
	inChain := false
	for p.err == nil {
		switch p.cur.Kind {
		case TokDot:
			p.next()
			propTok := p.next()
			isPriv := propTok.Kind == TokPrivateIdent
			var prop Expr
			if isPriv {
				prop = &PrivateIdentExpr{Name: propTok.Value, Span: propTok.Span}
			} else {
				prop = &IdentExpr{Name: propTok.Value, SymbolID: NoSymbol, Span: propTok.Span}
			}
			expr = &MemberExpr{
				Object:   expr,
				Prop:     prop,
				PropName: propTok.Value,
				Private:  isPriv,
				Span:     Span{Start: expr.GetSpan().Start, End: propTok.Span.End},
			}
		case TokLBracket:
			p.next()
			prop := p.parseExpr()
			end := p.expect(TokRBracket).Span.End
			expr = &MemberExpr{
				Object:   expr,
				Prop:     prop,
				Computed: true,
				Span:     Span{Start: expr.GetSpan().Start, End: end},
			}
		case TokQDot:
			inChain = true
			p.next()
			if p.cur.Kind == TokLBracket {
				p.next()
				prop := p.parseExpr()
				end := p.expect(TokRBracket).Span.End
				expr = &MemberExpr{
					Object:   expr,
					Prop:     prop,
					Computed: true,
					Optional: true,
					Span:     Span{Start: expr.GetSpan().Start, End: end},
				}
			} else if p.cur.Kind == TokLParen && allowCall {
				args, end := p.parseCallArgs()
				expr = &CallExpr{
					Callee:   expr,
					Args:     args,
					Optional: true,
					Span:     Span{Start: expr.GetSpan().Start, End: end},
				}
			} else {
				propTok := p.next()
				isPriv := propTok.Kind == TokPrivateIdent
				var prop Expr
				if isPriv {
					prop = &PrivateIdentExpr{Name: propTok.Value, Span: propTok.Span}
				} else {
					prop = &IdentExpr{Name: propTok.Value, SymbolID: NoSymbol, Span: propTok.Span}
				}
				expr = &MemberExpr{
					Object:   expr,
					Prop:     prop,
					PropName: propTok.Value,
					Optional: true,
					Private:  isPriv,
					Span:     Span{Start: expr.GetSpan().Start, End: propTok.Span.End},
				}
			}
		case TokLParen:
			if !allowCall {
				goto done
			}
			args, end := p.parseCallArgs()
			expr = &CallExpr{Callee: expr, Args: args, Span: Span{Start: expr.GetSpan().Start, End: end}}
		case TokNoSubTemplate, TokTemplateHead:
			quasi := p.parseTemplateLit()
			expr = &TaggedTemplateExpr{Tag: expr, Quasi: quasi, Span: Span{Start: expr.GetSpan().Start, End: quasi.Span.End}}
		case TokBang:
			if p.opts.TypeScript && !p.cur.LineBreak {
				tok := p.next()
				expr = &TSNonNullExpr{Expr: expr, Span: Span{Start: expr.GetSpan().Start, End: tok.Span.End}}
				continue
			}
			goto done
		case TokLt:
			if p.opts.TypeScript && p.looksLikeCallTypeArgs() {
				p.skipTSTypeArgs()
				expr = &TSInstantiationExpr{Expr: expr, Span: Span{Start: expr.GetSpan().Start, End: p.cur.Span.Start}}
				continue
			}
			goto done
		default:
			goto done
		}
	}
done:
	if inChain {
		return &ChainExpr{Expr: expr, Span: expr.GetSpan()}
	}
	return expr
}

func (p *Parser) looksLikeCallTypeArgs() bool {
	// Speculatively check if "<...>" is followed by "(" or template literal.
	savedPos := p.lex.Pos()
	savedCur := p.cur
	savedPeek := p.peek
	savedHasPeek := p.hasPeek
	savedErr, savedLexErr, savedLexErrPos := p.err, p.lex.err, p.lex.errPos
	defer func() {
		// A failed lookahead must not leave its errors for the real parse.
		p.lex.SetPos(savedPos)
		p.cur = savedCur
		p.peek = savedPeek
		p.hasPeek = savedHasPeek
		p.err, p.lex.err, p.lex.errPos = savedErr, savedLexErr, savedLexErrPos
	}()
	p.skipTSTypeArgs()
	return p.cur.Kind == TokLParen || p.cur.Kind == TokNoSubTemplate || p.cur.Kind == TokTemplateHead
}

func (p *Parser) parseCallArgs() ([]Expr, uint32) {
	// Parse "(arg1, ...arg2, )".
	p.expect(TokLParen)
	var args []Expr
	for p.cur.Kind != TokRParen && p.cur.Kind != TokEOF && p.err == nil {
		if p.cur.Kind == TokDotDotDot {
			start := p.next().Span.Start
			arg := p.parseAssignExpr()
			end := start
			if arg != nil {
				end = arg.GetSpan().End
			}
			args = append(args, &SpreadExpr{Arg: arg, Span: Span{Start: start, End: end}})
		} else {
			args = append(args, p.parseAssignExpr())
		}
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	end := p.expect(TokRParen).Span.End
	return args, end
}

func (p *Parser) parsePrimaryExpr() Expr {
	// Parse literals, identifiers, parenthesized expressions, arrays, objects, functions, classes, and regexes.
	switch p.cur.Kind {
	case TokIdent, TokAwait, TokYield:
		// Handle "async function(...) { ... }" expression.
		if p.isIdentWord("async") && p.peekTok().Kind == TokFunction && !p.peekTok().LineBreak {
			p.next()
			return &FuncExpr{Func: p.parseFuncNode(true, true, false)}
		}
		tok := p.next()
		return &IdentExpr{Name: tok.Value, SymbolID: NoSymbol, Span: tok.Span}
	case TokPrivateIdent:
		tok := p.next()
		return &PrivateIdentExpr{Name: tok.Value, Span: tok.Span}
	case TokNull:
		return &NullLit{Span: p.next().Span}
	case TokTrue:
		return &BoolLit{Value: true, Span: p.next().Span}
	case TokFalse:
		return &BoolLit{Value: false, Span: p.next().Span}
	case TokThis:
		return &ThisExpr{Span: p.next().Span}
	case TokSuper:
		return &SuperExpr{Span: p.next().Span}
	case TokNumber:
		tok := p.next()
		val, err := ParseNumber(tok.Raw)
		if err != nil {
			p.fail(err.Error(), tok.Span.Start)
		}
		return &NumLit{Value: val, Raw: tok.Raw, Span: tok.Span}
	case TokBigInt:
		tok := p.next()
		val, err := ParseBigInt(tok.Raw)
		if err != nil {
			p.fail(err.Error(), tok.Span.Start)
		}
		return &BigIntLit{Value: val, Raw: tok.Raw, Span: tok.Span}
	case TokString:
		tok := p.next()
		return &StrLit{Value: tok.Value, Raw: tok.Raw, Span: tok.Span}
	case TokSlash, TokSlashAssign:
		// Context-sensitive regex literal rescanning.
		tok := p.lex.RescanRegex(int(p.cur.Span.Start), p.cur.LineBreak)
		p.hasPeek = false
		p.cur = p.lex.Next()
		if msg, off, ok := p.lex.Err(); ok {
			p.fail(msg, off)
		}
		return &RegExpLit{Pattern: tok.RegexPat, Flags: tok.RegexFlag, Span: tok.Span}
	case TokNoSubTemplate, TokTemplateHead:
		return p.parseTemplateLit()
	case TokLParen:
		start := p.next().Span.Start
		inner := p.parseExpr()
		end := p.expect(TokRParen).Span.End
		return &ParenExpr{Expr: inner, Span: Span{Start: start, End: end}}
	case TokLBracket:
		return p.parseArrayExpr()
	case TokLBrace:
		return p.parseObjectExpr()
	case TokFunction:
		return &FuncExpr{Func: p.parseFuncNode(false, true, false)}
	case TokClass:
		return &ClassExpr{Class: p.parseClassNode(true, false, false, false)}
	case TokImport:
		tok := p.next()
		if p.cur.Kind == TokDot {
			p.next()
			prop := p.next()
			return &MetaPropExpr{Meta: "import", Prop: prop.Value, Span: Span{Start: tok.Span.Start, End: prop.Span.End}}
		}
		return &IdentExpr{Name: "import", SymbolID: NoSymbol, Span: tok.Span}
	default:
		p.failCur("Unexpected token " + strconv.Quote(p.cur.Raw))
		p.next()
		return nil
	}
}

func (p *Parser) parseTemplateLit() *TemplateLit {
	// Parse template literal quasis and interpolated expressions.
	start := p.cur.Span.Start
	tok := p.next()
	quasis := make([]TemplateElem, 0, 2)
	exprs := make([]Expr, 0, 1)

	// Record the head element of the template.
	quasis = append(quasis, TemplateElem{
		Cooked:    tok.Value,
		HasCooked: !tok.HasOctal,
		Raw:       tok.RawValue,
		Tail:      tok.Kind == TokNoSubTemplate,
		Span:      tok.Span,
	})
	end := tok.Span.End

	// Parse each substitution and the template element that follows it.
	for tok.Kind == TokTemplateHead || tok.Kind == TokTemplateMid {
		exprs = append(exprs, p.parseExpr())
		if p.cur.Kind != TokRBrace {
			p.failCur("Unterminated template expression")
			break
		}
		braceStart := int(p.cur.Span.Start)
		p.hasPeek = false
		tok = p.lex.ScanTemplateContinuation(braceStart)
		p.cur = p.lex.Next()
		if msg, off, ok := p.lex.Err(); ok {
			p.fail(msg, off)
			break
		}
		quasis = append(quasis, TemplateElem{
			Cooked:    tok.Value,
			HasCooked: !tok.HasOctal,
			Raw:       tok.RawValue,
			Tail:      tok.Kind == TokTemplateTail,
			Span:      tok.Span,
		})
		end = tok.Span.End
	}
	return &TemplateLit{Quasis: quasis, Exprs: exprs, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseArrayExpr() Expr {
	// Parse "[elem, , ...spread]".
	start := p.expect(TokLBracket).Span.Start
	var elems []Expr
	for p.cur.Kind != TokRBracket && p.cur.Kind != TokEOF && p.err == nil {
		if p.cur.Kind == TokComma {
			elems = append(elems, nil) // elision hole
			p.next()
			continue
		}
		if p.cur.Kind == TokDotDotDot {
			sStart := p.next().Span.Start
			arg := p.parseAssignExpr()
			sEnd := sStart
			if arg != nil {
				sEnd = arg.GetSpan().End
			}
			elems = append(elems, &SpreadExpr{Arg: arg, Span: Span{Start: sStart, End: sEnd}})
		} else {
			elems = append(elems, p.parseAssignExpr())
		}
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	end := p.expect(TokRBracket).Span.End
	return &ArrayExpr{Elems: elems, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseObjectExpr() Expr {
	// Parse "{ key: val, shorthand, method() {}, get x() {}, ...spread }".
	start := p.expect(TokLBrace).Span.Start
	var props []ObjectProp
	for p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && p.err == nil {
		pStart := p.cur.Span.Start
		if p.cur.Kind == TokDotDotDot {
			p.next()
			arg := p.parseAssignExpr()
			end := pStart
			if arg != nil {
				end = arg.GetSpan().End
			}
			props = append(props, ObjectProp{Kind: PropSpread, Value: arg, Span: Span{Start: pStart, End: end}})
		} else {
			props = append(props, p.parseObjectProp(pStart))
		}
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	end := p.expect(TokRBrace).Span.End
	return &ObjectExpr{Props: props, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseObjectProp(start uint32) ObjectProp {
	// Parse a single object property, method, getter, setter, or shorthand binding.
	isAsync := false
	isGen := false
	kind := PropInit
	if p.isIdentWord("async") && !p.peekTok().LineBreak && p.peekTok().Kind != TokColon && p.peekTok().Kind != TokComma && p.peekTok().Kind != TokRBrace &&
		p.peekTok().Kind != TokLParen && p.peekTok().Kind != TokAssign {
		isAsync = true
		p.next()
	}
	if p.cur.Kind == TokStar {
		isGen = true
		p.next()
	}
	if !isAsync && !isGen && (p.isIdentWord("get") || p.isIdentWord("set")) {
		pk := p.peekTok().Kind
		if pk != TokColon && pk != TokComma && pk != TokRBrace && pk != TokLParen && pk != TokAssign {
			if p.isIdentWord("get") {
				kind = PropGet
			} else {
				kind = PropSet
			}
			p.next()
		}
	}

	// Parse the key and build a method or key-value property.
	key, computed, _ := p.parsePropKey()
	if p.cur.Kind == TokLParen || isAsync || isGen || kind == PropGet || kind == PropSet {
		if kind == PropInit {
			kind = PropMethod
		}
		fn := p.parseFuncNode(isAsync, true, true)
		fn.Generator = isGen
		fn.Span.Start = start
		return ObjectProp{
			Kind:     kind,
			Key:      key,
			Value:    &FuncExpr{Func: fn},
			Computed: computed,
			Span:     Span{Start: start, End: fn.Span.End},
		}
	}
	if p.cur.Kind == TokColon {
		p.next()
		val := p.parseAssignExpr()
		end := key.GetSpan().End
		if val != nil {
			end = val.GetSpan().End
		}
		return ObjectProp{Kind: PropInit, Key: key, Value: val, Computed: computed, Span: Span{Start: start, End: end}}
	}

	// Shorthand property (possibly with default value in cover object destructuring pattern).
	var val Expr = key
	end := key.GetSpan().End
	if p.cur.Kind == TokAssign {
		p.next()
		def := p.parseAssignExpr()
		if def != nil {
			end = def.GetSpan().End
		}
		val = &AssignExpr{Op: TokAssign, Left: key, Right: def, Span: Span{Start: start, End: end}}
	}
	return ObjectProp{Kind: PropInit, Key: key, Value: val, Shorthand: true, Span: Span{Start: start, End: end}}
}

func (p *Parser) parsePropKey() (Expr, bool, bool) {
	// Parse computed "[expr]", private "#name", string, number, or identifier/keyword key.
	if p.cur.Kind == TokLBracket {
		at := p.next().Span
		k := p.parseAssignExpr()
		if k == nil {
			// The parse has failed; the callers still read a key's span.
			k = &IdentExpr{SymbolID: NoSymbol, Span: at}
		}
		p.expect(TokRBracket)
		return k, true, false
	}
	if p.cur.Kind == TokPrivateIdent {
		tok := p.next()
		return &PrivateIdentExpr{Name: tok.Value, Span: tok.Span}, false, true
	}
	if p.cur.Kind == TokString {
		tok := p.next()
		return &StrLit{Value: tok.Value, Raw: tok.Raw, Span: tok.Span}, false, false
	}
	if p.cur.Kind == TokNumber {
		tok := p.next()
		v, _ := ParseNumber(tok.Raw)
		return &NumLit{Value: v, Raw: tok.Raw, Span: tok.Span}, false, false
	}
	tok := p.next()
	return &IdentExpr{Name: tok.Value, SymbolID: NoSymbol, Span: tok.Span}, false, false
}

// ---------- Binding & Assignment Patterns ----------

func (p *Parser) parseBindingPat() Pat {
	// Parse identifier, array destructuring, or object destructuring binding pattern.
	switch p.cur.Kind {
	case TokLBracket:
		return p.parseArrayPat()
	case TokLBrace:
		return p.parseObjectPat()
	default:
		tok := p.next()
		return &IdentPat{Name: tok.Value, SymbolID: NoSymbol, Span: tok.Span}
	}
}

func (p *Parser) parseArrayPat() Pat {
	// Parse "[a, , b = 1, ...rest]".
	start := p.expect(TokLBracket).Span.Start
	var elems []Pat
	var rest *RestPat
	for p.cur.Kind != TokRBracket && p.cur.Kind != TokEOF && p.err == nil {
		if p.cur.Kind == TokComma {
			elems = append(elems, nil)
			p.next()
			continue
		}
		if p.cur.Kind == TokDotDotDot {
			rStart := p.next().Span.Start
			arg := p.parseBindingPat()
			rest = &RestPat{Arg: arg, Span: Span{Start: rStart, End: arg.GetSpan().End}}
			if p.cur.Kind == TokComma {
				p.next()
			}
			break
		}
		el := p.parseBindingPat()
		if p.cur.Kind == TokAssign {
			p.next()
			def := p.parseAssignExpr()
			end := el.GetSpan().End
			if def != nil {
				end = def.GetSpan().End
			}
			el = &AssignPat{Left: el, Right: def, Span: Span{Start: el.GetSpan().Start, End: end}}
		}
		elems = append(elems, el)
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	end := p.expect(TokRBracket).Span.End
	return &ArrayPat{Elems: elems, Rest: rest, Span: Span{Start: start, End: end}}
}

func (p *Parser) parseObjectPat() Pat {
	// Parse "{ a, b: c = 1, [k]: v, ...rest }".
	start := p.expect(TokLBrace).Span.Start
	var props []ObjectPatProp
	var rest *RestPat
	for p.cur.Kind != TokRBrace && p.cur.Kind != TokEOF && p.err == nil {
		if p.cur.Kind == TokDotDotDot {
			rStart := p.next().Span.Start
			arg := p.parseBindingPat()
			rest = &RestPat{Arg: arg, Span: Span{Start: rStart, End: arg.GetSpan().End}}
			if p.cur.Kind == TokComma {
				p.next()
			}
			break
		}
		pStart := p.cur.Span.Start
		key, computed, _ := p.parsePropKey()
		var val Pat
		shorthand := false
		if p.cur.Kind == TokColon {
			p.next()
			val = p.parseBindingPat()
		} else {
			shorthand = true
			if id, ok := key.(*IdentExpr); ok {
				val = &IdentPat{Name: id.Name, SymbolID: NoSymbol, Span: id.Span}
			} else {
				p.fail("Invalid shorthand property in destructuring pattern", pStart)
				break
			}
		}
		end := val.GetSpan().End
		if p.cur.Kind == TokAssign {
			p.next()
			def := p.parseAssignExpr()
			if def != nil {
				end = def.GetSpan().End
			}
			val = &AssignPat{Left: val, Right: def, Span: Span{Start: val.GetSpan().Start, End: end}}
		}
		props = append(props, ObjectPatProp{
			Key:       key,
			Value:     val,
			Computed:  computed,
			Shorthand: shorthand,
			Span:      Span{Start: pStart, End: end},
		})
		if p.cur.Kind != TokComma {
			break
		}
		p.next()
	}
	end := p.expect(TokRBrace).Span.End
	return &ObjectPat{Props: props, Rest: rest, Span: Span{Start: start, End: end}}
}

func (p *Parser) exprToForLeft(e Expr) (Pat, Expr) {
	if pat, ok := exprToAssignPat(e); ok {
		return pat, nil
	}
	return nil, e
}

func exprToAssignPat(e Expr) (Pat, bool) {
	// Convert cover array/object literal expressions into destructuring assignment patterns.
	switch n := e.(type) {
	case *ArrayExpr:
		var elems []Pat
		var rest *RestPat
		for _, el := range n.Elems {
			if el == nil {
				elems = append(elems, nil)
				continue
			}
			if sp, ok := el.(*SpreadExpr); ok {
				arg, ok2 := exprToTargetPat(sp.Arg)
				if !ok2 {
					return nil, false
				}
				rest = &RestPat{Arg: arg, Span: sp.Span}
				break
			}
			pat, ok := exprToTargetPat(el)
			if !ok {
				return nil, false
			}
			elems = append(elems, pat)
		}
		return &ArrayPat{Elems: elems, Rest: rest, Span: n.Span}, true
	case *ObjectExpr:
		var props []ObjectPatProp
		var rest *RestPat
		for _, pr := range n.Props {
			if pr.Kind == PropSpread {
				arg, ok := exprToTargetPat(pr.Value)
				if !ok {
					return nil, false
				}
				rest = &RestPat{Arg: arg, Span: pr.Span}
				break
			}
			val, ok := exprToTargetPat(pr.Value)
			if !ok {
				return nil, false
			}
			props = append(props, ObjectPatProp{
				Key:       pr.Key,
				Value:     val,
				Computed:  pr.Computed,
				Shorthand: pr.Shorthand,
				Span:      pr.Span,
			})
		}
		return &ObjectPat{Props: props, Rest: rest, Span: n.Span}, true
	default:
		return nil, false
	}
}

func exprToTargetPat(e Expr) (Pat, bool) {
	// Convert a single sub-expression inside a destructuring assignment LHS into a Pat.
	switch n := e.(type) {
	case *IdentExpr:
		return &IdentPat{Name: n.Name, SymbolID: NoSymbol, Span: n.Span}, true
	case *AssignExpr:
		if n.Op != TokAssign {
			return nil, false
		}
		left, ok := exprToTargetPat(n.Left)
		if !ok {
			return nil, false
		}
		return &AssignPat{Left: left, Right: n.Right, Span: n.Span}, true
	case *ArrayExpr, *ObjectExpr:
		return exprToAssignPat(n)
	default:
		return nil, false
	}
}

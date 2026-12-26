package compiler

import "fmt"

// depthCheck measures program nesting the way psychoscript does: its
// DepthCheck visitor walks oxc's AST and counts one level for each statement,
// expression, binding pattern and assignment target on the path from the
// program, in preorder. Parentheses are not nodes there, nor are spread
// elements, the element of an optional chain, class methods, template quasis,
// try blocks or function bodies; directives are not statements. The first
// node past MaxNesting in preorder is the reported offset, and the walk does
// not descend past the limit.
type depthCheck struct {
	depth   uint32
	deepest *uint32
	// cancel stops the walk once the compile's context ends.
	cancel *cancelCheck
}

// checkDepth returns psychoscript's nesting error for a parsed program, or nil.
func checkDepth(ast *ProgramAST, cancel *cancelCheck) *CompileError {
	// Walk the top level, which may open with a directive prologue.
	d := &depthCheck{cancel: cancel}
	d.body(ast.Body)
	if d.deepest == nil {
		return nil
	}
	return &CompileError{
		Kind:    DiagnosticParseError,
		Message: fmt.Sprintf("SyntaxError: Program is nested more than %d levels deep.", MaxNesting),
		Offset:  d.deepest,
	}
}

// enter counts one level at a node starting at off. It reports whether the
// walk may descend; the caller always calls leave.
func (d *depthCheck) enter(off uint32) bool {
	d.cancel.step()
	d.depth++
	if d.depth > MaxNesting {
		if d.deepest == nil {
			at := off
			d.deepest = &at
		}
		return false
	}
	return true
}

func (d *depthCheck) leave() {
	d.depth--
}

// body walks a program or function body, skipping its directive prologue.
func (d *depthCheck) body(stmts []Stmt) {
	i := 0
	for i < len(stmts) && isDirective(stmts[i]) {
		i++
	}
	d.stmts(stmts[i:])
}

// isDirective reports a statement oxc reads as a directive: an unparenthesized
// string literal standing alone in the prologue.
func isDirective(s Stmt) bool {
	e, ok := s.(*ExprStmt)
	if !ok {
		return false
	}
	_, ok = e.Expr.(*StrLit)
	return ok
}

func (d *depthCheck) stmts(stmts []Stmt) {
	for _, s := range stmts {
		d.stmt(s)
	}
}

// block walks a block oxc visits as a block statement rather than a
// statement, as a try, catch or finally block is.
func (d *depthCheck) block(b *BlockStmt) {
	if b != nil {
		d.stmts(b.Body)
	}
}

func (d *depthCheck) stmt(s Stmt) {
	// A statement counts one level, then its children in source order.
	if s == nil {
		return
	}
	if d.enter(s.Span().Start) {
		d.stmtChildren(s)
	}
	d.leave()
}

func (d *depthCheck) stmtChildren(s Stmt) {
	switch s := s.(type) {
	case *ExprStmt:
		d.expr(s.Expr)
	case *BlockStmt:
		d.stmts(s.Body)
	case *VarDecl:
		d.varDecl(s)
	case *FuncDecl:
		d.function(s.Params, s.Body)
	case *ClassDecl:
		d.class(s.Super, s.Members)
	case *ExportDecl:
		if s.Decl != nil {
			d.stmt(s.Decl)
		}
		if s.Expr != nil {
			d.expr(s.Expr)
		}
	case *IfStmt:
		d.expr(s.Test)
		d.stmt(s.Cons)
		d.stmt(s.Alt)
	case *ForStmt:
		d.forStmt(s)
	case *ForInOfStmt:
		d.forInOf(s)
	case *WhileStmt:
		d.expr(s.Test)
		d.stmt(s.Body)
	case *DoWhileStmt:
		d.stmt(s.Body)
		d.expr(s.Test)
	case *ReturnStmt:
		d.expr(s.Arg)
	case *ThrowStmt:
		d.expr(s.Arg)
	case *TryStmt:
		d.tryStmt(s)
	case *SwitchStmt:
		d.switchStmt(s)
	case *LabeledStmt:
		d.stmt(s.Body)
	case *WithStmt:
		d.expr(s.Object)
		d.stmt(s.Body)
	}
}

func (d *depthCheck) varDecl(v *VarDecl) {
	for i := range v.Decls {
		d.pattern(v.Decls[i].ID)
		d.expr(v.Decls[i].Init)
	}
}

func (d *depthCheck) forStmt(s *ForStmt) {
	// A declaration in the head is not a statement there.
	if s.InitDecl != nil {
		d.varDecl(s.InitDecl)
	}
	d.expr(s.InitExpr)
	d.expr(s.Test)
	d.expr(s.Update)
	d.stmt(s.Body)
}

func (d *depthCheck) forInOf(s *ForInOfStmt) {
	// The left side is a declaration or an assignment target.
	if s.LeftDecl != nil {
		d.varDecl(s.LeftDecl)
	}
	if s.LeftExpr != nil {
		d.target(s.LeftExpr)
	}
	d.expr(s.Right)
	d.stmt(s.Body)
}

func (d *depthCheck) tryStmt(s *TryStmt) {
	d.block(s.Block)
	if h := s.Handler; h != nil {
		d.pattern(h.Param)
		d.block(h.Body)
	}
	d.block(s.Final)
}

func (d *depthCheck) switchStmt(s *SwitchStmt) {
	d.expr(s.Disc)
	for i := range s.Cases {
		d.expr(s.Cases[i].Test)
		d.stmts(s.Cases[i].Cons)
	}
}

// function walks parameters, then the body's statements; the function
// itself counts only where it stands as an expression or statement.
func (d *depthCheck) function(params []FuncParam, body *BlockStmt) {
	d.params(params)
	if body != nil {
		d.body(body.Body)
	}
}

func (d *depthCheck) params(params []FuncParam) {
	for i := range params {
		d.pattern(params[i].Pattern)
		d.expr(params[i].Default)
	}
}

func (d *depthCheck) class(super Expr, members []ClassMember) {
	// The heritage, then each member's key and value.
	d.expr(super)
	for i := range members {
		m := &members[i]
		d.key(m.Computed, m.Key)
		if m.Method != nil {
			d.function(m.Method.Params, m.Method.Body)
		}
		d.expr(m.Value)
		d.block(m.StaticBody)
	}
}

// key walks a property key, which oxc reads as an expression when it is
// computed or a string or numeric literal, not when it is a plain name.
func (d *depthCheck) key(computed bool, k Expr) {
	if computed {
		d.expr(k)
		return
	}
	switch k.(type) {
	case *StrLit, *NumLit, *BigIntLit:
		d.expr(k)
	}
}

func (d *depthCheck) exprs(es []Expr) {
	for _, e := range es {
		d.expr(e)
	}
}

func (d *depthCheck) expr(e Expr) {
	// Parentheses and spreads are not nodes in oxc's tree.
	switch x := e.(type) {
	case nil:
		return
	case *ParenExpr:
		d.expr(x.Expr)
		return
	case *SpreadExpr:
		d.expr(x.Arg)
		return
	}
	if d.enter(e.Span().Start) {
		d.exprChildren(e)
	}
	d.leave()
}

func (d *depthCheck) exprChildren(e Expr) {
	switch e := e.(type) {
	case *ArrayExpr:
		d.exprs(e.Elems)
	case *ObjectExpr:
		for i := range e.Props {
			d.key(e.Props[i].Computed, e.Props[i].Key)
			d.expr(e.Props[i].Value)
		}
	case *FuncExpr:
		d.function(e.Params, e.Body)
	case *ArrowExpr:
		d.params(e.Params)
		if e.BodyStmt != nil {
			d.body(e.BodyStmt.Body)
		}
		d.expr(e.BodyExpr)
	case *ClassExpr:
		d.class(e.Super, e.Members)
	case *AssignExpr:
		d.target(e.Left)
		d.expr(e.Right)
	case *ChainExpr:
		d.exprChildren(unwrapParens(e.Expr))
	default:
		d.operands(e)
	}
}

// operands walks the children of the expressions that hold only operands.
func (d *depthCheck) operands(e Expr) {
	switch e := e.(type) {
	case *MemberExpr:
		d.expr(e.Object)
		if e.Computed {
			d.expr(e.Property)
		}
	case *CallExpr:
		d.expr(e.Callee)
		d.exprs(e.Args)
	case *NewExpr:
		d.expr(e.Callee)
		d.exprs(e.Args)
	case *UnaryExpr:
		d.expr(e.Arg)
	case *UpdateExpr:
		d.simpleTarget(e.Arg)
	case *AwaitExpr:
		d.expr(e.Arg)
	case *YieldExpr:
		d.expr(e.Arg)
	case *BinaryExpr:
		d.expr(e.Left)
		d.expr(e.Right)
	case *LogicalExpr:
		d.expr(e.Left)
		d.expr(e.Right)
	case *CondExpr:
		d.expr(e.Test)
		d.expr(e.Cons)
		d.expr(e.Alt)
	default:
		d.lists(e)
	}
}

func (d *depthCheck) lists(e Expr) {
	switch e := e.(type) {
	case *SeqExpr:
		d.exprs(e.Exprs)
	case *TemplateExpr:
		d.exprs(e.Exprs)
	case *TaggedTemplateExpr:
		d.expr(e.Tag)
		d.exprs(e.Quasi.Exprs)
	case *ImportCallExpr:
		d.expr(e.Source)
		d.expr(e.Options)
	}
}

// simpleTarget walks an update's operand, which oxc holds as a simple
// assignment target: a name or a member, not counted as an expression.
func (d *depthCheck) simpleTarget(e Expr) {
	switch e := unwrapParens(e).(type) {
	case *MemberExpr:
		d.operands(e)
	case *IdentExpr:
	default:
		d.expr(e)
	}
}

// target walks an assignment target: it counts one level, then a member's
// operands or a destructuring pattern's elements.
func (d *depthCheck) target(e Expr) {
	e = unwrapParens(e)
	if e == nil {
		return
	}
	if d.enter(e.Span().Start) {
		d.targetChildren(e)
	}
	d.leave()
}

func (d *depthCheck) targetChildren(e Expr) {
	switch e := e.(type) {
	case *MemberExpr:
		d.operands(e)
	case *ArrayExpr:
		for _, el := range e.Elems {
			d.targetElem(el)
		}
	case *ObjectExpr:
		for i := range e.Props {
			d.targetProp(&e.Props[i])
		}
	}
}

// targetElem walks an element of an array target: a target, a target with
// a default (not itself counted), or a rest target.
func (d *depthCheck) targetElem(el Expr) {
	switch x := el.(type) {
	case nil:
	case *SpreadExpr:
		d.target(x.Arg)
	case *AssignExpr:
		if x.Op == "=" {
			d.target(x.Left)
			d.expr(x.Right)
			return
		}
		d.target(el)
	default:
		d.target(el)
	}
}

// targetProp walks a property of an object target. A shorthand name is not
// counted; its default is.
func (d *depthCheck) targetProp(p *ObjProp) {
	if p.Kind == ObjPropSpread {
		d.target(p.Value)
		return
	}
	if p.Shorthand {
		if a, ok := p.Value.(*AssignExpr); ok {
			d.expr(a.Right)
		}
		return
	}
	d.key(p.Computed, p.Key)
	d.targetElem(p.Value)
}

// pattern walks a binding pattern; each counts one level.
func (d *depthCheck) pattern(p Pattern) {
	if p == nil {
		return
	}
	if d.enter(p.Span().Start) {
		d.patternChildren(p)
	}
	d.leave()
}

func (d *depthCheck) patternChildren(p Pattern) {
	switch p := p.(type) {
	case *ArrayPattern:
		for i := range p.Elems {
			el := &p.Elems[i]
			d.patternDefault(el.Pattern, el.Default)
		}
	case *ObjectPattern:
		for i := range p.Props {
			pr := &p.Props[i]
			if !pr.Rest {
				d.key(pr.Computed, pr.Key)
			}
			d.patternDefault(pr.Value, pr.Default)
		}
	}
}

// patternDefault walks a pattern that may carry a default. oxc holds the
// pair as an assignment pattern, one more level starting at the pattern.
func (d *depthCheck) patternDefault(p Pattern, def Expr) {
	if p == nil {
		return
	}
	if def == nil {
		d.pattern(p)
		return
	}
	if d.enter(p.Span().Start) {
		d.pattern(p)
		d.expr(def)
	}
	d.leave()
}

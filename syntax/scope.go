package syntax

// ScopeKind classifies a lexical scope in the scope tree.
type ScopeKind uint8

const (
	ScopeRoot ScopeKind = iota
	ScopeFunction
	ScopeArrow
	ScopeBlock
	ScopeFor
	ScopeCatch
	ScopeClass
	ScopeSwitch
	ScopeStaticBlock
)

// SymbolFlags describes the declaration kind of a lexical binding.
type SymbolFlags uint16

const (
	SymVar          SymbolFlags = 1 << iota
	SymLet                      // let declaration
	SymConst                    // const declaration
	SymParam                    // function parameter
	SymFunc                     // function declaration
	SymClass                    // class declaration
	SymCatch                    // catch clause parameter
	SymFuncExprName             // named function expression self-binding
)

// IsLexical reports whether the symbol is block-scoped (let, const, class).
func (f SymbolFlags) IsLexical() bool {
	return f&(SymLet|SymConst|SymClass) != 0
}

// IsConst reports whether the symbol is immutable (const or named function expression).
func (f SymbolFlags) IsConst() bool {
	return f&(SymConst|SymFuncExprName) != 0
}

// Scope represents one lexical scope in the program.
type Scope struct {
	ID       ScopeID
	Parent   ScopeID
	Kind     ScopeKind
	Bindings map[string]SymbolID
	// IsFuncBoundary is true for root, function, arrow, and static block scopes.
	IsFuncBoundary bool
}

// Symbol describes a single declared variable, parameter, function, or class binding.
type Symbol struct {
	ID       SymbolID
	Name     string
	ScopeID  ScopeID
	Flags    SymbolFlags
	Span     Span
	Captured bool
	Written  bool
}

// Scoping holds the complete scope tree and resolved symbols for a Program.
type Scoping struct {
	Scopes    []Scope
	Symbols   []Symbol
	ArgsOwner map[ScopeID]bool // function scope -> true if accessed from an inner arrow
}

// Analyze builds the lexical scope tree for prog, binds declarations, resolves identifier
// references, and marks variables captured across function boundaries.
func Analyze(prog *Program) *Scoping {
	// Initialize root scope and run two-pass hoisting + resolution.
	sc := &Scoping{
		ArgsOwner: make(map[ScopeID]bool),
	}
	rootID := sc.pushScope(NoScope, ScopeRoot)
	prog.ScopeID = rootID

	a := &analyzer{sc: sc}
	a.hoistStmts(prog.Body, rootID, rootID)
	a.visitStmts(prog.Body, rootID, rootID)
	return sc
}

func (sc *Scoping) pushScope(parent ScopeID, kind ScopeKind) ScopeID {
	id := ScopeID(len(sc.Scopes))
	isFunc := kind == ScopeRoot || kind == ScopeFunction || kind == ScopeArrow || kind == ScopeStaticBlock
	sc.Scopes = append(sc.Scopes, Scope{
		ID:             id,
		Parent:         parent,
		Kind:           kind,
		Bindings:       make(map[string]SymbolID),
		IsFuncBoundary: isFunc,
	})
	return id
}

func (sc *Scoping) declare(scopeID ScopeID, name string, flags SymbolFlags, span Span) SymbolID {
	// Reuse an existing var/func binding in the same scope when appropriate.
	scope := &sc.Scopes[scopeID]
	if existing, ok := scope.Bindings[name]; ok {
		if flags&(SymVar|SymFunc|SymParam) != 0 && sc.Symbols[existing].Flags&(SymVar|SymFunc|SymParam) != 0 {
			return existing
		}
	}
	id := SymbolID(len(sc.Symbols))
	sc.Symbols = append(sc.Symbols, Symbol{
		ID:      id,
		Name:    name,
		ScopeID: scopeID,
		Flags:   flags,
		Span:    span,
	})
	scope.Bindings[name] = id
	return id
}

// Lookup resolves name starting from scopeID, returning the SymbolID or NoSymbol.
func (sc *Scoping) Lookup(scopeID ScopeID, name string) SymbolID {
	for cur := scopeID; cur != NoScope; cur = sc.Scopes[cur].Parent {
		if sym, ok := sc.Scopes[cur].Bindings[name]; ok {
			return sym
		}
	}
	return NoSymbol
}

// EnclosingFunc returns the nearest function/root/arrow/static-block scope containing scopeID.
func (sc *Scoping) EnclosingFunc(scopeID ScopeID) ScopeID {
	for cur := scopeID; cur != NoScope; cur = sc.Scopes[cur].Parent {
		if sc.Scopes[cur].IsFuncBoundary {
			return cur
		}
	}
	return 0
}

type analyzer struct {
	sc *Scoping
}

func (a *analyzer) hoistStmts(stmts []Stmt, blockScope, funcScope ScopeID) {
	// Pass 1: declare hoisted var/function bindings and block-scoped let/const/class bindings.
	for _, st := range stmts {
		a.hoistStmt(st, blockScope, funcScope)
	}
}

func (a *analyzer) hoistStmt(st Stmt, blockScope, funcScope ScopeID) {
	// Bind var declarations in funcScope and lexical declarations in blockScope.
	switch s := st.(type) {
	case *VarDecl:
		if s.Declare {
			return
		}
		targetScope := blockScope
		flags := SymLet
		switch s.Kind {
		case VarKindVar:
			targetScope = funcScope
			flags = SymVar
		case VarKindConst:
			flags = SymConst
		}
		for _, d := range s.Decls {
			a.bindPat(d.ID, targetScope, flags)
		}
	case *FuncDecl:
		if s.Func.Declare || s.Func.Body == nil {
			return
		}
		if s.Func.ID != nil {
			target := funcScope
			if blockScope != funcScope {
				target = blockScope
			}
			s.Func.ID.SymbolID = a.sc.declare(target, s.Func.ID.Name, SymFunc, s.Func.ID.Span)
		}
	case *ClassDecl:
		if s.Class.Declare {
			return
		}
		if s.Class.ID != nil {
			s.Class.ID.SymbolID = a.sc.declare(blockScope, s.Class.ID.Name, SymClass, s.Class.ID.Span)
		}
	case *BlockStmt:
		a.hoistVarsOnly(s.Body, funcScope)
	case *IfStmt:
		a.hoistVarsInStmt(s.Consequent, funcScope)
		if s.Alternate != nil {
			a.hoistVarsInStmt(s.Alternate, funcScope)
		}
	case *WhileStmt:
		a.hoistVarsInStmt(s.Body, funcScope)
	case *DoWhileStmt:
		a.hoistVarsInStmt(s.Body, funcScope)
	case *ForStmt:
		if s.InitDecl != nil && s.InitDecl.Kind == VarKindVar {
			for _, d := range s.InitDecl.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
		a.hoistVarsInStmt(s.Body, funcScope)
	case *ForInStmt:
		if s.LeftDecl != nil && s.LeftDecl.Kind == VarKindVar {
			for _, d := range s.LeftDecl.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
		a.hoistVarsInStmt(s.Body, funcScope)
	case *ForOfStmt:
		if s.LeftDecl != nil && s.LeftDecl.Kind == VarKindVar {
			for _, d := range s.LeftDecl.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
		a.hoistVarsInStmt(s.Body, funcScope)
	case *SwitchStmt:
		for _, c := range s.Cases {
			a.hoistVarsOnly(c.Consequent, funcScope)
		}
	case *TryStmt:
		a.hoistVarsOnly(s.Block.Body, funcScope)
		if s.Handler != nil {
			a.hoistVarsOnly(s.Handler.Body.Body, funcScope)
		}
		if s.Finalizer != nil {
			a.hoistVarsOnly(s.Finalizer.Body, funcScope)
		}
	case *LabeledStmt:
		a.hoistVarsInStmt(s.Body, funcScope)
	}
}

func (a *analyzer) hoistVarsOnly(stmts []Stmt, funcScope ScopeID) {
	for _, st := range stmts {
		a.hoistVarsInStmt(st, funcScope)
	}
}

func (a *analyzer) hoistVarsInStmt(st Stmt, funcScope ScopeID) {
	// Recursively hoist only var declarations from nested blocks/control-flow into funcScope.
	switch s := st.(type) {
	case *VarDecl:
		if s.Kind == VarKindVar && !s.Declare {
			for _, d := range s.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
	case *BlockStmt:
		a.hoistVarsOnly(s.Body, funcScope)
	case *IfStmt:
		a.hoistVarsInStmt(s.Consequent, funcScope)
		if s.Alternate != nil {
			a.hoistVarsInStmt(s.Alternate, funcScope)
		}
	case *WhileStmt:
		a.hoistVarsInStmt(s.Body, funcScope)
	case *DoWhileStmt:
		a.hoistVarsInStmt(s.Body, funcScope)
	case *ForStmt:
		if s.InitDecl != nil && s.InitDecl.Kind == VarKindVar {
			for _, d := range s.InitDecl.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
		a.hoistVarsInStmt(s.Body, funcScope)
	case *ForInStmt:
		if s.LeftDecl != nil && s.LeftDecl.Kind == VarKindVar {
			for _, d := range s.LeftDecl.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
		a.hoistVarsInStmt(s.Body, funcScope)
	case *ForOfStmt:
		if s.LeftDecl != nil && s.LeftDecl.Kind == VarKindVar {
			for _, d := range s.LeftDecl.Decls {
				a.bindPat(d.ID, funcScope, SymVar)
			}
		}
		a.hoistVarsInStmt(s.Body, funcScope)
	case *SwitchStmt:
		for _, c := range s.Cases {
			a.hoistVarsOnly(c.Consequent, funcScope)
		}
	case *TryStmt:
		a.hoistVarsOnly(s.Block.Body, funcScope)
		if s.Handler != nil {
			a.hoistVarsOnly(s.Handler.Body.Body, funcScope)
		}
		if s.Finalizer != nil {
			a.hoistVarsOnly(s.Finalizer.Body, funcScope)
		}
	case *LabeledStmt:
		a.hoistVarsInStmt(s.Body, funcScope)
	}
}

func (a *analyzer) bindPat(pat Pat, scopeID ScopeID, flags SymbolFlags) {
	// Declare all identifier bindings inside a binding pattern.
	if pat == nil {
		return
	}
	switch p := pat.(type) {
	case *IdentPat:
		p.SymbolID = a.sc.declare(scopeID, p.Name, flags, p.Span)
	case *ArrayPat:
		for _, el := range p.Elems {
			a.bindPat(el, scopeID, flags)
		}
		if p.Rest != nil {
			a.bindPat(p.Rest.Arg, scopeID, flags)
		}
	case *ObjectPat:
		for _, pr := range p.Props {
			a.bindPat(pr.Value, scopeID, flags)
		}
		if p.Rest != nil {
			a.bindPat(p.Rest.Arg, scopeID, flags)
		}
	case *AssignPat:
		a.bindPat(p.Left, scopeID, flags)
	case *RestPat:
		a.bindPat(p.Arg, scopeID, flags)
	}
}

func (a *analyzer) visitStmts(stmts []Stmt, scopeID, funcScope ScopeID) {
	for _, st := range stmts {
		a.visitStmt(st, scopeID, funcScope)
	}
}

func (a *analyzer) visitStmt(st Stmt, scopeID, funcScope ScopeID) {
	// Resolve references and create child scopes for blocks, loops, switches, catches, functions, and classes.
	if st == nil {
		return
	}
	switch s := st.(type) {
	case *BlockStmt:
		child := a.sc.pushScope(scopeID, ScopeBlock)
		s.ScopeID = child
		a.hoistStmts(s.Body, child, funcScope)
		a.visitStmts(s.Body, child, funcScope)
	case *ExprStmt:
		a.visitExpr(s.Expr, scopeID, funcScope, false)
	case *VarDecl:
		if s.Declare {
			return
		}
		for _, d := range s.Decls {
			a.visitPatDefaults(d.ID, scopeID, funcScope)
			if d.Init != nil {
				a.visitExpr(d.Init, scopeID, funcScope, false)
			}
		}
	case *FuncDecl:
		if s.Func.Declare || s.Func.Body == nil {
			return
		}
		a.visitFuncNode(s.Func, scopeID, false)
	case *ClassDecl:
		if s.Class.Declare {
			return
		}
		a.visitClassNode(s.Class, scopeID, funcScope)
	case *IfStmt:
		a.visitExpr(s.Test, scopeID, funcScope, false)
		a.visitStmt(s.Consequent, scopeID, funcScope)
		if s.Alternate != nil {
			a.visitStmt(s.Alternate, scopeID, funcScope)
		}
	case *WhileStmt:
		a.visitExpr(s.Test, scopeID, funcScope, false)
		a.visitStmt(s.Body, scopeID, funcScope)
	case *DoWhileStmt:
		a.visitStmt(s.Body, scopeID, funcScope)
		a.visitExpr(s.Test, scopeID, funcScope, false)
	case *ForStmt:
		forScope := a.sc.pushScope(scopeID, ScopeFor)
		s.ScopeID = forScope
		if s.InitDecl != nil {
			if s.InitDecl.Kind != VarKindVar {
				a.hoistStmt(s.InitDecl, forScope, funcScope)
			}
			a.visitStmt(s.InitDecl, forScope, funcScope)
		} else if s.InitExpr != nil {
			a.visitExpr(s.InitExpr, forScope, funcScope, false)
		}
		if s.Test != nil {
			a.visitExpr(s.Test, forScope, funcScope, false)
		}
		if s.Update != nil {
			a.visitExpr(s.Update, forScope, funcScope, false)
		}
		a.visitStmt(s.Body, forScope, funcScope)
	case *ForInStmt:
		forScope := a.sc.pushScope(scopeID, ScopeFor)
		s.ScopeID = forScope
		if s.LeftDecl != nil && s.LeftDecl.Kind != VarKindVar {
			a.hoistStmt(s.LeftDecl, forScope, funcScope)
		}
		if s.LeftPat != nil {
			a.visitAssignPat(s.LeftPat, forScope, funcScope)
		} else if s.LeftExpr != nil {
			a.visitExpr(s.LeftExpr, forScope, funcScope, true)
		}
		a.visitExpr(s.Right, forScope, funcScope, false)
		a.visitStmt(s.Body, forScope, funcScope)
	case *ForOfStmt:
		forScope := a.sc.pushScope(scopeID, ScopeFor)
		s.ScopeID = forScope
		if s.LeftDecl != nil && s.LeftDecl.Kind != VarKindVar {
			a.hoistStmt(s.LeftDecl, forScope, funcScope)
		}
		if s.LeftPat != nil {
			a.visitAssignPat(s.LeftPat, forScope, funcScope)
		} else if s.LeftExpr != nil {
			a.visitExpr(s.LeftExpr, forScope, funcScope, true)
		}
		a.visitExpr(s.Right, forScope, funcScope, false)
		a.visitStmt(s.Body, forScope, funcScope)
	case *SwitchStmt:
		a.visitExpr(s.Discriminant, scopeID, funcScope, false)
		swScope := a.sc.pushScope(scopeID, ScopeSwitch)
		s.ScopeID = swScope
		for _, c := range s.Cases {
			a.hoistStmts(c.Consequent, swScope, funcScope)
		}
		for _, c := range s.Cases {
			if c.Test != nil {
				a.visitExpr(c.Test, swScope, funcScope, false)
			}
			a.visitStmts(c.Consequent, swScope, funcScope)
		}
	case *TryStmt:
		a.visitStmt(s.Block, scopeID, funcScope)
		if s.Handler != nil {
			cScope := a.sc.pushScope(scopeID, ScopeCatch)
			s.Handler.ScopeID = cScope
			if s.Handler.Param != nil {
				a.bindPat(s.Handler.Param, cScope, SymCatch)
				a.visitPatDefaults(s.Handler.Param, cScope, funcScope)
			}
			a.visitStmt(s.Handler.Body, cScope, funcScope)
		}
		if s.Finalizer != nil {
			a.visitStmt(s.Finalizer, scopeID, funcScope)
		}
	case *ThrowStmt:
		a.visitExpr(s.Arg, scopeID, funcScope, false)
	case *ReturnStmt:
		if s.Arg != nil {
			a.visitExpr(s.Arg, scopeID, funcScope, false)
		}
	case *LabeledStmt:
		a.visitStmt(s.Body, scopeID, funcScope)
	case *WithStmt:
		a.visitExpr(s.Object, scopeID, funcScope, false)
		a.visitStmt(s.Body, scopeID, funcScope)
	}
}

func (a *analyzer) visitFuncNode(fn *FuncNode, parentScope ScopeID, isExpr bool) {
	// Create function scope, bind optional self-name and parameters, then analyze body.
	scope := a.sc.pushScope(parentScope, ScopeFunction)
	fn.ScopeID = scope
	if isExpr && fn.ID != nil {
		fn.ID.SymbolID = a.sc.declare(scope, fn.ID.Name, SymFuncExprName, fn.ID.Span)
	}
	for _, p := range fn.Params {
		a.bindPat(p.Pat, scope, SymParam)
		a.visitPatDefaults(p.Pat, scope, scope)
	}
	if fn.Body != nil {
		fn.Body.ScopeID = scope
		fn.BodyScopeID = scope
		a.hoistStmts(fn.Body.Body, scope, scope)
		a.visitStmts(fn.Body.Body, scope, scope)
	}
}

func (a *analyzer) visitClassNode(cls *ClassNode, parentScope, funcScope ScopeID) {
	// Resolve super expression in outer scope, then analyze class members in class scope.
	if cls.Super != nil {
		a.visitExpr(cls.Super, parentScope, funcScope, false)
	}
	cScope := a.sc.pushScope(parentScope, ScopeClass)
	cls.ScopeID = cScope
	for _, el := range cls.Body {
		if el.Computed && el.Key != nil {
			a.visitExpr(el.Key, cScope, funcScope, false)
		}
		switch el.Kind {
		case ClassMethodKind, ClassConstructorKind, ClassGetterKind, ClassSetterKind:
			if el.Func != nil && el.Func.Body != nil {
				a.visitFuncNode(el.Func, cScope, false)
			}
		case ClassFieldKind:
			if el.Value != nil {
				fScope := a.sc.pushScope(cScope, ScopeFunction)
				a.visitExpr(el.Value, fScope, fScope, false)
			}
		case ClassStaticBlockKind:
			if el.StaticBody != nil {
				sScope := a.sc.pushScope(cScope, ScopeStaticBlock)
				el.StaticBody.ScopeID = sScope
				a.hoistStmts(el.StaticBody.Body, sScope, sScope)
				a.visitStmts(el.StaticBody.Body, sScope, sScope)
			}
		}
	}
}

func (a *analyzer) visitPatDefaults(pat Pat, scopeID, funcScope ScopeID) {
	// Resolve expressions inside pattern default values and computed keys.
	if pat == nil {
		return
	}
	switch p := pat.(type) {
	case *ArrayPat:
		for _, el := range p.Elems {
			a.visitPatDefaults(el, scopeID, funcScope)
		}
		if p.Rest != nil {
			a.visitPatDefaults(p.Rest.Arg, scopeID, funcScope)
		}
	case *ObjectPat:
		for _, pr := range p.Props {
			if pr.Computed && pr.Key != nil {
				a.visitExpr(pr.Key, scopeID, funcScope, false)
			}
			a.visitPatDefaults(pr.Value, scopeID, funcScope)
		}
		if p.Rest != nil {
			a.visitPatDefaults(p.Rest.Arg, scopeID, funcScope)
		}
	case *AssignPat:
		a.visitPatDefaults(p.Left, scopeID, funcScope)
		a.visitExpr(p.Right, scopeID, funcScope, false)
	case *RestPat:
		a.visitPatDefaults(p.Arg, scopeID, funcScope)
	}
}

func (a *analyzer) visitAssignPat(pat Pat, scopeID, funcScope ScopeID) {
	// Resolve destructuring assignment targets and mark target symbols as written/captured.
	if pat == nil {
		return
	}
	switch p := pat.(type) {
	case *IdentPat:
		p.SymbolID = a.resolveRef(p.Name, scopeID, funcScope, true)
	case *ArrayPat:
		for _, el := range p.Elems {
			a.visitAssignPat(el, scopeID, funcScope)
		}
		if p.Rest != nil {
			a.visitAssignPat(p.Rest.Arg, scopeID, funcScope)
		}
	case *ObjectPat:
		for _, pr := range p.Props {
			if pr.Computed && pr.Key != nil {
				a.visitExpr(pr.Key, scopeID, funcScope, false)
			}
			a.visitAssignPat(pr.Value, scopeID, funcScope)
		}
		if p.Rest != nil {
			a.visitAssignPat(p.Rest.Arg, scopeID, funcScope)
		}
	case *AssignPat:
		a.visitAssignPat(p.Left, scopeID, funcScope)
		a.visitExpr(p.Right, scopeID, funcScope, false)
	case *RestPat:
		a.visitAssignPat(p.Arg, scopeID, funcScope)
	}
}

func (a *analyzer) resolveRef(name string, scopeID, funcScope ScopeID, isWrite bool) SymbolID {
	// Look up name in enclosing scopes, marking capture across function boundaries and tracking arguments.
	symID := a.sc.Lookup(scopeID, name)
	if symID != NoSymbol {
		sym := &a.sc.Symbols[symID]
		if isWrite {
			sym.Written = true
		}
		if a.sc.EnclosingFunc(sym.ScopeID) != funcScope {
			sym.Captured = true
		}
		return symID
	}

	// Track implicit arguments usage in non-arrow functions (and arrows inside them).
	if name == "arguments" {
		viaArrow := false
		for cur := funcScope; cur != NoScope; cur = a.sc.Scopes[cur].Parent {
			k := a.sc.Scopes[cur].Kind
			if k == ScopeArrow {
				viaArrow = true
				continue
			}
			if k == ScopeFunction {
				if viaArrow {
					a.sc.ArgsOwner[cur] = true
				} else if _, exists := a.sc.ArgsOwner[cur]; !exists {
					a.sc.ArgsOwner[cur] = false
				}
				break
			}
			if k == ScopeRoot {
				break
			}
		}
	}
	return NoSymbol
}

func (a *analyzer) visitExpr(e Expr, scopeID, funcScope ScopeID, isWrite bool) {
	// Walk expression AST to resolve identifier references and nested functions/classes.
	if e == nil {
		return
	}
	switch n := e.(type) {
	case *IdentExpr:
		n.SymbolID = a.resolveRef(n.Name, scopeID, funcScope, isWrite)
	case *ParenExpr:
		a.visitExpr(n.Expr, scopeID, funcScope, isWrite)
	case *UnaryExpr:
		a.visitExpr(n.Arg, scopeID, funcScope, false)
	case *UpdateExpr:
		a.visitExpr(n.Arg, scopeID, funcScope, true)
	case *BinaryExpr:
		a.visitExpr(n.Left, scopeID, funcScope, false)
		a.visitExpr(n.Right, scopeID, funcScope, false)
	case *LogicalExpr:
		a.visitExpr(n.Left, scopeID, funcScope, false)
		a.visitExpr(n.Right, scopeID, funcScope, false)
	case *CondExpr:
		a.visitExpr(n.Test, scopeID, funcScope, false)
		a.visitExpr(n.Consequent, scopeID, funcScope, false)
		a.visitExpr(n.Alternate, scopeID, funcScope, false)
	case *AssignExpr:
		if n.LeftPat != nil {
			a.visitAssignPat(n.LeftPat, scopeID, funcScope)
		} else if n.Left != nil {
			a.visitExpr(n.Left, scopeID, funcScope, true)
		}
		a.visitExpr(n.Right, scopeID, funcScope, false)
	case *SeqExpr:
		for _, ex := range n.Exprs {
			a.visitExpr(ex, scopeID, funcScope, false)
		}
	case *MemberExpr:
		a.visitExpr(n.Object, scopeID, funcScope, false)
		if n.Computed {
			a.visitExpr(n.Prop, scopeID, funcScope, false)
		}
	case *CallExpr:
		a.visitExpr(n.Callee, scopeID, funcScope, false)
		for _, arg := range n.Args {
			a.visitExpr(arg, scopeID, funcScope, false)
		}
	case *NewExpr:
		a.visitExpr(n.Callee, scopeID, funcScope, false)
		for _, arg := range n.Args {
			a.visitExpr(arg, scopeID, funcScope, false)
		}
	case *ChainExpr:
		a.visitExpr(n.Expr, scopeID, funcScope, false)
	case *SpreadExpr:
		a.visitExpr(n.Arg, scopeID, funcScope, false)
	case *ArrayExpr:
		for _, el := range n.Elems {
			a.visitExpr(el, scopeID, funcScope, false)
		}
	case *ObjectExpr:
		for _, pr := range n.Props {
			if pr.Computed && pr.Key != nil {
				a.visitExpr(pr.Key, scopeID, funcScope, false)
			}
			a.visitExpr(pr.Value, scopeID, funcScope, false)
		}
	case *TemplateLit:
		for _, ex := range n.Exprs {
			a.visitExpr(ex, scopeID, funcScope, false)
		}
	case *TaggedTemplateExpr:
		a.visitExpr(n.Tag, scopeID, funcScope, false)
		for _, ex := range n.Quasi.Exprs {
			a.visitExpr(ex, scopeID, funcScope, false)
		}
	case *FuncExpr:
		a.visitFuncNode(n.Func, scopeID, true)
	case *ArrowFuncExpr:
		arrowScope := a.sc.pushScope(scopeID, ScopeArrow)
		n.ScopeID = arrowScope
		for _, p := range n.Params {
			a.bindPat(p.Pat, arrowScope, SymParam)
			a.visitPatDefaults(p.Pat, arrowScope, arrowScope)
		}
		if n.BodyBlock != nil {
			n.BodyBlock.ScopeID = arrowScope
			a.hoistStmts(n.BodyBlock.Body, arrowScope, arrowScope)
			a.visitStmts(n.BodyBlock.Body, arrowScope, arrowScope)
		} else if n.BodyExpr != nil {
			a.visitExpr(n.BodyExpr, arrowScope, arrowScope, false)
		}
	case *ClassExpr:
		a.visitClassNode(n.Class, scopeID, funcScope)
	case *YieldExpr:
		a.visitExpr(n.Arg, scopeID, funcScope, false)
	case *AwaitExpr:
		a.visitExpr(n.Arg, scopeID, funcScope, false)
	case *TSAsExpr:
		a.visitExpr(n.Expr, scopeID, funcScope, isWrite)
	case *TSSatisfiesExpr:
		a.visitExpr(n.Expr, scopeID, funcScope, isWrite)
	case *TSNonNullExpr:
		a.visitExpr(n.Expr, scopeID, funcScope, isWrite)
	case *TSInstantiationExpr:
		a.visitExpr(n.Expr, scopeID, funcScope, isWrite)
	}
}

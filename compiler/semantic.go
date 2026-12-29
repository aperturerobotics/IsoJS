package compiler

import (
	"math"
	"strconv"
	"sync"
)

// constPrimKind tags a compile-time constant primitive value.
type constPrimKind uint8

const (
	constPrimNone constPrimKind = iota
	constPrimNum
	constPrimBool
	constPrimNull
	constPrimUndef
)

// constPrim represents a compile-time constant eligible for folding.
type constPrim struct {
	kind constPrimKind
	num  float64
	b    bool
}

func numConstPrim(n float64) constPrim {
	// Canonicalize NaN bit patterns so bytecode constants match across architectures.
	if math.IsNaN(n) {
		n = math.NaN()
	}
	return constPrim{kind: constPrimNum, num: n}
}

// symID uniquely identifies a declared binding in the program.
type symID uint32

// symbol describes a single declared variable, parameter, function, or class binding.
// esmImportBinding holds the namespace symbol and property name for a live ES
// module import binding.
type esmImportBinding struct {
	ns   symID
	prop string
}

type symbol struct {
	name     string
	constNum float64
	fnScope  int32
	declPos  uint32
	// initEnd is the end of the let or const declarator that names the
	// binding with a plain identifier and initializes it, or zero.
	initEnd uint32
	// firstRef is one plus the earliest source start offset of any IdentExpr
	// resolving to this symbol, or zero when unreferenced.
	firstRef   uint32
	kind       VarKind
	constKind  constPrimKind
	constBool  bool
	isParam    bool
	isFuncDecl bool
	isClass    bool
	// isImport marks an import binding, which a later let, const, var or
	// class declaration of the name shares, as in psychoscript.
	isImport bool
	// importIdx is one plus the index in semanticInfo.esmImports when this ES
	// module import binding reads a live property from its module namespace.
	importIdx uint32
	// simpleCatch marks a catch parameter that is a plain name, which a var
	// in the catch body may share.
	simpleCatch bool
	captured    bool
	// global marks a top-level var or function that is a global of the
	// session; see Options.GlobalVar.
	global  bool
	mutated bool
	tdz     bool
	// keepCheck keeps every read's TDZ check after the declaration compiles:
	// a switch case can jump past a declaration in its scope.
	keepCheck bool
	// earlyRef marks a reference starting before initEnd, one that may
	// run before the binding is initialized.
	earlyRef bool
	safeFold bool
}

// constPrimVal reconstructs the symbol's compile-time primitive constant value.
func (s *symbol) constPrimVal() constPrim {
	return constPrim{kind: s.constKind, num: s.constNum, b: s.constBool}
}

// setConstPrim stores cp into the symbol's packed constant fields.
func (s *symbol) setConstPrim(cp constPrim) {
	s.constKind = cp.kind
	s.constNum = cp.num
	s.constBool = cp.b
}

// scopeBinding pairs a declared name with its symbol ID inside a small scope.
type scopeBinding struct {
	name string
	id   symID
}

// namedVarDecl records one non-parameter var or function declaration in a
// function scope before varDecls promotes to a map.
type namedVarDecl struct {
	name   string
	pos    uint32
	isFunc bool
}

// scopeExtra holds rare per-scope tables allocated lazily only when needed.
type scopeExtra struct {
	// ghosts holds the names ambient declarations and overload signatures
	// declare in the scope, which bind nothing but which every other
	// declaration of the name must agree with.
	ghosts map[string]ghost
	// blockFuncs holds where the names of the functions a block declares
	// start, for each name that the block maps to its Annex B binding in
	// the function scope.
	blockFuncs map[string]uint32
	// varDecls holds non-parameter var and function declarations in small
	// function scopes before promoting to varDeclsMap.
	varDecls    []namedVarDecl
	varDeclsMap map[string]varDeclBucket
}

// varDeclBucket stores the first var or function declaration inline and spills
// only duplicate declarations for the same name into rest.
type varDeclBucket struct {
	first varDecl
	rest  []varDecl
}

// scope tracks lexical and function scopes during semantic analysis.
type scope struct {
	small        []scopeBinding
	bindings     map[string]symID
	extra        *scopeExtra
	parent       int32
	fnScope      int32
	hoistedStart uint32
	hoistedEnd   uint32
	isFunc       bool
	// ownsArgs marks the scope of a function that is not an arrow, which
	// owns the arguments binding its body and nested arrows read.
	ownsArgs bool
	// initializer marks the scope of a class's field initializers or static
	// block, where new.target is undefined.
	initializer bool
}

// varDecl is one var or function declaration of a name in a function
// scope: where the name starts and whether it is a function.
type varDecl struct {
	pos    uint32
	isFunc bool
}

// ensureExtra lazily carves sc.extra from slab on first rare-table write.
func (sc *scope) ensureExtra(slab *growSlab[scopeExtra]) *scopeExtra {
	if sc.extra == nil {
		if slab != nil {
			sc.extra = slab.alloc(8, 64, scopeExtra{})
		} else {
			sc.extra = &scopeExtra{}
		}
	}
	return sc.extra
}

// lookupBinding returns the symbol ID bound to name in sc, if any.
func (sc *scope) lookupBinding(name string) (symID, bool) {
	if sc.bindings != nil {
		id, ok := sc.bindings[name]
		return id, ok
	}
	for i := range sc.small {
		if sc.small[i].name == name {
			return sc.small[i].id, true
		}
	}
	return 0, false
}

// setBinding binds name to id in sc, carving small capacity from slab before
// promoting to a map past 8 entries.
func (sc *scope) setBinding(name string, id symID, slab *growSlab[scopeBinding]) {
	// Fast path: update an existing map or inline binding entry.
	if sc.bindings != nil {
		sc.bindings[name] = id
		return
	}
	for i := range sc.small {
		if sc.small[i].name == name {
			sc.small[i].id = id
			return
		}
	}

	// Carve inline storage from slab when empty, and append while capacity remains.
	const smallCap = 8
	if cap(sc.small) == 0 {
		sc.small = slab.carveZero(32, 512, smallCap)[:0:smallCap]
	}
	if len(sc.small) < cap(sc.small) {
		sc.small = append(sc.small, scopeBinding{name: name, id: id})
		return
	}

	// Promote to a map once the inline slice fills.
	m := make(map[string]symID, len(sc.small)+4)
	for _, b := range sc.small {
		m[b.name] = b.id
	}
	sc.small = nil
	m[name] = id
	sc.bindings = m
}

// recordVarDecl records one non-parameter var or function declaration in sc.
// addVarDeclBucket appends d to m[name] without allocating a slice for the
// common single-declaration case.
func addVarDeclBucket(m map[string]varDeclBucket, name string, d varDecl) {
	b, ok := m[name]
	if !ok {
		m[name] = varDeclBucket{first: d}
		return
	}
	b.rest = append(b.rest, d)
	m[name] = b
}

func (sc *scope) recordVarDecl(name string, pos uint32, isFunc bool, extraSlab *growSlab[scopeExtra], declSlab *growSlab[namedVarDecl]) {
	// Fast path: record directly when varDecls already promoted to a map.
	ex := sc.ensureExtra(extraSlab)
	if ex.varDeclsMap != nil {
		addVarDeclBucket(ex.varDeclsMap, name, varDecl{pos: pos, isFunc: isFunc})
		return
	}

	// Carve initial compact slice storage from declSlab, growing up to 16 entries.
	const slabCap = 4
	if cap(ex.varDecls) == 0 && declSlab != nil {
		ex.varDecls = declSlab.carveZero(16, 256, slabCap)[:0:slabCap]
	}
	if len(ex.varDecls) < 16 {
		ex.varDecls = append(ex.varDecls, namedVarDecl{name: name, pos: pos, isFunc: isFunc})
		return
	}

	// Promote to a map once the compact slice exceeds 16 entries.
	m := make(map[string]varDeclBucket, len(ex.varDecls)+4)
	for _, d := range ex.varDecls {
		addVarDeclBucket(m, d.name, varDecl{pos: d.pos, isFunc: d.isFunc})
	}
	ex.varDecls = nil
	addVarDeclBucket(m, name, varDecl{pos: pos, isFunc: isFunc})
	ex.varDeclsMap = m
}

// forEachBinding invokes fn for every name and symbol ID bound in sc.
func (sc *scope) forEachBinding(fn func(name string, id symID)) {
	if sc.bindings != nil {
		for name, id := range sc.bindings {
			fn(name, id)
		}
		return
	}
	for _, b := range sc.small {
		fn(b.name, b.id)
	}
}

// ghost describes one declaration of a name for the redeclaration rules:
// its binding kind, the form of declaration, and where its name starts.
type ghost struct {
	kind VarKind
	form declForm
	pos  uint32
}

// declForm is the form of a declaration, which TypeScript's redeclaration
// rules distinguish.
type declForm uint8

const (
	// formBinding is a variable, parameter or import binding.
	formBinding declForm = iota
	// formFunc is a function declaration.
	formFunc
	// formClass is a class declaration.
	formClass
)

// formOf is the form of a declaration that is a function (isFunc), a class
// (isClass) or neither.
func formOf(isFunc, isClass bool) declForm {
	switch {
	case isFunc:
		return formFunc
	case isClass:
		return formClass
	}
	return formBinding
}

// deadZoneUnread reports whether no access to the let or const binding s
// can run while it is uninitialized, so its slot needs no TDZ marker. Every
// reference starts after the declarator that initializes it, in the same
// function, outside any switch: compile order then puts each access after
// the initializing store, which markInit drops their checks behind, and
// within one function compile order is run order inside a block entry.
func (s *symbol) deadZoneUnread() bool {
	switch {
	case !s.tdz, s.initEnd == 0:
		// No dead zone, or no plain initializing declarator.
		return false
	case s.keepCheck, s.captured, s.earlyRef:
		// A switch case, another function or an earlier reference may read it.
		return false
	}
	return true
}

// semanticInfo holds the results of scope, capture, and constant-folding analysis.
type semanticInfo struct {
	scopes  []scope
	symbols []symbol
	// hoistedBuf packs all function scopes' hoisted var/function symbols
	// contiguously; each scope slices hoistedBuf[hoistedStart:hoistedEnd].
	hoistedBuf []symID
	// argsSym maps a function scope to its arguments binding, declared at
	// the first reference that resolves to no other binding. The compiler
	// builds the object into it once, before the parameters bind.
	argsSym map[int]symID
	// targetSym maps the scope of a function that reads new.target, itself or
	// in an arrow function inside it, to the binding that holds it.
	targetSym map[int]symID
	// ES module synthetic root symbols (set when ProgramAST.ESM is true).
	esmExportsSym   symID
	esmImportSym    symID
	esmMetaSym      symID
	esmDefaultSym   symID
	hasESMDefault   bool
	esmImportNsMap  map[string]uint32
	esmImportOrder  []esmImportNsEntry
	esmImportInline [4]esmImportNsEntry
	esmImports      []esmImportBinding
	err             *CompileError
}

// esmImportNsEntry pairs an ES module import specifier with its hidden namespace symbol.
type esmImportNsEntry struct {
	// source is the raw import specifier text.
	source string
	// sym is the hidden root symbol holding the module namespace object.
	sym symID
}

// esmImportNsLookup returns the entry index and namespace symbol for source.
func (s *semanticInfo) esmImportNsLookup(source string) (int, symID, bool) {
	if s.esmImportNsMap != nil {
		if idx, ok := s.esmImportNsMap[source]; ok {
			return int(idx), s.esmImportOrder[idx].sym, true
		}
		return -1, 0, false
	}
	for i := range s.esmImportOrder {
		if s.esmImportOrder[i].source == source {
			return i, s.esmImportOrder[i].sym, true
		}
	}
	return -1, 0, false
}

// hoistedVarsOf returns the hoisted var and function symbols for fnScope.
func (s *semanticInfo) hoistedVarsOf(fnScope int) []symID {
	if fnScope < 0 || fnScope >= len(s.scopes) {
		return nil
	}
	sc := &s.scopes[fnScope]
	if sc.hoistedStart == sc.hoistedEnd {
		return nil
	}
	return s.hoistedBuf[sc.hoistedStart:sc.hoistedEnd]
}

// setNodeSym stores sid directly on AST node n.
func setNodeSym(n Node, sid symID) {
	v := uint32(sid) + 1
	switch x := n.(type) {
	case *IdentPattern:
		x.sym = v
	case *FuncDecl:
		x.sym = v
	case *FuncExpr:
		x.sym = v
	case *ClassDecl:
		x.sym = v
	case *ClassExpr:
		x.sym = v
	case *ClassMember:
		x.sym = v
	case *PrivateNameExpr:
		x.sym = v
	case *MetaPropExpr:
		x.sym = v
	}
}

// nodeSymID returns the symbol ID recorded on AST node n.
func nodeSymID(n Node) (symID, bool) {
	var v uint32
	switch x := n.(type) {
	case *IdentPattern:
		v = x.sym
	case *FuncDecl:
		v = x.sym
	case *FuncExpr:
		v = x.sym
	case *ClassDecl:
		v = x.sym
	case *ClassExpr:
		v = x.sym
	case *ClassMember:
		v = x.sym
	case *PrivateNameExpr:
		v = x.sym
	case *MetaPropExpr:
		v = x.sym
	}
	if v == 0 {
		return 0, false
	}
	return symID(v - 1), true
}

// setNodeScope records scope id directly on AST node n.
func setNodeScope(n Node, id int) {
	v := int32(id) + 1
	switch x := n.(type) {
	case *ProgramAST:
		x.scopeID = v
	case *FuncDecl:
		x.scopeID = v
	case *FuncExpr:
		x.scopeID = v
	case *ArrowExpr:
		x.scopeID = v
	case *BlockStmt:
		x.scopeID = v
	case *ClassMember:
		x.scopeID = v
	}
}

// nodeScopeID returns the scope ID recorded on AST node n.
func nodeScopeID(n Node) int {
	var v int32
	switch x := n.(type) {
	case *ProgramAST:
		v = x.scopeID
	case *FuncDecl:
		v = x.scopeID
	case *FuncExpr:
		v = x.scopeID
	case *ArrowExpr:
		v = x.scopeID
	case *BlockStmt:
		v = x.scopeID
	case *ClassMember:
		v = x.scopeID
	}
	if v == 0 {
		return 0
	}
	return int(v - 1)
}

// isHoistedStmt reports whether hoistLexical declared st at block entry.
func isHoistedStmt(st Stmt) bool {
	switch s := st.(type) {
	case *VarDecl:
		return s.hoisted
	case *ClassDecl:
		return s.hoisted
	case *ImportDecl:
		return s.hoisted
	}
	return false
}

// analyzeProgram resolves scopes, captures, constant folding, and mutation info for prog.
// opt.Standard resolves private names, which psychoscript refuses, and
// opt.GlobalVar picks the top-level vars and functions that are globals.
// analyzerPool reuses analyzer and semanticInfo scratch buffers across small
// and medium module compiles so multi-module ESM graphs avoid per-module slab
// and slice churn.
var analyzerPool = sync.Pool{New: func() any {
	return &analyzer{info: &semanticInfo{}}
}}

// releaseAnalyzer clears transient references on a and returns it to
// analyzerPool when its backing storage stays within reusable limits.
func releaseAnalyzer(a *analyzer) {
	// Reset semanticInfo slices and maps, dropping oversized backing storage.
	if a == nil {
		return
	}
	const maxRetainedScopes = 256
	const maxRetainedSyms = 1024
	info := a.info
	if info != nil {
		clear(info.scopes)
		clear(info.symbols)
		clear(info.esmImportOrder)
		clear(info.esmImportInline[:])
		clear(info.esmImports)
		if cap(info.scopes) > maxRetainedScopes {
			info.scopes = nil
		} else {
			info.scopes = info.scopes[:0]
		}
		if cap(info.symbols) > maxRetainedSyms {
			info.symbols = nil
		} else {
			info.symbols = info.symbols[:0]
		}
		if cap(info.hoistedBuf) > maxRetainedSyms {
			info.hoistedBuf = nil
		} else {
			info.hoistedBuf = info.hoistedBuf[:0]
		}
		if len(info.argsSym) > 64 {
			info.argsSym = nil
		} else {
			clear(info.argsSym)
		}
		if len(info.targetSym) > 64 {
			info.targetSym = nil
		} else {
			clear(info.targetSym)
		}
		if len(info.esmImportNsMap) > 64 {
			info.esmImportNsMap = nil
		} else {
			clear(info.esmImportNsMap)
		}
		info.esmImportOrder = nil
		if cap(info.esmImports) > 64 {
			info.esmImports = nil
		} else {
			info.esmImports = info.esmImports[:0]
		}
		info.err = nil
		info.esmExportsSym, info.esmImportSym, info.esmMetaSym, info.esmDefaultSym = 0, 0, 0, 0
		info.hasESMDefault = false
	}

	// Reset analyzer slabs and return the struct to the pool.
	if len(a.bindingSlab.buf) > 512 {
		a.bindingSlab = growSlab[scopeBinding]{}
	} else {
		clear(a.bindingSlab.buf[:a.bindingSlab.next])
		a.bindingSlab.next = 0
	}
	if len(a.extraSlab.buf) > 128 {
		a.extraSlab = growSlab[scopeExtra]{}
	} else {
		clear(a.extraSlab.buf[:a.extraSlab.next])
		a.extraSlab.next = 0
	}
	if len(a.varDeclSlab.buf) > 256 {
		a.varDeclSlab = growSlab[namedVarDecl]{}
	} else {
		clear(a.varDeclSlab.buf[:a.varDeclSlab.next])
		a.varDeclSlab.next = 0
	}
	if len(a.fnCallBefore) > 64 {
		a.fnCallBefore = nil
	} else {
		clear(a.fnCallBefore)
	}
	a.cancel = nil
	analyzerPool.Put(a)
}

func analyzeProgram(prog *ProgramAST, opt Options, cancel *cancelCheck) (*semanticInfo, *CompileError) {
	_, info, err := analyzeProgramPooled(prog, opt, cancel)
	return info, err
}

func analyzeProgramPooled(prog *ProgramAST, opt Options, cancel *cancelCheck) (*analyzer, *semanticInfo, *CompileError) {
	// Acquire a pooled analyzer and size its root scope and symbol slices.
	srcBytes := int(prog.Sp.End)
	estSyms := max(16, max(len(prog.Body)*2, min(srcBytes/80, 1<<18)))
	estScopes := max(8, max(len(prog.Body), min(srcBytes/220, 1<<17)))
	a := analyzerPool.Get().(*analyzer)
	if cap(a.info.scopes) < estScopes {
		a.info.scopes = make([]scope, 0, estScopes)
	} else {
		a.info.scopes = a.info.scopes[:0]
	}
	if cap(a.info.symbols) < estSyms {
		a.info.symbols = make([]symbol, 0, estSyms)
	} else {
		a.info.symbols = a.info.symbols[:0]
	}

	// Configure mode flags and cancellation hook for this pass.
	a.ts, a.esm, a.standard, a.cancel = prog.TypeScript, prog.ESM, opt.Standard, cancel

	// Create the root scope and hoist the program's declarations.
	rootID := a.pushScope(-1, true)
	prog.scopeID = int32(rootID) + 1
	if prog.ESM {
		a.info.esmImportOrder = a.info.esmImportInline[:0]
		a.info.esmExportsSym = a.declareHidden(rootID, "%exports", VarKindLet, true, true, false)
		a.info.esmImportSym = a.declareHidden(rootID, "%import", VarKindLet, true, true, false)
		a.info.esmMetaSym = a.declareHidden(rootID, "%meta", VarKindLet, true, true, false)
		for _, st := range prog.Body {
			if ed, ok := st.(*ExportDecl); ok && ed.Kind == ExportDeclDefault && ed.Expr != nil {
				a.info.esmDefaultSym = a.declareHidden(rootID, "%default", VarKindLet, false, true, true)
				a.info.hasESMDefault = true
				break
			}
		}
	}
	a.hoistStmts(prog.Body, rootID)
	a.hoistLexical(prog.Body, rootID, false)
	a.hoistAnnexB(prog.Body, rootID)

	// Visit every top level statement, stopping at the first analysis error.
	for _, st := range prog.Body {
		a.visitStmt(st, rootID)
		if a.info.err != nil {
			return a, nil, a.info.err
		}
	}

	// Flag each binding whose earliest reference starts before its
	// initializing declarator ends.
	for i := range a.info.symbols {
		a.cancel.step()
		sym := &a.info.symbols[i]
		if sym.firstRef != 0 && sym.firstRef-1 < sym.initEnd {
			sym.earlyRef = true
		}
	}

	// Fold constants and report any error that raised.
	a.finalizeConstFolding()
	if a.info.err != nil {
		return a, nil, a.info.err
	}
	if prog.PrivateDup != nil {
		return a, nil, prog.PrivateDup
	}
	a.info.markGlobalVars(opt.GlobalVar)
	a.info.indexHoistedVars(cancel)

	// Release non-root scope binding tables now that analysis is complete;
	// bytecode emission only reads scopes[0] (for Publish) and hoisted ranges.
	for i := 1; i < len(a.info.scopes); i++ {
		sc := &a.info.scopes[i]
		sc.small = nil
		sc.bindings = nil
		sc.extra = nil
	}
	if len(a.info.scopes) > 0 {
		a.info.scopes[0].extra = nil
	}
	return a, a.info, nil
}

// markGlobalVars makes the top-level vars and functions isGlobal reports
// globals. Code may change a global at any time, as it may a captured variable,
// so neither gets the faster forms for a plain local.
func (s *semanticInfo) markGlobalVars(isGlobal func(name string) bool) {
	if isGlobal == nil {
		return
	}
	s.scopes[0].forEachBinding(func(name string, sid symID) {
		if sym := &s.symbols[sid]; sym.kind == VarKindVar && isGlobal(name) {
			sym.global, sym.captured = true, true
		}
	})
}

// indexHoistedVars packs the var and function bindings of each function scope
// into a single flat slice in symbol order.
func (s *semanticInfo) indexHoistedVars(cancel *cancelCheck) {
	// Count hoisted vars per scope in one pass over symbols.
	total := 0
	for i := range s.symbols {
		cancel.step()
		sym := &s.symbols[i]
		if sym.kind == VarKindVar && !sym.isParam {
			s.scopes[sym.fnScope].hoistedEnd++
			total++
		}
	}
	if total == 0 {
		return
	}

	// Compute contiguous prefix offsets for each scope.
	s.hoistedBuf = make([]symID, total)
	var off uint32
	for i := range s.scopes {
		sc := &s.scopes[i]
		count := sc.hoistedEnd
		sc.hoistedStart = off
		sc.hoistedEnd = off
		off += count
	}

	// Fill each scope's slice in symbol order.
	for i := range s.symbols {
		sym := &s.symbols[i]
		if sym.kind == VarKindVar && !sym.isParam {
			sc := &s.scopes[sym.fnScope]
			s.hoistedBuf[sc.hoistedEnd] = symID(i)
			sc.hoistedEnd++
		}
	}
}

type analyzer struct {
	info         *semanticInfo
	bindingSlab  growSlab[scopeBinding]
	extraSlab    growSlab[scopeExtra]
	varDeclSlab  growSlab[namedVarDecl]
	fnCallBefore map[symID]uint32
	// ts selects TypeScript's redeclaration rules (see redeclares).
	ts bool
	// esm enables ES module live bindings and export declarations.
	esm bool
	// standard resolves private names; see Options.Standard.
	standard bool
	// cancel stops the analysis once the compile's context ends.
	cancel *cancelCheck
}

// declareHidden allocates a compiler-internal symbol in scopeID without
// entering it into the user-visible lexical bindings map.
func (a *analyzer) declareHidden(scopeID int, name string, kind VarKind, isParam, captured, tdz bool) symID {
	id := symID(len(a.info.symbols))
	a.info.symbols = append(a.info.symbols, symbol{
		name:     name,
		kind:     kind,
		fnScope:  a.info.scopes[scopeID].fnScope,
		isParam:  isParam,
		captured: captured,
		tdz:      tdz,
	})
	return id
}

// markPatternCaptured marks every declared binding in pat as captured so
// ES module export getters can read its live cell.
func (a *analyzer) markPatternCaptured(pat Pattern) {
	switch p := pat.(type) {
	case *IdentPattern:
		if p.sym != 0 {
			a.info.symbols[p.sym-1].captured = true
		}
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Pattern != nil {
				a.markPatternCaptured(el.Pattern)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			if prop.Value != nil {
				a.markPatternCaptured(prop.Value)
			}
		}
	}
}

// ensureESMImportNs allocates a hidden captured namespace symbol for an ES
// module import source if not already created.
func (a *analyzer) ensureESMImportNs(scopeID int, source string) symID {
	// Reuse the existing import namespace symbol when already recorded.
	if _, sid, ok := a.info.esmImportNsLookup(source); ok {
		return sid
	}

	// Declare a new hidden namespace symbol and promote to a map past inline size.
	sid := a.declareHidden(scopeID, "%imp", VarKindLet, false, true, false)
	idx := uint32(len(a.info.esmImportOrder))
	a.info.esmImportOrder = append(a.info.esmImportOrder, esmImportNsEntry{source: source, sym: sid})
	if a.info.esmImportNsMap != nil {
		a.info.esmImportNsMap[source] = idx
	} else if len(a.info.esmImportOrder) > len(a.info.esmImportInline) {
		m := make(map[string]uint32, len(a.info.esmImportOrder)*2)
		for i, entry := range a.info.esmImportOrder {
			m[entry.source] = uint32(i)
		}
		a.info.esmImportNsMap = m
	}
	return sid
}

// redeclares reports whether declaring n in the scope where p is already
// declared fails. Two vars, or two functions, share a binding; anything
// lexical conflicts. TypeScript, as the reference binds it, also merges a
// function with a class, and refuses a function declared after a var or
// parameter of its name in the same function scope.
func (a *analyzer) redeclares(p, n ghost) bool {
	switch {
	case a.ts && p.form != n.form && p.form != formBinding && n.form != formBinding:
		return false
	case p.kind == VarKindVar && n.kind == VarKindVar:
		if a.ts && p.form != n.form {
			v, f := p, n
			if p.form == formFunc {
				v, f = n, p
			}
			return v.pos < f.pos
		}
		return false
	}
	return p.form != formFunc || n.form != formFunc
}

// ghostOf describes symbol s for redeclares.
func ghostOf(s *symbol) ghost {
	return ghost{kind: s.kind, form: formOf(s.isFuncDecl, s.isClass), pos: s.declPos}
}

// redeclared records the redeclaration error for name between declarations
// at p and n, reporting the later one as acorn does.
func (a *analyzer) redeclared(name string, p, n uint32) {
	if a.info.err == nil {
		a.info.err = parseErrorAt("Identifier '"+name+"' has already been declared", max(p, n))
	}
}

// declareGhost declares name with description n as an ambient declaration
// or overload signature in scopeID: it checks n against the scope's binding
// and ghost of the name and records the ghost, binding nothing.
func (a *analyzer) declareGhost(scopeID int, name string, n ghost) {
	// A var declares in its function's scope.
	if n.kind == VarKindVar {
		scopeID = int(a.info.scopes[scopeID].fnScope)
	}
	sc := &a.info.scopes[scopeID]
	if id, ok := sc.lookupBinding(name); ok {
		if prev := &a.info.symbols[id]; !prev.isImport && a.redeclares(ghostOf(prev), n) {
			a.redeclared(name, prev.declPos, n.pos)
		}
	}
	ex := sc.ensureExtra(&a.extraSlab)
	if ex.ghosts == nil {
		ex.ghosts = make(map[string]ghost)
	}
	a.addGhost(ex.ghosts, name, n)
}

// addGhost checks n against ghosts' entry for name and records it there
// when the name has none.
func (a *analyzer) addGhost(ghosts map[string]ghost, name string, n ghost) {
	g, ok := ghosts[name]
	if !ok {
		ghosts[name] = n
		return
	}
	if a.redeclares(g, n) {
		a.redeclared(name, g.pos, n.pos)
	}
}

// ambientGhosts calls add for each name ambient declaration st declares; a
// function declared in a function scope (inFunc) binds as a var.
func ambientGhosts(st Stmt, inFunc bool, add func(string, ghost)) {
	switch s := st.(type) {
	case *VarDecl:
		for _, d := range s.Decls {
			if ip, ok := d.ID.(*IdentPattern); ok {
				add(ip.Name, ghost{kind: s.Kind, pos: ip.Sp.Start})
			}
		}
	case *FuncDecl:
		kind := VarKindLet
		if inFunc {
			kind = VarKindVar
		}
		if s.Name != "" {
			add(s.Name, ghost{kind: kind, form: formFunc, pos: s.NameSpan.Start})
		}
	case *ClassDecl:
		if s.Name != "" {
			add(s.Name, ghost{kind: VarKindLet, form: formClass, pos: s.NameSpan.Start})
		}
	}
}

// hoistAmbient declares the ghosts of erased statement e in scopeID; a
// namespace or module body checks its declarations in a scope of its own.
func (a *analyzer) hoistAmbient(e *EmptyStmt, scopeID int) {
	if e.AmbientScope {
		a.checkAmbientScope(e.Ambient)
		return
	}
	inFunc := a.info.scopes[scopeID].isFunc
	for _, st := range e.Ambient {
		ambientGhosts(st, inFunc, func(name string, g ghost) { a.declareGhost(scopeID, name, g) })
	}
}

// checkAmbientScope checks the redeclarations among the declarations of a
// namespace or module body, nested bodies each in their own scope.
func (a *analyzer) checkAmbientScope(decls []Stmt) {
	ghosts := make(map[string]ghost)
	for _, st := range decls {
		if e, ok := st.(*EmptyStmt); ok && e.AmbientScope {
			a.checkAmbientScope(e.Ambient)
			continue
		}
		ambientGhosts(st, true, func(name string, g ghost) { a.addGhost(ghosts, name, g) })
	}
}

func (a *analyzer) pushScope(parent int, isFunc bool) int {
	// Allocate a new scope linked to parent and inheriting or starting a function scope.
	id := len(a.info.scopes)
	fnSc := int32(id)
	if !isFunc && parent >= 0 {
		fnSc = a.info.scopes[parent].fnScope
	}
	a.info.scopes = append(a.info.scopes, scope{
		parent:  int32(parent),
		isFunc:  isFunc,
		fnScope: fnSc,
	})
	return id
}

func (a *analyzer) declare(scopeID int, name string, kind VarKind, pos uint32, isParam, isFuncDecl, isClass bool) symID {
	// Register a binding in scopeID (or enclosing function scope for var), checking lexical redeclarations.
	a.cancel.step()
	targetScope := scopeID
	if kind == VarKindVar {
		targetScope = int(a.info.scopes[scopeID].fnScope)
	}
	sc := &a.info.scopes[targetScope]
	if kind == VarKindVar && !isParam && pos != 0 {
		sc.recordVarDecl(name, pos, isFuncDecl, &a.extraSlab, &a.varDeclSlab)
	}
	if existing, ok := sc.lookupBinding(name); ok {
		prev := &a.info.symbols[existing]
		if prev.isImport && !isFuncDecl {
			// A const sharing an import binding makes it read-only.
			if kind == VarKindConst {
				prev.kind = VarKindConst
			}
			return existing
		}
		n := ghost{kind: kind, form: formOf(isFuncDecl, isClass), pos: pos}
		if a.redeclares(ghostOf(prev), n) {
			// Hoisting declares out of source order; acorn reports the
			// later declaration.
			a.redeclared(name, prev.declPos, pos)
		}
		a.checkGhost(sc, name, n)
		return existing
	}
	a.checkGhost(sc, name, ghost{kind: kind, form: formOf(isFuncDecl, isClass), pos: pos})

	// Allocate the next symbol id and record the symbol in its scope.
	id := symID(len(a.info.symbols))
	a.info.symbols = append(a.info.symbols, symbol{
		name:       name,
		kind:       kind,
		fnScope:    sc.fnScope,
		declPos:    pos,
		isParam:    isParam,
		isFuncDecl: isFuncDecl,
		isClass:    isClass,
		tdz:        kind == VarKindLet || kind == VarKindConst || isClass,
	})
	sc.setBinding(name, id, &a.bindingSlab)
	return id
}

// checkGhost checks a declaration n of name in sc against the ghost of the
// name there.
func (a *analyzer) checkGhost(sc *scope, name string, n ghost) {
	if sc.extra == nil {
		return
	}
	if g, ok := sc.extra.ghosts[name]; ok && a.redeclares(g, n) {
		a.redeclared(name, g.pos, n.pos)
	}
}

func (a *analyzer) resolve(scopeID int, name string) (symID, bool) {
	// Walk enclosing scopes from innermost to root to resolve name.
	for cur := int32(scopeID); cur >= 0; cur = a.info.scopes[cur].parent {
		if id, ok := a.info.scopes[cur].lookupBinding(name); ok {
			return id, true
		}
	}
	return 0, false
}

// resolveRef resolves a reference to name from scopeID. An arguments
// reference that no binding up to the nearest function that is not an arrow
// shadows resolves to that function's arguments binding, declared on first
// use; at the top level it stays a global.
func (a *analyzer) resolveRef(scopeID int, name string) (symID, bool) {
	if name != "arguments" {
		return a.resolve(scopeID, name)
	}
	for cur := int32(scopeID); cur >= 0; cur = a.info.scopes[cur].parent {
		sc := &a.info.scopes[cur]
		if id, ok := sc.lookupBinding(name); ok {
			return id, true
		}
		if !sc.ownsArgs {
			continue
		}
		id := a.declare(int(cur), name, VarKindLet, 0, false, false, false)
		a.info.symbols[id].tdz = false
		if a.info.argsSym == nil {
			a.info.argsSym = make(map[int]symID)
		}
		a.info.argsSym[int(cur)] = id
		return id, true
	}
	return 0, false
}

// resolveTarget binds new.target expression e, read from scopeID, to the
// nearest function that is not an arrow, and leaves one in a class initializer
// unbound.
func (a *analyzer) resolveTarget(e *MetaPropExpr, scopeID int) {
	// Find the scope the target belongs to.
	cur := scopeID
	for cur >= 0 && !a.info.scopes[cur].ownsArgs {
		if a.info.scopes[cur].initializer {
			return
		}
		cur = int(a.info.scopes[cur].parent)
	}
	if cur < 0 {
		return
	}

	// Declare its binding on first use, captured by an arrow that reads it.
	id, ok := a.info.targetSym[cur]
	if !ok {
		id = a.declareHidden(cur, "new.target", VarKindLet, false, false, false)
		if a.info.targetSym == nil {
			a.info.targetSym = make(map[int]symID)
		}
		a.info.targetSym[cur] = id
	}
	if a.info.scopes[scopeID].fnScope != a.info.scopes[cur].fnScope {
		a.info.symbols[id].captured = true
	}
	e.sym = uint32(id) + 1
}

func (a *analyzer) hoistStmts(stmts []Stmt, scopeID int) {
	// Pre-declare hoisted var and function declarations in the current scope.
	for _, st := range stmts {
		a.cancel.step()
		if ed, ok := st.(*ExportDecl); ok {
			if ed.Decl == nil {
				continue
			}
			st = ed.Decl
		}
		switch s := st.(type) {
		case *FuncDecl:
			if !s.Declare && s.Name != "" {
				id := a.declare(scopeID, s.Name, VarKindVar, s.NameSpan.Start, false, true, false)
				s.sym = uint32(id) + 1
			}
		case *VarDecl:
			if !s.Declare && s.Kind == VarKindVar {
				for _, d := range s.Decls {
					a.declarePattern(d.ID, scopeID, VarKindVar, false)
				}
			}
		case *BlockStmt:
			a.hoistVarsOnly(s.Body, scopeID)
		case *IfStmt:
			a.hoistVarsStmt(s.Cons, scopeID)
			if s.Alt != nil {
				a.hoistVarsStmt(s.Alt, scopeID)
			}
		case *WhileStmt:
			a.hoistVarsStmt(s.Body, scopeID)
		case *WithStmt:
			a.hoistVarsStmt(s.Body, scopeID)
		case *DoWhileStmt:
			a.hoistVarsStmt(s.Body, scopeID)
		case *ForStmt:
			if s.InitDecl != nil && s.InitDecl.Kind == VarKindVar {
				for _, d := range s.InitDecl.Decls {
					a.declarePattern(d.ID, scopeID, VarKindVar, false)
				}
			}
			a.hoistVarsStmt(s.Body, scopeID)
		case *ForInOfStmt:
			if s.LeftDecl != nil && s.LeftDecl.Kind == VarKindVar {
				for _, d := range s.LeftDecl.Decls {
					a.declarePattern(d.ID, scopeID, VarKindVar, false)
				}
			}
			a.hoistVarsStmt(s.Body, scopeID)
		case *TryStmt:
			a.hoistVarsOnly(s.Block.Body, scopeID)
			if s.Handler != nil {
				a.hoistVarsOnly(s.Handler.Body.Body, scopeID)
			}
			if s.Final != nil {
				a.hoistVarsOnly(s.Final.Body, scopeID)
			}
		case *SwitchStmt:
			for _, c := range s.Cases {
				a.hoistVarsOnly(c.Cons, scopeID)
			}
		case *LabeledStmt:
			a.hoistVarsStmt(s.Body, scopeID)
		}
	}
}

func (a *analyzer) hoistVarsOnly(stmts []Stmt, scopeID int) {
	for _, st := range stmts {
		a.hoistVarsStmt(st, scopeID)
	}
}

func (a *analyzer) hoistVarsStmt(st Stmt, scopeID int) {
	// Recursively hoist var declarations without entering nested functions.
	a.cancel.step()
	switch s := st.(type) {
	case *VarDecl:
		if !s.Declare && s.Kind == VarKindVar {
			for _, d := range s.Decls {
				a.declarePattern(d.ID, scopeID, VarKindVar, false)
			}
		}
	case *BlockStmt:
		a.hoistVarsOnly(s.Body, scopeID)
	case *IfStmt:
		a.hoistVarsStmt(s.Cons, scopeID)
		if s.Alt != nil {
			a.hoistVarsStmt(s.Alt, scopeID)
		}
	case *WhileStmt:
		a.hoistVarsStmt(s.Body, scopeID)
	case *WithStmt:
		a.hoistVarsStmt(s.Body, scopeID)
	case *DoWhileStmt:
		a.hoistVarsStmt(s.Body, scopeID)
	case *ForStmt:
		if s.InitDecl != nil && s.InitDecl.Kind == VarKindVar {
			for _, d := range s.InitDecl.Decls {
				a.declarePattern(d.ID, scopeID, VarKindVar, false)
			}
		}
		a.hoistVarsStmt(s.Body, scopeID)
	case *ForInOfStmt:
		if s.LeftDecl != nil && s.LeftDecl.Kind == VarKindVar {
			for _, d := range s.LeftDecl.Decls {
				a.declarePattern(d.ID, scopeID, VarKindVar, false)
			}
		}
		a.hoistVarsStmt(s.Body, scopeID)
	case *TryStmt:
		a.hoistVarsOnly(s.Block.Body, scopeID)
		if s.Handler != nil {
			a.hoistVarsOnly(s.Handler.Body.Body, scopeID)
		}
		if s.Final != nil {
			a.hoistVarsOnly(s.Final.Body, scopeID)
		}
	case *SwitchStmt:
		for _, c := range s.Cases {
			a.hoistVarsOnly(c.Cons, scopeID)
		}
	case *LabeledStmt:
		a.hoistVarsStmt(s.Body, scopeID)
	}
}

func (a *analyzer) declarePattern(pat Pattern, scopeID int, kind VarKind, isParam bool) {
	// Declare all identifier bindings introduced by a destructuring or simple pattern.
	if pat == nil {
		return
	}
	switch p := pat.(type) {
	case *IdentPattern:
		id := a.declare(scopeID, p.Name, kind, p.Sp.Start, isParam, false, false)
		p.sym = uint32(id) + 1
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Pattern != nil {
				a.declarePattern(el.Pattern, scopeID, kind, isParam)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			a.declarePattern(prop.Value, scopeID, kind, isParam)
		}
	}
}

// checkVarThrough checks each name pat binds as a var declared in scopeID
// against the scopes it hoists through to its function scope, as oxc's
// binder does (oxc_semantic binder.rs 40-140): a lexical binding of the name
// in one of them is a redeclaration, except a plain catch parameter, and so
// is a function the block declares under Annex B. Each
// block's lexical bindings are declared when it is entered, so one later in
// the source is found too, and the later declaration is reported. start is
// where the declarator starts, where checkVarAfterFunc reports.
func (a *analyzer) checkVarThrough(pat Pattern, start uint32, scopeID int) {
	switch p := pat.(type) {
	case *IdentPattern:
		fn := a.info.scopes[scopeID].fnScope
		a.checkVarAfterFunc(p, start, scopeID)
		for cur := int32(scopeID); cur != fn && cur >= 0; cur = a.info.scopes[cur].parent {
			if ex := a.info.scopes[cur].extra; ex != nil {
				if at, ok := ex.blockFuncs[p.Name]; ok {
					a.redeclared(p.Name, at, p.Sp.Start)
					continue
				}
			}
			id, ok := a.info.scopes[cur].lookupBinding(p.Name)
			if !ok || a.info.symbols[id].simpleCatch {
				continue
			}
			prev := &a.info.symbols[id]
			if a.redeclares(ghostOf(prev), ghost{kind: VarKindVar, pos: p.Sp.Start}) {
				a.redeclared(p.Name, prev.declPos, p.Sp.Start)
			}
		}
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Pattern != nil {
				a.checkVarThrough(el.Pattern, start, scopeID)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			a.checkVarThrough(prop.Value, start, scopeID)
		}
	}
}

// checkVarAfterFunc checks name p of a var declarator starting at start in
// scopeID, a scope nested in its function scope, as oxc's checker does
// (oxc_semantic checker/javascript.rs 582-610): when the declaration of the
// name before it in the function scope is a function, the var redeclares
// it. A var in the function's own list may follow a function in sloppy
// code; one in a block, loop, switch, catch or with may not.
func (a *analyzer) checkVarAfterFunc(p *IdentPattern, start uint32, scopeID int) {
	// Skip a var in the function's own list.
	fn := a.info.scopes[scopeID].fnScope
	if int32(scopeID) == fn {
		return
	}

	// Find the declaration of the name just before the var.
	ex := a.info.scopes[fn].extra
	if ex == nil {
		return
	}
	var last varDecl
	if ex.varDeclsMap != nil {
		if b, ok := ex.varDeclsMap[p.Name]; ok {
			if b.first.pos < p.Sp.Start && b.first.pos >= last.pos {
				last = b.first
			}
			for _, d := range b.rest {
				if d.pos < p.Sp.Start && d.pos >= last.pos {
					last = d
				}
			}
		}
	} else {
		for _, d := range ex.varDecls {
			if d.name == p.Name && d.pos < p.Sp.Start && d.pos >= last.pos {
				last = varDecl{pos: d.pos, isFunc: d.isFunc}
			}
		}
	}
	if last.isFunc {
		a.redeclared(p.Name, last.pos, start)
	}
}

func (a *analyzer) visitPatternDefaults(pat Pattern, scopeID int) {
	// Visit default-value expressions and computed property keys inside a pattern.
	if pat == nil {
		return
	}
	switch p := pat.(type) {
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Default != nil {
				a.visitExpr(el.Default, scopeID)
			}
			a.visitPatternDefaults(el.Pattern, scopeID)
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			if prop.Computed && prop.Key != nil {
				a.visitExpr(prop.Key, scopeID)
			}
			if prop.Default != nil {
				a.visitExpr(prop.Default, scopeID)
			}
			a.visitPatternDefaults(prop.Value, scopeID)
		}
	}
}

func (a *analyzer) visitStmt(st Stmt, scopeID int) {
	a.cancel.step()
	if st == nil || a.info.err != nil {
		return
	}
	// Dispatch semantic analysis across statement kinds.
	switch s := st.(type) {
	case *EmptyStmt:
		a.ambientClassErr(s.Ambient)
	case *DebuggerStmt, *UnsupportedStmt, *BreakStmt, *ContinueStmt, *ImportDecl:
		return
	case *ExportDecl:
		if s.Decl != nil {
			a.visitStmt(s.Decl, scopeID)
			switch d := s.Decl.(type) {
			case *VarDecl:
				for _, decl := range d.Decls {
					a.markPatternCaptured(decl.ID)
				}
			case *FuncDecl:
				if d.sym != 0 {
					a.info.symbols[d.sym-1].captured = true
				}
			case *ClassDecl:
				if d.sym != 0 {
					a.info.symbols[d.sym-1].captured = true
				}
			}
		}
		if s.Expr != nil {
			a.visitExpr(s.Expr, scopeID)
		}
		if s.Source == "" {
			for _, spec := range s.Specs {
				if spec.LocalIdent != nil {
					a.visitExpr(spec.LocalIdent, scopeID)
					if spec.LocalIdent.sym != 0 {
						a.info.symbols[spec.LocalIdent.sym-1].captured = true
					}
				}
			}
		}
	case *BlockStmt:
		bScope := a.pushScope(scopeID, false)
		a.hoistBlockFuncs(s.Body, bScope)
		a.hoistLexical(s.Body, bScope, false)
		for _, child := range s.Body {
			a.visitStmt(child, bScope)
		}
	case *ExprStmt:
		a.visitExpr(s.Expr, scopeID)
	case *VarDecl:
		if s.Declare {
			return
		}
		for _, d := range s.Decls {
			if s.Kind != VarKindVar && !s.hoisted {
				a.declarePattern(d.ID, scopeID, s.Kind, false)
			}
			if s.Kind == VarKindVar {
				a.checkVarThrough(d.ID, d.Sp.Start, scopeID)
			}
			if d.Init != nil {
				a.visitExpr(d.Init, scopeID)
			}
			a.visitPatternDefaults(d.ID, scopeID)
			// Record compile-time constant primitive value for simple const declarations.
			if s.Kind != VarKindVar && d.Init != nil {
				if ip, ok := d.ID.(*IdentPattern); ok && ip.sym != 0 {
					a.info.symbols[ip.sym-1].initEnd = d.Sp.End
				}
			}
			if s.Kind == VarKindConst && d.Init != nil {
				if ip, ok := d.ID.(*IdentPattern); ok && ip.sym != 0 {
					if sym := &a.info.symbols[ip.sym-1]; !sym.isImport {
						if cp, ok := a.evalConstExpr(d.Init, scopeID); ok {
							sym.setConstPrim(cp)
						}
					}
				}
			}
			// Mark var re-initialization as mutation for loop-fusion soundness.
			if s.Kind == VarKindVar && d.Init != nil {
				a.markPatternMutated(d.ID)
			}
		}
	case *FuncDecl:
		if s.Declare {
			return
		}
		// A function standing as an if branch or a label's body, outside
		// any statement list, is declared here but never defined.
		if s.sym == 0 && s.Name != "" {
			a.declareBlockFunc(s, scopeID, false)
		}
		a.visitFuncBody(s, "", s.Params, s.Body, scopeID)
	case *ClassDecl:
		if s.Declare {
			a.classErr(s.TSErr)
			return
		}
		if s.Name != "" && !s.hoisted {
			id := a.declare(scopeID, s.Name, VarKindLet, s.NameSpan.Start, false, false, true)
			s.sym = uint32(id) + 1
		}
		if s.Super != nil {
			a.visitExpr(s.Super, scopeID)
		}
		a.visitClassMembers(s.Members, scopeID, s.Super != nil)
		// The class checks run once its members are visited, so errors in
		// member bodies come first.
		a.classErr(s.TSErr)
	case *IfStmt:
		a.visitExpr(s.Test, scopeID)
		a.visitStmt(s.Cons, scopeID)
		if s.Alt != nil {
			a.visitStmt(s.Alt, scopeID)
		}
	case *WhileStmt:
		a.visitExpr(s.Test, scopeID)
		a.visitStmt(s.Body, scopeID)
	case *WithStmt:
		// oxc gives the body a scope, which a var in it hoists through.
		a.visitExpr(s.Object, scopeID)
		a.visitStmt(s.Body, a.pushScope(scopeID, false))
	case *DoWhileStmt:
		a.visitStmt(s.Body, scopeID)
		a.visitExpr(s.Test, scopeID)
	case *ForStmt:
		fScope := a.pushScope(scopeID, false)
		if s.InitDecl != nil {
			a.visitStmt(s.InitDecl, fScope)
		} else if s.InitExpr != nil {
			a.visitExpr(s.InitExpr, fScope)
		}
		if s.Test != nil {
			a.visitExpr(s.Test, fScope)
		}
		if s.Update != nil {
			a.visitExpr(s.Update, fScope)
		}
		a.visitStmt(s.Body, fScope)
	case *ForInOfStmt:
		fScope := a.pushScope(scopeID, false)
		a.visitExpr(s.Right, fScope)
		if s.LeftDecl != nil {
			a.visitStmt(s.LeftDecl, fScope)
		} else if s.LeftExpr != nil {
			a.visitAssignTarget(s.LeftExpr, fScope)
		}
		a.visitStmt(s.Body, fScope)
	case *ReturnStmt:
		if s.Arg != nil {
			a.visitExpr(s.Arg, scopeID)
		}
	case *ThrowStmt:
		a.visitExpr(s.Arg, scopeID)
	case *LabeledStmt:
		a.visitStmt(s.Body, scopeID)
	case *SwitchStmt:
		a.visitExpr(s.Disc, scopeID)
		sScope := a.pushScope(scopeID, false)
		for _, c := range s.Cases {
			a.hoistBlockFuncs(c.Cons, sScope)
		}
		for _, c := range s.Cases {
			a.hoistLexical(c.Cons, sScope, true)
		}
		for _, c := range s.Cases {
			if c.Test != nil {
				a.visitExpr(c.Test, sScope)
			}
			for _, cs := range c.Cons {
				a.visitStmt(cs, sScope)
			}
		}
	case *TryStmt:
		a.visitStmt(s.Block, scopeID)
		if s.Handler != nil {
			cScope := a.pushScope(scopeID, false)
			if s.Handler.Param != nil {
				a.declarePattern(s.Handler.Param, cScope, VarKindLet, false)
				a.visitPatternDefaults(s.Handler.Param, cScope)
			}
			if ip, ok := s.Handler.Param.(*IdentPattern); ok && ip.sym != 0 {
				a.info.symbols[ip.sym-1].simpleCatch = true
			}
			a.hoistBlockFuncs(s.Handler.Body.Body, cScope)
			a.hoistLexical(s.Handler.Body.Body, cScope, false)
			for _, cs := range s.Handler.Body.Body {
				a.visitStmt(cs, cScope)
			}
		}
		if s.Final != nil {
			a.visitStmt(s.Final, scopeID)
		}
	}
}

// hoistLexical declares the let, const and class bindings of stmts in
// scopeID before any of its statements are visited, so a reference that
// precedes its declaration, such as one in an earlier function, resolves to
// the binding and meets its dead zone. With keepCheck the bindings keep every
// read's check, as a switch's must.
func (a *analyzer) hoistLexical(stmts []Stmt, scopeID int, keepCheck bool) {
	first := len(a.info.symbols)
	for _, st := range stmts {
		a.cancel.step()
		if ed, ok := st.(*ExportDecl); ok {
			if ed.Decl == nil {
				continue
			}
			st = ed.Decl
		}
		switch s := st.(type) {
		case *VarDecl:
			if s.Declare || s.Kind == VarKindVar {
				continue
			}
			for _, d := range s.Decls {
				a.declarePattern(d.ID, scopeID, s.Kind, false)
			}
			s.hoisted = true
		case *ClassDecl:
			if s.Declare || s.Name == "" {
				continue
			}
			s.sym = uint32(a.declare(scopeID, s.Name, VarKindLet, s.NameSpan.Start, false, false, true)) + 1
			s.hoisted = true
		case *ImportDecl:
			var nsSym symID
			if a.esm {
				nsSym = a.ensureESMImportNs(scopeID, s.Source)
			}
			for _, spec := range s.Specs {
				a.declareImport(scopeID, spec.Local)
				if a.esm && spec.Local.sym != 0 {
					sid := symID(spec.Local.sym - 1)
					sym := &a.info.symbols[sid]
					sym.kind = VarKindConst
					switch spec.Kind {
					case ImportSpecNamed:
						a.info.esmImports = append(a.info.esmImports, esmImportBinding{ns: nsSym, prop: spec.Imported})
						sym.importIdx = uint32(len(a.info.esmImports))
					case ImportSpecDefault:
						a.info.esmImports = append(a.info.esmImports, esmImportBinding{ns: nsSym, prop: "default"})
						sym.importIdx = uint32(len(a.info.esmImports))
					}
				}
			}
			s.hoisted = true

		case *EmptyStmt:
			a.hoistAmbient(s, scopeID)
		case *FuncDecl:
			if s.Declare {
				// An overload signature declares its name as a function.
				ambientGhosts(s, a.info.scopes[scopeID].isFunc, func(name string, g ghost) { a.declareGhost(scopeID, name, g) })
			}
		}
	}
	for i := first; i < len(a.info.symbols); i++ {
		a.info.symbols[i].keepCheck = keepCheck
	}
}

// declareImport declares an import binding in scopeID, starting it
// undefined with no dead zone. A let, const, var or class binding of the
// name in the scope becomes the import binding; another import or a
// function declaration of the name fails.
func (a *analyzer) declareImport(scopeID int, id *IdentPattern) {
	if existing, ok := a.info.scopes[scopeID].lookupBinding(id.Name); ok {
		prev := &a.info.symbols[existing]
		if prev.isImport || prev.isFuncDecl {
			if a.info.err == nil {
				a.info.err = parseErrorAt("Identifier '"+id.Name+"' has already been declared", max(id.Sp.Start, prev.declPos))
			}
			return
		}
		prev.isImport, prev.tdz = true, false
		id.sym = uint32(existing) + 1
		return
	}
	sid := a.declare(scopeID, id.Name, VarKindLet, id.Sp.Start, false, false, false)
	a.info.symbols[sid].isImport, a.info.symbols[sid].tdz = true, false
	id.sym = uint32(sid) + 1
}

// hoistBlockFuncs declares the function declarations of block scopeID's
// statements, which the block defines when it starts.
func (a *analyzer) hoistBlockFuncs(stmts []Stmt, scopeID int) {
	for _, st := range stmts {
		if fd, ok := st.(*FuncDecl); ok && !fd.Declare && fd.Name != "" {
			fd.sym = uint32(a.declareBlockFunc(fd, scopeID, true)) + 1
		}
	}
}

// declareBlockFunc declares function fd found in block scopeID: the
// binding hoistAnnexB chose for it, which the block maps its name to as well
// so its references reach it past any scope between that shadows the name,
// or else a binding of the block's own. When the block binds the name
// already, as a catch parameter may, a function of its list (listed) fails
// as a redeclaration, and an if branch or label body leaves the binding.
func (a *analyzer) declareBlockFunc(fd *FuncDecl, scopeID int, listed bool) symID {
	sc := &a.info.scopes[scopeID]
	if fd.annexSym != 0 {
		id := symID(fd.annexSym - 1)
		prev, bound := sc.lookupBinding(fd.Name)
		switch {
		case !bound:
			sc.setBinding(fd.Name, id, &a.bindingSlab)
			ex := sc.ensureExtra(&a.extraSlab)
			if ex.blockFuncs == nil {
				ex.blockFuncs = make(map[string]uint32)
			}
			ex.blockFuncs[fd.Name] = fd.NameSpan.Start
		case prev != id && listed && a.info.err == nil:
			a.info.err = parseErrorAt("Identifier '"+fd.Name+"' has already been declared", fd.NameSpan.Start)
		}
		return id
	}
	return a.declare(scopeID, fd.Name, VarKindLet, fd.NameSpan.Start, false, true, false)
}

// hoistAnnexB declares in function scope fnScope the bindings of the
// functions its blocks declare, before any reference resolves, walking
// stmts in source order as oxc's binder does. A function standing as an if
// branch or label body of the function's own list binds a var there. One in
// a block, when it is a plain function in sloppy code, binds the name in
// fnScope too (Annex B), unless fnScope bound it at a point before the
// function: a binding there after it is shared when it is a var or
// function, and a lexical one fails as a redeclaration. Functions of the
// same name in one block share the binding.
func (a *analyzer) hoistAnnexB(stmts []Stmt, fnScope int) {
	for _, st := range stmts {
		a.annexStmt(st, fnScope, nil, false)
	}
}

// annexStmt walks statement st of hoistAnnexB. moved points to the lazily
// allocated map of names moved from the block whose list holds st, or is nil
// for the function's own list; sub marks st as an if branch, loop or label body.
func (a *analyzer) annexStmt(st Stmt, fnScope int, moved *map[string]symID, sub bool) {
	a.cancel.step()
	switch s := st.(type) {
	case *FuncDecl:
		if s.Declare || s.Name == "" {
			return
		}
		pos := s.NameSpan.Start
		switch {
		case moved == nil && sub:
			s.annexSym = uint32(a.declare(fnScope, s.Name, VarKindVar, pos, false, true, false)) + 1
		case moved == nil, !s.Sloppy, s.Async, s.Generator:
		default:
			if *moved != nil {
				if id, ok := (*moved)[s.Name]; ok {
					s.annexSym = uint32(id) + 1
					return
				}
			}
			prev, bound := a.info.scopes[fnScope].lookupBinding(s.Name)
			if bound && a.info.symbols[prev].declPos < pos {
				return
			}
			id := a.declare(fnScope, s.Name, VarKindVar, pos, false, true, false)
			if *moved == nil {
				*moved = make(map[string]symID)
			}
			(*moved)[s.Name] = id
			s.annexSym = uint32(id) + 1
		}
	case *BlockStmt:
		a.annexList(s.Body, fnScope)
	case *IfStmt:
		a.annexStmt(s.Cons, fnScope, moved, true)
		if s.Alt != nil {
			a.annexStmt(s.Alt, fnScope, moved, true)
		}
	case *WhileStmt:
		a.annexStmt(s.Body, fnScope, moved, true)
	case *WithStmt:
		a.annexStmt(s.Body, fnScope, moved, true)
	case *DoWhileStmt:
		a.annexStmt(s.Body, fnScope, moved, true)
	case *ForStmt:
		var loopMoved map[string]symID
		a.annexStmt(s.Body, fnScope, &loopMoved, true)
	case *ForInOfStmt:
		var loopMoved map[string]symID
		a.annexStmt(s.Body, fnScope, &loopMoved, true)
	case *LabeledStmt:
		a.annexStmt(s.Body, fnScope, moved, true)
	case *TryStmt:
		a.annexList(s.Block.Body, fnScope)
		if s.Handler != nil {
			a.annexList(s.Handler.Body.Body, fnScope)
		}
		if s.Final != nil {
			a.annexList(s.Final.Body, fnScope)
		}
	case *SwitchStmt:
		var swMoved map[string]symID
		for _, c := range s.Cases {
			for _, cs := range c.Cons {
				a.annexStmt(cs, fnScope, &swMoved, false)
			}
		}
	}
}

// annexList walks the statements of one block for hoistAnnexB.
func (a *analyzer) annexList(stmts []Stmt, fnScope int) {
	var moved map[string]symID
	for _, st := range stmts {
		a.annexStmt(st, fnScope, &moved, false)
	}
}

// visitFuncBody visits function node in outerScope. A named function
// expression's name binds in a scope of its own between the function and
// outerScope, which the parameters and body declarations shadow; it lives in
// the function's frame, recorded in nodeSym under node.
func (a *analyzer) visitFuncBody(node Node, name string, params []FuncParam, body *BlockStmt, outerScope int) {
	// Create the function scope, under the name's scope when it has one.
	fScope := a.pushScope(outerScope, true)
	setNodeScope(node, fScope)
	_, isArrow := node.(*ArrowExpr)
	a.info.scopes[fScope].ownsArgs = !isArrow
	if name != "" {
		nScope := a.pushScope(outerScope, false)
		a.info.scopes[nScope].fnScope = int32(fScope)
		a.info.scopes[fScope].parent = int32(nScope)
		setNodeSym(node, a.declare(nScope, name, VarKindConst, node.Span().Start, false, false, false))
	}

	// Declare every parameter before any default runs, so a default sees the
	// later parameters. Past the plain prefix of the list, a parameter binds
	// in order after defaults may run, so it starts in its dead zone.
	prefix := true
	for _, param := range params {
		_, ident := param.Pattern.(*IdentPattern)
		prefix = prefix && ident && param.Default == nil && !param.Rest
		first := symID(len(a.info.symbols))
		a.declarePattern(param.Pattern, fScope, VarKindVar, true)
		for id := first; !prefix && int(id) < len(a.info.symbols); id++ {
			a.info.symbols[id].tdz = true
		}
	}

	// Walk the defaults, hoist the body's declarations and walk it.
	for _, param := range params {
		if param.Default != nil {
			a.visitExpr(param.Default, fScope)
		}
		a.visitPatternDefaults(param.Pattern, fScope)
	}
	if body != nil {
		a.hoistStmts(body.Body, fScope)
		a.hoistLexical(body.Body, fScope, false)
		a.hoistAnnexB(body.Body, fScope)
		for _, st := range body.Body {
			a.visitStmt(st, fScope)
		}
	}
}

// visitClassMembers visits a class body in scopeID. Instance fields share a
// function scope of their own, keyed in fnScopeOf by the first instance field,
// as static fields do by the first static field: the compiler gives each group
// an initializer function. A computed field key is evaluated once, when the
// class is defined, into a hidden binding the initializer captures, recorded
// in nodeSym under its member. A derived class's constructor keeps this in a
// captured binding named "this", recorded in thisSym, which keeps its checks
// because super() may run conditionally.
// classErr reports a class's TypeScript check error, unless an error came
// first.
func (a *analyzer) classErr(err *CompileError) {
	if err != nil && a.info.err == nil {
		a.info.err = err
	}
}

// ambientClassErr reports the TypeScript check error of the first class
// among ambient declarations decls, which the analyzer does not otherwise
// visit, looking into ambient namespace bodies.
func (a *analyzer) ambientClassErr(decls []Stmt) {
	for _, d := range decls {
		switch d := d.(type) {
		case *ClassDecl:
			a.classErr(d.TSErr)
		case *EmptyStmt:
			a.ambientClassErr(d.Ambient)
		}
	}
}

func (a *analyzer) visitClassMembers(members []ClassMember, scopeID int, derived bool) {
	scopeID = a.declarePrivateNames(members, scopeID)
	instScope, staticScope := -1, -1
	for i := range members {
		// An initializer function runs the member's group.
		m := &members[i]
		if classInitialized(m) {
			sc := &instScope
			if m.Static {
				sc = &staticScope
			}
			if *sc < 0 {
				*sc = a.pushScope(scopeID, true)
				a.info.scopes[*sc].initializer = true
				m.scopeID = int32(*sc) + 1
			}
		}
		if m.Kind != ClassField {
			a.visitClassMember(m, scopeID)
			if derived && m.Kind == ClassMethod && !m.Static && !m.Computed && m.KeyName == "constructor" && m.Method != nil {
				id := a.declare(int(m.Method.scopeID-1), "this", VarKindLet, m.Sp.Start, false, false, false)
				a.info.symbols[id].captured = true
				a.info.symbols[id].keepCheck = true
				m.Method.thisSym = uint32(id) + 1
			}
			continue
		}
		if m.Computed && m.Key != nil {
			a.visitExpr(m.Key, scopeID)
			var keyBuf [20]byte
			keyBytes := append(keyBuf[:0], "%key"...)
			keyBytes = strconv.AppendUint(keyBytes, uint64(m.Sp.Start), 10)
			id := a.declare(scopeID, string(keyBytes), VarKindLet, m.Sp.Start, false, false, false)
			a.info.symbols[id].captured = true
			m.sym = uint32(id) + 1
		}
		if m.Value != nil && m.Static {
			a.visitExpr(m.Value, staticScope)
		} else if m.Value != nil {
			a.visitExpr(m.Value, instScope)
		}
	}
}

func (a *analyzer) visitClassMember(m *ClassMember, scopeID int) {
	// Visit computed method keys, methods, and static blocks.
	if m.Computed && m.Key != nil {
		a.visitExpr(m.Key, scopeID)
	}
	if m.Method != nil {
		a.visitFuncBody(m.Method, "", m.Method.Params, m.Method.Body, scopeID)
	}
	if m.StaticBody != nil {
		sScope := a.pushScope(scopeID, true)
		a.info.scopes[sScope].initializer = true
		m.StaticBody.scopeID = int32(sScope) + 1
		a.hoistStmts(m.StaticBody.Body, sScope)
		a.hoistLexical(m.StaticBody.Body, sScope, false)
		a.hoistAnnexB(m.StaticBody.Body, sScope)
		for _, st := range m.StaticBody.Body {
			a.visitStmt(st, sScope)
		}
	}
}

func (a *analyzer) visitExpr(expr Expr, scopeID int) {
	a.cancel.step()
	if expr == nil || a.info.err != nil {
		return
	}
	// Resolve identifier references, captures, and nested expressions.
	switch e := expr.(type) {
	case *PrivateNameExpr:
		if sid, ok := a.resolve(scopeID, e.Name); ok {
			e.sym = uint32(sid) + 1
		}
	case *MetaPropExpr:
		if a.standard && e.Meta == "new" {
			a.resolveTarget(e, scopeID)
		}
	case *IdentExpr:
		if sid, ok := a.resolveRef(scopeID, e.Name); ok {
			e.sym = uint32(sid) + 1
			sym := &a.info.symbols[sid]
			if sym.firstRef == 0 || e.Sp.Start < sym.firstRef-1 {
				sym.firstRef = e.Sp.Start + 1
			}
			if sym.fnScope != a.info.scopes[scopeID].fnScope {
				sym.captured = true
			}
		}
	case *ParenExpr:
		a.visitExpr(e.Expr, scopeID)
	case *ChainExpr:
		a.visitExpr(e.Expr, scopeID)
	case *SpreadExpr:
		a.visitExpr(e.Arg, scopeID)
	case *UnaryExpr:
		a.visitExpr(e.Arg, scopeID)
	case *UpdateExpr:
		a.visitAssignTarget(e.Arg, scopeID)
	case *BinaryExpr:
		a.visitExpr(e.Left, scopeID)
		a.visitExpr(e.Right, scopeID)
	case *LogicalExpr:
		a.visitExpr(e.Left, scopeID)
		a.visitExpr(e.Right, scopeID)
	case *CondExpr:
		a.visitExpr(e.Test, scopeID)
		a.visitExpr(e.Cons, scopeID)
		a.visitExpr(e.Alt, scopeID)
	case *AssignExpr:
		a.visitAssignTarget(e.Left, scopeID)
		a.visitExpr(e.Right, scopeID)
	case *SeqExpr:
		for _, sub := range e.Exprs {
			a.visitExpr(sub, scopeID)
		}
	case *MemberExpr:
		a.visitExpr(e.Object, scopeID)
		if e.Computed {
			a.visitExpr(e.Property, scopeID)
		}
	case *CallExpr:
		// Track calls to hoisted functions so early calls prevent unsafe const folding.
		if id, ok := unwrapParens(e.Callee).(*IdentExpr); ok {
			if sid, found := a.resolve(scopeID, id.Name); found && a.info.symbols[sid].isFuncDecl {
				if a.fnCallBefore == nil {
					a.fnCallBefore = make(map[symID]uint32)
				}
				if prev, exists := a.fnCallBefore[sid]; !exists || e.Sp.Start < prev {
					a.fnCallBefore[sid] = e.Sp.Start
				}
			}
		}
		a.visitExpr(e.Callee, scopeID)
		for _, arg := range e.Args {
			a.visitExpr(arg, scopeID)
		}
	case *NewExpr:
		a.visitExpr(e.Callee, scopeID)
		for _, arg := range e.Args {
			a.visitExpr(arg, scopeID)
		}
	case *AwaitExpr:
		a.visitExpr(e.Arg, scopeID)
	case *YieldExpr:
		if e.Arg != nil {
			a.visitExpr(e.Arg, scopeID)
		}
	case *ArrayExpr:
		for _, el := range e.Elems {
			if el != nil {
				a.visitExpr(el, scopeID)
			}
		}
	case *ObjectExpr:
		for _, prop := range e.Props {
			if prop.Computed && prop.Key != nil {
				a.visitExpr(prop.Key, scopeID)
			}
			a.visitExpr(prop.Value, scopeID)
		}
	case *TemplateExpr:
		for _, sub := range e.Exprs {
			a.visitExpr(sub, scopeID)
		}
	case *TaggedTemplateExpr:
		a.visitExpr(e.Tag, scopeID)
		a.visitExpr(e.Quasi, scopeID)
	case *ImportCallExpr:
		a.visitExpr(e.Source, scopeID)
		a.visitExpr(e.Options, scopeID)
	case *FuncExpr:
		name := e.Name
		if e.Method {
			name = ""
		}
		a.visitFuncBody(e, name, e.Params, e.Body, scopeID)
	case *ArrowExpr:
		a.visitFuncBody(e, "", e.Params, e.BodyStmt, scopeID)
		if e.BodyExpr != nil {
			a.visitExpr(e.BodyExpr, int(e.scopeID-1))
		}
	case *ClassExpr:
		cScope := a.pushScope(scopeID, false)
		if e.Name != "" {
			e.sym = uint32(a.declare(cScope, e.Name, VarKindConst, e.Sp.Start, false, false, true)) + 1
		}
		if e.Super != nil {
			a.visitExpr(e.Super, cScope)
		}
		a.visitClassMembers(e.Members, cScope, e.Super != nil)
		a.classErr(e.TSErr)
	}
}

func (a *analyzer) visitAssignTarget(expr Expr, scopeID int) {
	// Mark assigned identifiers as mutated and visit any nested target expressions.
	switch t := unwrapParens(expr).(type) {
	case *IdentExpr:
		a.visitExpr(t, scopeID)
		if t.sym != 0 {
			a.info.symbols[t.sym-1].mutated = true
		}
	case *ArrayExpr:
		for _, el := range t.Elems {
			if el == nil {
				continue
			}
			if sp, ok := el.(*SpreadExpr); ok {
				a.visitAssignTarget(sp.Arg, scopeID)
			} else if as, ok := el.(*AssignExpr); ok && as.Op == "=" {
				a.visitAssignTarget(as.Left, scopeID)
				a.visitExpr(as.Right, scopeID)
			} else {
				a.visitAssignTarget(el, scopeID)
			}
		}
	case *ObjectExpr:
		for _, prop := range t.Props {
			if prop.Kind == ObjPropSpread {
				a.visitAssignTarget(prop.Value, scopeID)
				continue
			}
			if prop.Computed && prop.Key != nil {
				a.visitExpr(prop.Key, scopeID)
			}
			if as, ok := prop.Value.(*AssignExpr); ok && as.Op == "=" {
				a.visitAssignTarget(as.Left, scopeID)
				a.visitExpr(as.Right, scopeID)
			} else {
				a.visitAssignTarget(prop.Value, scopeID)
			}
		}
	default:
		a.visitExpr(expr, scopeID)
	}
}

func (a *analyzer) markPatternMutated(pat Pattern) {
	switch p := pat.(type) {
	case *IdentPattern:
		if p.sym != 0 {
			a.info.symbols[p.sym-1].mutated = true
		}
	case *ArrayPattern:
		for _, el := range p.Elems {
			a.markPatternMutated(el.Pattern)
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			a.markPatternMutated(prop.Value)
		}
	}
}

func jsToInt32(n float64) int32 {
	// Implement ECMAScript ToInt32: NaN, ±Inf, and ±0 yield 0; otherwise wrap modulo 2^32.
	if math.IsNaN(n) || math.IsInf(n, 0) || n == 0 {
		return 0
	}
	t := math.Trunc(n)
	rem := math.Mod(t, 4294967296.0)
	if rem < 0 {
		rem += 4294967296.0
	}
	return int32(uint32(rem))
}

func jsPow(base, exp float64) float64 {
	// Handle ECMAScript ** edge cases where Go's math.Pow differs.
	if math.IsNaN(exp) {
		return math.NaN()
	}
	if math.Abs(base) == 1 && math.IsInf(exp, 0) {
		return math.NaN()
	}
	return math.Pow(base, exp)
}

func (a *analyzer) evalConstExpr(expr Expr, scopeID int) (constPrim, bool) {
	nodes := 0
	return evalConstExprBounded(expr, 0, &nodes, func(e *IdentExpr) (constPrim, bool) {
		// Resolve unshadowed primitive globals and earlier const bindings in scope.
		if e.Name == "undefined" {
			if _, shadowed := a.resolve(scopeID, "undefined"); !shadowed {
				return constPrim{kind: constPrimUndef}, true
			}
		}
		if e.Name == "NaN" {
			if _, shadowed := a.resolve(scopeID, "NaN"); !shadowed {
				return numConstPrim(math.NaN()), true
			}
		}
		if e.Name == "Infinity" {
			if _, shadowed := a.resolve(scopeID, "Infinity"); !shadowed {
				return numConstPrim(math.Inf(1)), true
			}
		}
		if sid, ok := a.resolve(scopeID, e.Name); ok {
			sym := &a.info.symbols[sid]
			if sym.kind == VarKindConst && sym.constKind != constPrimNone && sym.declPos < e.Sp.Start {
				return sym.constPrimVal(), true
			}
		}
		return constPrim{}, false
	})
}

func evalConstExprCompile(sem *semanticInfo, expr Expr) (constPrim, bool) {
	nodes := 0
	return evalConstExprBounded(expr, 0, &nodes, func(e *IdentExpr) (constPrim, bool) {
		if e.sym != 0 {
			sym := &sem.symbols[e.sym-1]
			if sym.safeFold {
				return sym.constPrimVal(), true
			}
			return constPrim{}, false
		}
		switch e.Name {
		case "undefined":
			return constPrim{kind: constPrimUndef}, true
		case "NaN":
			return numConstPrim(math.NaN()), true
		case "Infinity":
			return numConstPrim(math.Inf(1)), true
		}
		return constPrim{}, false
	})
}

func evalConstExprBounded(expr Expr, depth int, nodes *int, resolveIdent func(*IdentExpr) (constPrim, bool)) (constPrim, bool) {
	// Evaluate pure primitive constant expressions within depth and node budgets.
	if expr == nil || depth > maxConstFoldDepth {
		return constPrim{}, false
	}
	*nodes++
	if *nodes > maxConstFoldNodes {
		return constPrim{}, false
	}
	switch e := unwrapParens(expr).(type) {
	case *NumLit:
		return numConstPrim(e.Val), true
	case *BoolLit:
		return constPrim{kind: constPrimBool, b: e.Val}, true
	case *NullLit:
		return constPrim{kind: constPrimNull}, true
	case *IdentExpr:
		return resolveIdent(e)
	case *UnaryExpr:
		v, ok := evalConstExprBounded(e.Arg, depth+1, nodes, resolveIdent)
		if !ok {
			return constPrim{}, false
		}
		switch e.Op {
		case "-":
			if v.kind == constPrimNum {
				return numConstPrim(-v.num), true
			}
		case "+":
			if v.kind == constPrimNum {
				return numConstPrim(v.num), true
			}
		case "!":
			if v.kind == constPrimBool {
				return constPrim{kind: constPrimBool, b: !v.b}, true
			}
		case "~":
			if v.kind == constPrimNum {
				return numConstPrim(float64(^jsToInt32(v.num))), true
			}
		case "void":
			return constPrim{kind: constPrimUndef}, true
		}
	case *BinaryExpr:
		lv, lok := evalConstExprBounded(e.Left, depth+1, nodes, resolveIdent)
		rv, rok := evalConstExprBounded(e.Right, depth+1, nodes, resolveIdent)
		if !lok || !rok || lv.kind != constPrimNum || rv.kind != constPrimNum {
			return constPrim{}, false
		}
		switch e.Op {
		case "+":
			return numConstPrim(lv.num + rv.num), true
		case "-":
			return numConstPrim(lv.num - rv.num), true
		case "*":
			return numConstPrim(lv.num * rv.num), true
		case "/":
			return numConstPrim(lv.num / rv.num), true
		case "%":
			return numConstPrim(math.Mod(lv.num, rv.num)), true
		case "**":
			return numConstPrim(jsPow(lv.num, rv.num)), true
		}
	}
	return constPrim{}, false
}

func (a *analyzer) finalizeConstFolding() {
	// Find the first call of a hoisted function in each function scope.
	var firstCall map[int]uint32
	if len(a.fnCallBefore) > 0 {
		firstCall = make(map[int]uint32)
		for fnSymID, callPos := range a.fnCallBefore {
			scope := int(a.info.symbols[fnSymID].fnScope)
			if first, ok := firstCall[scope]; !ok || callPos < first {
				firstCall[scope] = callPos
			}
		}
	}

	// Fold constants that cannot be observed before initialization. A read
	// placed before the declarator ends, such as a default in an earlier
	// pattern or an arrow called early, must see the dead zone, so such a
	// binding keeps its checked load. So does one declared after the first call
	// of a hoisted function in its function scope, which may read it.
	for i := range a.info.symbols {
		a.cancel.step()
		sym := &a.info.symbols[i]
		if sym.kind != VarKindConst || sym.constKind == constPrimNone || sym.earlyRef || sym.mutated {
			continue
		}
		if first, ok := firstCall[int(sym.fnScope)]; ok && first < sym.declPos {
			continue
		}
		sym.safeFold = true
	}
}

package compiler

// astArena slab-allocates AST nodes and child slices for one parse pass so
// large source files avoid millions of small pointer-bearing heap objects.
type astArena struct {
	// scale is the chunk multiplier derived from the input source length.
	scale int

	// identExprs holds the current slab tail for IdentExpr nodes.
	identExprs growSlab[IdentExpr]
	// memberExprs holds the current slab tail for MemberExpr nodes.
	memberExprs growSlab[MemberExpr]
	// callExprs holds the current slab tail for CallExpr nodes.
	callExprs growSlab[CallExpr]
	// binaryExprs holds the current slab tail for BinaryExpr nodes.
	binaryExprs growSlab[BinaryExpr]
	// logicalExprs holds the current slab tail for LogicalExpr nodes.
	logicalExprs growSlab[LogicalExpr]
	// assignExprs holds the current slab tail for AssignExpr nodes.
	assignExprs growSlab[AssignExpr]
	// unaryExprs holds the current slab tail for UnaryExpr nodes.
	unaryExprs growSlab[UnaryExpr]
	// updateExprs holds the current slab tail for UpdateExpr nodes.
	updateExprs growSlab[UpdateExpr]
	// condExprs holds the current slab tail for CondExpr nodes.
	condExprs growSlab[CondExpr]
	// parenExprs holds the current slab tail for ParenExpr nodes.
	parenExprs growSlab[ParenExpr]
	// chainExprs holds the current slab tail for ChainExpr nodes.
	chainExprs growSlab[ChainExpr]
	// spreadExprs holds the current slab tail for SpreadExpr nodes.
	spreadExprs growSlab[SpreadExpr]
	// strLits holds the current slab tail for StrLit nodes.
	strLits growSlab[StrLit]
	// numLits holds the current slab tail for NumLit nodes.
	numLits growSlab[NumLit]
	// boolLits holds the current slab tail for BoolLit nodes.
	boolLits growSlab[BoolLit]
	// nullLits holds the current slab tail for NullLit nodes.
	nullLits growSlab[NullLit]
	// thisExprs holds the current slab tail for ThisExpr nodes.
	thisExprs growSlab[ThisExpr]
	// superExprs holds the current slab tail for SuperExpr nodes.
	superExprs growSlab[SuperExpr]
	// arrayExprs holds the current slab tail for ArrayExpr nodes.
	arrayExprs growSlab[ArrayExpr]
	// objectExprs holds the current slab tail for ObjectExpr nodes.
	objectExprs growSlab[ObjectExpr]
	// templateExprs holds the current slab tail for TemplateExpr nodes.
	templateExprs growSlab[TemplateExpr]
	// taggedTemplateExprs holds the current slab tail for TaggedTemplateExpr nodes.
	taggedTemplateExprs growSlab[TaggedTemplateExpr]
	// newExprs holds the current slab tail for NewExpr nodes.
	newExprs growSlab[NewExpr]
	// funcExprs holds the current slab tail for FuncExpr nodes.
	funcExprs growSlab[FuncExpr]
	// arrowExprs holds the current slab tail for ArrowExpr nodes.
	arrowExprs growSlab[ArrowExpr]
	// varDecls holds the current slab tail for VarDecl nodes.
	varDecls growSlab[VarDecl]
	// blockStmts holds the current slab tail for BlockStmt nodes.
	blockStmts growSlab[BlockStmt]
	// exprStmts holds the current slab tail for ExprStmt nodes.
	exprStmts growSlab[ExprStmt]
	// returnStmts holds the current slab tail for ReturnStmt nodes.
	returnStmts growSlab[ReturnStmt]
	// ifStmts holds the current slab tail for IfStmt nodes.
	ifStmts growSlab[IfStmt]
	// forStmts holds the current slab tail for ForStmt nodes.
	forStmts growSlab[ForStmt]
	// forInOfStmts holds the current slab tail for ForInOfStmt nodes.
	forInOfStmts growSlab[ForInOfStmt]
	// identPatterns holds the current slab tail for IdentPattern nodes.
	identPatterns growSlab[IdentPattern]
	// arrayPatterns holds the current slab tail for ArrayPattern nodes.
	arrayPatterns growSlab[ArrayPattern]
	// objectPatterns holds the current slab tail for ObjectPattern nodes.
	objectPatterns growSlab[ObjectPattern]
	// funcDecls holds the current slab tail for FuncDecl nodes.
	funcDecls growSlab[FuncDecl]
	// classDecls holds the current slab tail for ClassDecl nodes.
	classDecls growSlab[ClassDecl]
	// exportDecls holds the current slab tail for ExportDecl nodes.
	exportDecls growSlab[ExportDecl]
	// spreadCommas holds the current slab tail for SpreadComma records.
	spreadCommas growSlab[SpreadComma]
	// switchStmts holds the current slab tail for SwitchStmt nodes.
	switchStmts growSlab[SwitchStmt]
	// tryStmts holds the current slab tail for TryStmt nodes.
	tryStmts growSlab[TryStmt]
	// catchClauses holds the current slab tail for CatchClause nodes.
	catchClauses growSlab[CatchClause]
	// emptyStmts holds the current slab tail for EmptyStmt nodes.
	emptyStmts growSlab[EmptyStmt]

	// exprSlice holds the current slab tail for []Expr child slices.
	exprSlice growSlab[Expr]
	// stmtSlice holds the current slab tail for []Stmt child slices.
	stmtSlice growSlab[Stmt]
	// objPropSlice holds the current slab tail for []ObjProp slices.
	objPropSlice growSlab[ObjProp]
	// varDeclSlice holds the current slab tail for []VarDeclarator slices.
	varDeclSlice growSlab[VarDeclarator]
	// paramSlice holds the current slab tail for []FuncParam slices.
	paramSlice growSlab[FuncParam]
	// strSlice holds the current slab tail for []string slices.
	strSlice growSlab[string]
	// arrPatElemSlice holds the current slab tail for []ArrayPatternElem slices.
	arrPatElemSlice growSlab[ArrayPatternElem]
	// objPatPropSlice holds the current slab tail for []ObjectPatternProp slices.
	objPatPropSlice growSlab[ObjectPatternProp]
	// switchCaseSlice holds the current slab tail for []SwitchCase slices.
	switchCaseSlice growSlab[SwitchCase]
	// classMemberSlice holds the current slab tail for []ClassMember slices.
	classMemberSlice growSlab[ClassMember]
	// importDecls holds the current slab for ImportDecl nodes.
	importDecls growSlab[ImportDecl]
	// importSpecSlice holds the current slab for []ImportSpec slices.
	importSpecSlice growSlab[ImportSpec]
}

// init sizes arena chunk allocations for a source string of srcLen bytes.
func (a *astArena) init(srcLen int) {
	switch {
	case srcLen >= 65536:
		a.scale = 16
	case srcLen >= 8192:
		a.scale = 8
	case srcLen >= 1024:
		a.scale = 4
	default:
		a.scale = 1
	}
}

// chunkSize returns the maximum slab capacity for a type whose base chunk count is base.
func (a *astArena) chunkSize(base int) int {
	if a.scale <= 1 {
		return base
	}
	return base * a.scale
}

// firstNode returns the initial slab size for an AST node type, staying small
// for multi-module compiles while ramping quickly on large single bundles.
func (a *astArena) firstNode(base int) int {
	if a.scale >= 16 {
		return base * 4
	}
	if a.scale >= 8 {
		return min(base, 8)
	}
	return min(base, 4)
}

// firstSlice returns the initial slab size for a child slice type.
func (a *astArena) firstSlice(base int) int {
	if a.scale >= 16 {
		return base * 4
	}
	if a.scale >= 8 {
		return min(base, 16)
	}
	return min(base, 8)
}

// identExpr allocates an IdentExpr in the arena.
func (a *astArena) identExpr(v IdentExpr) *IdentExpr {
	return a.identExprs.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// memberExpr allocates a MemberExpr in the arena.
func (a *astArena) memberExpr(v MemberExpr) *MemberExpr {
	return a.memberExprs.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// callExpr allocates a CallExpr in the arena.
func (a *astArena) callExpr(v CallExpr) *CallExpr {
	return a.callExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// binaryExpr allocates a BinaryExpr in the arena.
func (a *astArena) binaryExpr(v BinaryExpr) *BinaryExpr {
	return a.binaryExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// logicalExpr allocates a LogicalExpr in the arena.
func (a *astArena) logicalExpr(v LogicalExpr) *LogicalExpr {
	return a.logicalExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// assignExpr allocates an AssignExpr in the arena.
func (a *astArena) assignExpr(v AssignExpr) *AssignExpr {
	return a.assignExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// unaryExpr allocates a UnaryExpr in the arena.
func (a *astArena) unaryExpr(v UnaryExpr) *UnaryExpr {
	return a.unaryExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// updateExpr allocates an UpdateExpr in the arena.
func (a *astArena) updateExpr(v UpdateExpr) *UpdateExpr {
	return a.updateExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// condExpr allocates a CondExpr in the arena.
func (a *astArena) condExpr(v CondExpr) *CondExpr {
	return a.condExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// parenExpr allocates a ParenExpr in the arena.
func (a *astArena) parenExpr(v ParenExpr) *ParenExpr {
	return a.parenExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// chainExpr allocates a ChainExpr in the arena.
func (a *astArena) chainExpr(v ChainExpr) *ChainExpr {
	return a.chainExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// spreadExpr allocates a SpreadExpr in the arena.
func (a *astArena) spreadExpr(v SpreadExpr) *SpreadExpr {
	return a.spreadExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// strLit allocates a StrLit in the arena.
func (a *astArena) strLit(v StrLit) *StrLit {
	return a.strLits.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// numLit allocates a NumLit in the arena.
func (a *astArena) numLit(v NumLit) *NumLit {
	return a.numLits.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// boolLit allocates a BoolLit in the arena.
func (a *astArena) boolLit(v BoolLit) *BoolLit {
	return a.boolLits.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// nullLit allocates a NullLit in the arena.
func (a *astArena) nullLit(v NullLit) *NullLit {
	return a.nullLits.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// thisExpr allocates a ThisExpr in the arena.
func (a *astArena) thisExpr(v ThisExpr) *ThisExpr {
	return a.thisExprs.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// superExpr allocates a SuperExpr in the arena.
func (a *astArena) superExpr(v SuperExpr) *SuperExpr {
	return a.superExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// arrayExpr allocates an ArrayExpr in the arena.
func (a *astArena) arrayExpr(v ArrayExpr) *ArrayExpr {
	return a.arrayExprs.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// objectExpr allocates an ObjectExpr in the arena.
func (a *astArena) objectExpr(v ObjectExpr) *ObjectExpr {
	return a.objectExprs.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// templateExpr allocates a TemplateExpr in the arena.
func (a *astArena) templateExpr(v TemplateExpr) *TemplateExpr {
	return a.templateExprs.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// taggedTemplateExpr allocates a TaggedTemplateExpr in the arena.
func (a *astArena) taggedTemplateExpr(v TaggedTemplateExpr) *TaggedTemplateExpr {
	return a.taggedTemplateExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// newExpr allocates a NewExpr in the arena.
func (a *astArena) newExpr(v NewExpr) *NewExpr {
	return a.newExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// funcExpr allocates a FuncExpr in the arena.
func (a *astArena) funcExpr(v FuncExpr) *FuncExpr {
	return a.funcExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// arrowExpr allocates an ArrowExpr in the arena.
func (a *astArena) arrowExpr(v ArrowExpr) *ArrowExpr {
	return a.arrowExprs.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// varDecl allocates a VarDecl in the arena.
func (a *astArena) varDecl(v VarDecl) *VarDecl {
	return a.varDecls.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// blockStmt allocates a BlockStmt in the arena.
func (a *astArena) blockStmt(v BlockStmt) *BlockStmt {
	return a.blockStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// exprStmt allocates an ExprStmt in the arena.
func (a *astArena) exprStmt(v ExprStmt) *ExprStmt {
	return a.exprStmts.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// returnStmt allocates a ReturnStmt in the arena.
func (a *astArena) returnStmt(v ReturnStmt) *ReturnStmt {
	return a.returnStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// ifStmt allocates an IfStmt in the arena.
func (a *astArena) ifStmt(v IfStmt) *IfStmt {
	return a.ifStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// forStmt allocates a ForStmt in the arena.
func (a *astArena) forStmt(v ForStmt) *ForStmt {
	return a.forStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// forInOfStmt allocates a ForInOfStmt in the arena.
func (a *astArena) forInOfStmt(v ForInOfStmt) *ForInOfStmt {
	return a.forInOfStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// identPattern allocates an IdentPattern in the arena.
func (a *astArena) identPattern(v IdentPattern) *IdentPattern {
	return a.identPatterns.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// arrayPattern allocates an ArrayPattern in the arena.
func (a *astArena) arrayPattern(v ArrayPattern) *ArrayPattern {
	return a.arrayPatterns.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// objectPattern allocates an ObjectPattern in the arena.
func (a *astArena) objectPattern(v ObjectPattern) *ObjectPattern {
	return a.objectPatterns.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// funcDecl allocates a FuncDecl in the arena.
func (a *astArena) funcDecl(v FuncDecl) *FuncDecl {
	return a.funcDecls.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// classDecl allocates a ClassDecl in the arena.
func (a *astArena) classDecl(v ClassDecl) *ClassDecl {
	return a.classDecls.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// exportDecl allocates an ExportDecl in the arena.
func (a *astArena) exportDecl(v ExportDecl) *ExportDecl {
	return a.exportDecls.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// spreadComma allocates a SpreadComma in the arena slab.
func (a *astArena) spreadComma(v SpreadComma) *SpreadComma {
	return a.spreadCommas.alloc(a.firstNode(32), a.chunkSize(32), v)
}

// switchStmt allocates a SwitchStmt in the arena.
func (a *astArena) switchStmt(v SwitchStmt) *SwitchStmt {
	return a.switchStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// tryStmt allocates a TryStmt in the arena.
func (a *astArena) tryStmt(v TryStmt) *TryStmt {
	return a.tryStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// catchClause allocates a CatchClause in the arena.
func (a *astArena) catchClause(v CatchClause) *CatchClause {
	return a.catchClauses.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// emptyStmt allocates an EmptyStmt in the arena.
func (a *astArena) emptyStmt(v EmptyStmt) *EmptyStmt {
	return a.emptyStmts.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// copyExprs copies src into an arena-backed []Expr slice.
func (a *astArena) copyExprs(src []Expr) []Expr {
	return a.exprSlice.copy(a.firstSlice(64), a.chunkSize(64), src)
}

// copyStmts copies src into an arena-backed []Stmt slice.
func (a *astArena) copyStmts(src []Stmt) []Stmt {
	return a.stmtSlice.copy(a.firstSlice(64), a.chunkSize(64), src)
}

// copyObjProps copies src into an arena-backed []ObjProp slice.
func (a *astArena) copyObjProps(src []ObjProp) []ObjProp {
	return a.objPropSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// copyVarDecls copies src into an arena-backed []VarDeclarator slice.
func (a *astArena) copyVarDecls(src []VarDeclarator) []VarDeclarator {
	return a.varDeclSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// copyParams copies src into an arena-backed []FuncParam slice.
func (a *astArena) copyParams(src []FuncParam) []FuncParam {
	return a.paramSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// copyStrings copies src into an arena-backed []string slice.
func (a *astArena) copyStrings(src []string) []string {
	return a.strSlice.copy(a.firstSlice(64), a.chunkSize(64), src)
}

// copyArrayPatElems copies src into an arena-backed []ArrayPatternElem slice.
func (a *astArena) copyArrayPatElems(src []ArrayPatternElem) []ArrayPatternElem {
	return a.arrPatElemSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// copyObjPatProps copies src into an arena-backed []ObjectPatternProp slice.
func (a *astArena) copyObjPatProps(src []ObjectPatternProp) []ObjectPatternProp {
	return a.objPatPropSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// copySwitchCases copies src into an arena-backed []SwitchCase slice.
func (a *astArena) copySwitchCases(src []SwitchCase) []SwitchCase {
	return a.switchCaseSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// copyClassMembers copies src into an arena-backed []ClassMember slice.
func (a *astArena) copyClassMembers(src []ClassMember) []ClassMember {
	return a.classMemberSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// importDecl allocates an ImportDecl in the arena.
func (a *astArena) importDecl(v ImportDecl) *ImportDecl {
	return a.importDecls.alloc(a.firstNode(16), a.chunkSize(16), v)
}

// copyImportSpecs copies src into an arena-backed []ImportSpec slice.
func (a *astArena) copyImportSpecs(src []ImportSpec) []ImportSpec {
	return a.importSpecSlice.copy(a.firstSlice(32), a.chunkSize(32), src)
}

// reset clears all used slab prefixes in a and drops oversized slabs so a can
// be reused across small and medium module parses.
func (a *astArena) reset() {
	// Reset core expression node slabs.
	const maxNode = 128
	const maxSlice = 256
	resetSlab(&a.identExprs, maxNode*2)
	resetSlab(&a.memberExprs, maxNode)
	resetSlab(&a.callExprs, maxNode)
	resetSlab(&a.binaryExprs, maxNode)
	resetSlab(&a.logicalExprs, maxNode)
	resetSlab(&a.assignExprs, maxNode)

	// Reset operator and wrapper expression slabs.
	resetSlab(&a.unaryExprs, maxNode)
	resetSlab(&a.updateExprs, maxNode)
	resetSlab(&a.condExprs, maxNode)
	resetSlab(&a.parenExprs, maxNode)
	resetSlab(&a.chainExprs, maxNode)
	resetSlab(&a.spreadExprs, maxNode)
	resetSlab(&a.thisExprs, maxNode)
	resetSlab(&a.superExprs, maxNode)

	// Reset literal and composite expression slabs.
	resetSlab(&a.strLits, maxNode)
	resetSlab(&a.numLits, maxNode)
	resetSlab(&a.boolLits, maxNode)
	resetSlab(&a.nullLits, maxNode)
	resetSlab(&a.arrayExprs, maxNode)
	resetSlab(&a.objectExprs, maxNode)
	resetSlab(&a.templateExprs, maxNode)
	resetSlab(&a.taggedTemplateExprs, maxNode)

	// Reset call, function, and declaration node slabs.
	resetSlab(&a.newExprs, maxNode)
	resetSlab(&a.funcExprs, maxNode)
	resetSlab(&a.arrowExprs, maxNode)
	resetSlab(&a.varDecls, maxNode)
	resetSlab(&a.funcDecls, maxNode)
	resetSlab(&a.classDecls, maxNode)
	resetSlab(&a.exportDecls, maxNode)
	resetSlab(&a.importDecls, maxNode)

	// Reset statement node slabs.
	resetSlab(&a.blockStmts, maxNode)
	resetSlab(&a.exprStmts, maxNode)
	resetSlab(&a.returnStmts, maxNode)
	resetSlab(&a.ifStmts, maxNode)
	resetSlab(&a.forStmts, maxNode)
	resetSlab(&a.forInOfStmts, maxNode)
	resetSlab(&a.switchStmts, maxNode)
	resetSlab(&a.tryStmts, maxNode)

	// Reset pattern and misc statement slabs.
	resetSlab(&a.catchClauses, maxNode)
	resetSlab(&a.emptyStmts, maxNode)
	resetSlab(&a.spreadCommas, maxNode)
	resetSlab(&a.identPatterns, maxNode)
	resetSlab(&a.arrayPatterns, maxNode)
	resetSlab(&a.objectPatterns, maxNode)

	// Reset primary child slice slabs.
	resetSlab(&a.exprSlice, maxSlice)
	resetSlab(&a.stmtSlice, maxSlice)
	resetSlab(&a.objPropSlice, maxSlice)
	resetSlab(&a.varDeclSlice, maxSlice)
	resetSlab(&a.paramSlice, maxSlice)
	resetSlab(&a.strSlice, maxSlice)

	// Reset pattern, switch, class, and import slice slabs.
	resetSlab(&a.arrPatElemSlice, maxSlice)
	resetSlab(&a.objPatPropSlice, maxSlice)
	resetSlab(&a.switchCaseSlice, maxSlice)
	resetSlab(&a.classMemberSlice, maxSlice)
	resetSlab(&a.importSpecSlice, maxSlice)
	a.scale = 0
}

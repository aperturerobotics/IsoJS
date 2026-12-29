package compiler

// astArena slab-allocates AST nodes and child slices for one parse pass so
// large source files avoid millions of small pointer-bearing heap objects.
type astArena struct {
	// scale is the chunk multiplier derived from the input source length.
	scale int

	// identExprs holds the current slab tail for IdentExpr nodes.
	identExprs []IdentExpr
	// memberExprs holds the current slab tail for MemberExpr nodes.
	memberExprs []MemberExpr
	// callExprs holds the current slab tail for CallExpr nodes.
	callExprs []CallExpr
	// binaryExprs holds the current slab tail for BinaryExpr nodes.
	binaryExprs []BinaryExpr
	// logicalExprs holds the current slab tail for LogicalExpr nodes.
	logicalExprs []LogicalExpr
	// assignExprs holds the current slab tail for AssignExpr nodes.
	assignExprs []AssignExpr
	// unaryExprs holds the current slab tail for UnaryExpr nodes.
	unaryExprs []UnaryExpr
	// updateExprs holds the current slab tail for UpdateExpr nodes.
	updateExprs []UpdateExpr
	// condExprs holds the current slab tail for CondExpr nodes.
	condExprs []CondExpr
	// parenExprs holds the current slab tail for ParenExpr nodes.
	parenExprs []ParenExpr
	// chainExprs holds the current slab tail for ChainExpr nodes.
	chainExprs []ChainExpr
	// spreadExprs holds the current slab tail for SpreadExpr nodes.
	spreadExprs []SpreadExpr
	// strLits holds the current slab tail for StrLit nodes.
	strLits []StrLit
	// numLits holds the current slab tail for NumLit nodes.
	numLits []NumLit
	// boolLits holds the current slab tail for BoolLit nodes.
	boolLits []BoolLit
	// nullLits holds the current slab tail for NullLit nodes.
	nullLits []NullLit
	// thisExprs holds the current slab tail for ThisExpr nodes.
	thisExprs []ThisExpr
	// superExprs holds the current slab tail for SuperExpr nodes.
	superExprs []SuperExpr
	// arrayExprs holds the current slab tail for ArrayExpr nodes.
	arrayExprs []ArrayExpr
	// objectExprs holds the current slab tail for ObjectExpr nodes.
	objectExprs []ObjectExpr
	// templateExprs holds the current slab tail for TemplateExpr nodes.
	templateExprs []TemplateExpr
	// taggedTemplateExprs holds the current slab tail for TaggedTemplateExpr nodes.
	taggedTemplateExprs []TaggedTemplateExpr
	// newExprs holds the current slab tail for NewExpr nodes.
	newExprs []NewExpr
	// funcExprs holds the current slab tail for FuncExpr nodes.
	funcExprs []FuncExpr
	// arrowExprs holds the current slab tail for ArrowExpr nodes.
	arrowExprs []ArrowExpr
	// varDecls holds the current slab tail for VarDecl nodes.
	varDecls []VarDecl
	// blockStmts holds the current slab tail for BlockStmt nodes.
	blockStmts []BlockStmt
	// exprStmts holds the current slab tail for ExprStmt nodes.
	exprStmts []ExprStmt
	// returnStmts holds the current slab tail for ReturnStmt nodes.
	returnStmts []ReturnStmt
	// ifStmts holds the current slab tail for IfStmt nodes.
	ifStmts []IfStmt
	// forStmts holds the current slab tail for ForStmt nodes.
	forStmts []ForStmt
	// forInOfStmts holds the current slab tail for ForInOfStmt nodes.
	forInOfStmts []ForInOfStmt
	// identPatterns holds the current slab tail for IdentPattern nodes.
	identPatterns []IdentPattern
	// arrayPatterns holds the current slab tail for ArrayPattern nodes.
	arrayPatterns []ArrayPattern
	// objectPatterns holds the current slab tail for ObjectPattern nodes.
	objectPatterns []ObjectPattern
	// funcDecls holds the current slab tail for FuncDecl nodes.
	funcDecls []FuncDecl
	// classDecls holds the current slab tail for ClassDecl nodes.
	classDecls []ClassDecl
	// exportDecls holds the current slab tail for ExportDecl nodes.
	exportDecls []ExportDecl
	// spreadCommas holds the current slab tail for SpreadComma records.
	spreadCommas []SpreadComma
	// switchStmts holds the current slab tail for SwitchStmt nodes.
	switchStmts []SwitchStmt
	// tryStmts holds the current slab tail for TryStmt nodes.
	tryStmts []TryStmt
	// catchClauses holds the current slab tail for CatchClause nodes.
	catchClauses []CatchClause
	// emptyStmts holds the current slab tail for EmptyStmt nodes.
	emptyStmts []EmptyStmt

	// exprSlice holds the current slab tail for []Expr child slices.
	exprSlice []Expr
	// stmtSlice holds the current slab tail for []Stmt child slices.
	stmtSlice []Stmt
	// objPropSlice holds the current slab tail for []ObjProp slices.
	objPropSlice []ObjProp
	// varDeclSlice holds the current slab tail for []VarDeclarator slices.
	varDeclSlice []VarDeclarator
	// paramSlice holds the current slab tail for []FuncParam slices.
	paramSlice []FuncParam
	// strSlice holds the current slab tail for []string slices.
	strSlice []string
	// arrPatElemSlice holds the current slab tail for []ArrayPatternElem slices.
	arrPatElemSlice []ArrayPatternElem
	// objPatPropSlice holds the current slab tail for []ObjectPatternProp slices.
	objPatPropSlice []ObjectPatternProp
	// switchCaseSlice holds the current slab tail for []SwitchCase slices.
	switchCaseSlice []SwitchCase
	// classMemberSlice holds the current slab tail for []ClassMember slices.
	classMemberSlice []ClassMember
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

// chunkSize returns the slab capacity for a type whose base chunk count is base.
func (a *astArena) chunkSize(base int) int {
	if a.scale <= 1 {
		return base
	}
	return base * a.scale
}

// slabAlloc carves one value of type T from cur, allocating a fresh chunk when empty.
func slabAlloc[T any](cur *[]T, chunk int, v T) *T {
	// Allocate a fresh slab when the current tail is exhausted, then pop one slot.
	if len(*cur) == 0 {
		*cur = make([]T, chunk)
	}
	p := &(*cur)[0]
	*p = v
	*cur = (*cur)[1:]
	return p
}

// slabCopy copies src into a tight full-capacity subslice carved from cur.
func slabCopy[T any](cur *[]T, chunk int, src []T) []T {
	// Copy directly for empty or oversized slices, otherwise carve from cur.
	n := len(src)
	if n == 0 {
		return nil
	}
	if n > chunk/2 {
		out := make([]T, n)
		copy(out, src)
		return out
	}
	if len(*cur) < n {
		*cur = make([]T, chunk)
	}
	out := (*cur)[:n:n]
	copy(out, src)
	*cur = (*cur)[n:]
	return out
}

// identExpr allocates an IdentExpr in the arena.
func (a *astArena) identExpr(v IdentExpr) *IdentExpr {
	return slabAlloc(&a.identExprs, a.chunkSize(32), v)
}

// memberExpr allocates a MemberExpr in the arena.
func (a *astArena) memberExpr(v MemberExpr) *MemberExpr {
	return slabAlloc(&a.memberExprs, a.chunkSize(32), v)
}

// callExpr allocates a CallExpr in the arena.
func (a *astArena) callExpr(v CallExpr) *CallExpr {
	return slabAlloc(&a.callExprs, a.chunkSize(16), v)
}

// binaryExpr allocates a BinaryExpr in the arena.
func (a *astArena) binaryExpr(v BinaryExpr) *BinaryExpr {
	return slabAlloc(&a.binaryExprs, a.chunkSize(16), v)
}

// logicalExpr allocates a LogicalExpr in the arena.
func (a *astArena) logicalExpr(v LogicalExpr) *LogicalExpr {
	return slabAlloc(&a.logicalExprs, a.chunkSize(16), v)
}

// assignExpr allocates an AssignExpr in the arena.
func (a *astArena) assignExpr(v AssignExpr) *AssignExpr {
	return slabAlloc(&a.assignExprs, a.chunkSize(16), v)
}

// unaryExpr allocates a UnaryExpr in the arena.
func (a *astArena) unaryExpr(v UnaryExpr) *UnaryExpr {
	return slabAlloc(&a.unaryExprs, a.chunkSize(16), v)
}

// updateExpr allocates an UpdateExpr in the arena.
func (a *astArena) updateExpr(v UpdateExpr) *UpdateExpr {
	return slabAlloc(&a.updateExprs, a.chunkSize(16), v)
}

// condExpr allocates a CondExpr in the arena.
func (a *astArena) condExpr(v CondExpr) *CondExpr {
	return slabAlloc(&a.condExprs, a.chunkSize(16), v)
}

// parenExpr allocates a ParenExpr in the arena.
func (a *astArena) parenExpr(v ParenExpr) *ParenExpr {
	return slabAlloc(&a.parenExprs, a.chunkSize(16), v)
}

// chainExpr allocates a ChainExpr in the arena.
func (a *astArena) chainExpr(v ChainExpr) *ChainExpr {
	return slabAlloc(&a.chainExprs, a.chunkSize(16), v)
}

// spreadExpr allocates a SpreadExpr in the arena.
func (a *astArena) spreadExpr(v SpreadExpr) *SpreadExpr {
	return slabAlloc(&a.spreadExprs, a.chunkSize(16), v)
}

// strLit allocates a StrLit in the arena.
func (a *astArena) strLit(v StrLit) *StrLit {
	return slabAlloc(&a.strLits, a.chunkSize(32), v)
}

// numLit allocates a NumLit in the arena.
func (a *astArena) numLit(v NumLit) *NumLit {
	return slabAlloc(&a.numLits, a.chunkSize(32), v)
}

// boolLit allocates a BoolLit in the arena.
func (a *astArena) boolLit(v BoolLit) *BoolLit {
	return slabAlloc(&a.boolLits, a.chunkSize(16), v)
}

// nullLit allocates a NullLit in the arena.
func (a *astArena) nullLit(v NullLit) *NullLit {
	return slabAlloc(&a.nullLits, a.chunkSize(16), v)
}

// thisExpr allocates a ThisExpr in the arena.
func (a *astArena) thisExpr(v ThisExpr) *ThisExpr {
	return slabAlloc(&a.thisExprs, a.chunkSize(32), v)
}

// superExpr allocates a SuperExpr in the arena.
func (a *astArena) superExpr(v SuperExpr) *SuperExpr {
	return slabAlloc(&a.superExprs, a.chunkSize(16), v)
}

// arrayExpr allocates an ArrayExpr in the arena.
func (a *astArena) arrayExpr(v ArrayExpr) *ArrayExpr {
	return slabAlloc(&a.arrayExprs, a.chunkSize(32), v)
}

// objectExpr allocates an ObjectExpr in the arena.
func (a *astArena) objectExpr(v ObjectExpr) *ObjectExpr {
	return slabAlloc(&a.objectExprs, a.chunkSize(32), v)
}

// templateExpr allocates a TemplateExpr in the arena.
func (a *astArena) templateExpr(v TemplateExpr) *TemplateExpr {
	return slabAlloc(&a.templateExprs, a.chunkSize(32), v)
}

// taggedTemplateExpr allocates a TaggedTemplateExpr in the arena.
func (a *astArena) taggedTemplateExpr(v TaggedTemplateExpr) *TaggedTemplateExpr {
	return slabAlloc(&a.taggedTemplateExprs, a.chunkSize(16), v)
}

// newExpr allocates a NewExpr in the arena.
func (a *astArena) newExpr(v NewExpr) *NewExpr {
	return slabAlloc(&a.newExprs, a.chunkSize(16), v)
}

// funcExpr allocates a FuncExpr in the arena.
func (a *astArena) funcExpr(v FuncExpr) *FuncExpr {
	return slabAlloc(&a.funcExprs, a.chunkSize(16), v)
}

// arrowExpr allocates an ArrowExpr in the arena.
func (a *astArena) arrowExpr(v ArrowExpr) *ArrowExpr {
	return slabAlloc(&a.arrowExprs, a.chunkSize(16), v)
}

// varDecl allocates a VarDecl in the arena.
func (a *astArena) varDecl(v VarDecl) *VarDecl {
	return slabAlloc(&a.varDecls, a.chunkSize(16), v)
}

// blockStmt allocates a BlockStmt in the arena.
func (a *astArena) blockStmt(v BlockStmt) *BlockStmt {
	return slabAlloc(&a.blockStmts, a.chunkSize(16), v)
}

// exprStmt allocates an ExprStmt in the arena.
func (a *astArena) exprStmt(v ExprStmt) *ExprStmt {
	return slabAlloc(&a.exprStmts, a.chunkSize(32), v)
}

// returnStmt allocates a ReturnStmt in the arena.
func (a *astArena) returnStmt(v ReturnStmt) *ReturnStmt {
	return slabAlloc(&a.returnStmts, a.chunkSize(16), v)
}

// ifStmt allocates an IfStmt in the arena.
func (a *astArena) ifStmt(v IfStmt) *IfStmt {
	return slabAlloc(&a.ifStmts, a.chunkSize(16), v)
}

// forStmt allocates a ForStmt in the arena.
func (a *astArena) forStmt(v ForStmt) *ForStmt {
	return slabAlloc(&a.forStmts, a.chunkSize(16), v)
}

// forInOfStmt allocates a ForInOfStmt in the arena.
func (a *astArena) forInOfStmt(v ForInOfStmt) *ForInOfStmt {
	return slabAlloc(&a.forInOfStmts, a.chunkSize(16), v)
}

// identPattern allocates an IdentPattern in the arena.
func (a *astArena) identPattern(v IdentPattern) *IdentPattern {
	return slabAlloc(&a.identPatterns, a.chunkSize(32), v)
}

// arrayPattern allocates an ArrayPattern in the arena.
func (a *astArena) arrayPattern(v ArrayPattern) *ArrayPattern {
	return slabAlloc(&a.arrayPatterns, a.chunkSize(16), v)
}

// objectPattern allocates an ObjectPattern in the arena.
func (a *astArena) objectPattern(v ObjectPattern) *ObjectPattern {
	return slabAlloc(&a.objectPatterns, a.chunkSize(16), v)
}

// funcDecl allocates a FuncDecl in the arena.
func (a *astArena) funcDecl(v FuncDecl) *FuncDecl {
	return slabAlloc(&a.funcDecls, a.chunkSize(16), v)
}

// classDecl allocates a ClassDecl in the arena.
func (a *astArena) classDecl(v ClassDecl) *ClassDecl {
	return slabAlloc(&a.classDecls, a.chunkSize(16), v)
}

// exportDecl allocates an ExportDecl in the arena.
func (a *astArena) exportDecl(v ExportDecl) *ExportDecl {
	return slabAlloc(&a.exportDecls, a.chunkSize(16), v)
}

// spreadComma allocates a SpreadComma in the arena slab.
func (a *astArena) spreadComma(v SpreadComma) *SpreadComma {
	return slabAlloc(&a.spreadCommas, a.chunkSize(32), v)
}

// switchStmt allocates a SwitchStmt in the arena.
func (a *astArena) switchStmt(v SwitchStmt) *SwitchStmt {
	return slabAlloc(&a.switchStmts, a.chunkSize(16), v)
}

// tryStmt allocates a TryStmt in the arena.
func (a *astArena) tryStmt(v TryStmt) *TryStmt {
	return slabAlloc(&a.tryStmts, a.chunkSize(16), v)
}

// catchClause allocates a CatchClause in the arena.
func (a *astArena) catchClause(v CatchClause) *CatchClause {
	return slabAlloc(&a.catchClauses, a.chunkSize(16), v)
}

// emptyStmt allocates an EmptyStmt in the arena.
func (a *astArena) emptyStmt(v EmptyStmt) *EmptyStmt {
	return slabAlloc(&a.emptyStmts, a.chunkSize(16), v)
}

// copyExprs copies src into an arena-backed []Expr slice.
func (a *astArena) copyExprs(src []Expr) []Expr {
	return slabCopy(&a.exprSlice, a.chunkSize(64), src)
}

// copyStmts copies src into an arena-backed []Stmt slice.
func (a *astArena) copyStmts(src []Stmt) []Stmt {
	return slabCopy(&a.stmtSlice, a.chunkSize(64), src)
}

// copyObjProps copies src into an arena-backed []ObjProp slice.
func (a *astArena) copyObjProps(src []ObjProp) []ObjProp {
	return slabCopy(&a.objPropSlice, a.chunkSize(32), src)
}

// copyVarDecls copies src into an arena-backed []VarDeclarator slice.
func (a *astArena) copyVarDecls(src []VarDeclarator) []VarDeclarator {
	return slabCopy(&a.varDeclSlice, a.chunkSize(32), src)
}

// copyParams copies src into an arena-backed []FuncParam slice.
func (a *astArena) copyParams(src []FuncParam) []FuncParam {
	return slabCopy(&a.paramSlice, a.chunkSize(32), src)
}

// copyStrings copies src into an arena-backed []string slice.
func (a *astArena) copyStrings(src []string) []string {
	return slabCopy(&a.strSlice, a.chunkSize(64), src)
}

// copyArrayPatElems copies src into an arena-backed []ArrayPatternElem slice.
func (a *astArena) copyArrayPatElems(src []ArrayPatternElem) []ArrayPatternElem {
	return slabCopy(&a.arrPatElemSlice, a.chunkSize(32), src)
}

// copyObjPatProps copies src into an arena-backed []ObjectPatternProp slice.
func (a *astArena) copyObjPatProps(src []ObjectPatternProp) []ObjectPatternProp {
	return slabCopy(&a.objPatPropSlice, a.chunkSize(32), src)
}

// copySwitchCases copies src into an arena-backed []SwitchCase slice.
func (a *astArena) copySwitchCases(src []SwitchCase) []SwitchCase {
	return slabCopy(&a.switchCaseSlice, a.chunkSize(32), src)
}

// copyClassMembers copies src into an arena-backed []ClassMember slice.
func (a *astArena) copyClassMembers(src []ClassMember) []ClassMember {
	return slabCopy(&a.classMemberSlice, a.chunkSize(32), src)
}

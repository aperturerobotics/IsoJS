package compiler

import (
	"context"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Options selects the kind of source CompileWith compiles and the language it
// accepts. The zero value is a JavaScript program as psychoscript runs it.
type Options struct {
	// TypeScript accepts and erases TypeScript syntax.
	TypeScript bool
	// SyncModule compiles a module body as CompileModule does.
	SyncModule bool
	// ESModule compiles an ES module as CompileESModule does.
	ESModule bool
	// Standard compiles the class syntax psychoscript refuses: private
	// members and static blocks.
	Standard bool
	// Session compiles for a session whose earlier programs may have bound the
	// globals source names: assigning to one is decided when it runs rather
	// than refused.
	Session bool
	// Publish lists the top-level bindings the program gives the session as
	// it ends, each as a global that shares the binding with the program's
	// closures. A name GlobalVar reports is one already.
	Publish []string
	// GlobalVar reports whether a top-level var or function name is a global of
	// the session rather than a binding of the program's own. Nil means none is.
	GlobalVar func(name string) bool
	// internal gives a prelude its intrinsics; see CompileInternal.
	internal bool
}

// Compile parses and compiles a JavaScript or TypeScript program into bytecode.
func Compile(source string, typescript bool, atoms *Strings) (*Program, *CompileError) {
	return CompileWith(source, atoms, Options{TypeScript: typescript})
}

// CompileESModule parses and compiles a JavaScript or TypeScript ES module into
// bytecode. The entry prototype expects three arguments: (exports, importFn,
// importMeta), supports top-level await, live import/export bindings,
// re-exports, and import.meta.
func CompileESModule(source string, typescript bool, atoms *Strings) (*Program, *CompileError) {
	return CompileESModuleContext(context.Background(), source, typescript, atoms)
}

// CompileESModuleContext is CompileESModule under ctx; see CompileContext for
// what happens once ctx ends.
func CompileESModuleContext(ctx context.Context, source string, typescript bool, atoms *Strings) (*Program, *CompileError) {
	return CompileContext(ctx, source, atoms, Options{TypeScript: typescript, ESModule: true})
}

// CheckSourceSize refuses source longer than maxBytes with psychoscript's
// unplaced parse error. The cap belongs to the caller's limits, as
// psychoscript passes max_source_bytes into its compile entry, so Compile
// itself never applies one; DefaultMaxSourceBytes is psychoscript's default.
func CheckSourceSize(source string, maxBytes int) *CompileError {
	if len(source) <= maxBytes {
		return nil
	}
	return &CompileError{
		Kind:    DiagnosticParseError,
		Message: "Program is larger than " + strconv.Itoa(maxBytes) + " bytes.",
	}
}

// CompileModule compiles a synchronous named module where top-level return yields
// the module value directly and top-level await / for-await are rejected.
func CompileModule(source string, typescript bool, atoms *Strings) (*Program, *CompileError) {
	return CompileWith(source, atoms, Options{TypeScript: typescript, SyncModule: true})
}

// CompileInternal compiles an internal runtime prelude where $Call and $ArraySet
// lower directly to bytecode call/element-store sequences. Its top level is
// synchronous, so the entry's return value is what the prelude returns.
func CompileInternal(source string, atoms *Strings) (*Program, *CompileError) {
	return CompileWith(source, atoms, Options{SyncModule: true, internal: true})
}

// CompileWith parses and compiles source as opt says, interning its names in
// atoms.
func CompileWith(source string, atoms *Strings, opt Options) (*Program, *CompileError) {
	return CompileContext(context.Background(), source, atoms, opt)
}

// CompileContext is CompileWith under ctx. Once ctx ends, the compile stops at
// its next check, drops everything it built and returns a DiagnosticCanceled
// error that wraps ctx.Err(). Names it had already interned stay in atoms. The
// checks cost one counter per token, syntax tree node and instruction.
func CompileContext(ctx context.Context, source string, atoms *Strings, opt Options) (prog *Program, cerr *CompileError) {
	// Turn a pass's cancellation into the compile's error.
	defer func() {
		if err := canceledBy(recover()); err != nil {
			prog, cerr = nil, &CompileError{Kind: DiagnosticCanceled, Message: "The compile was canceled: " + err.Error(), Err: err}
		}
	}()

	// Compile, unless ctx has ended already.
	cancel := newCancelCheck(ctx)
	if cancel != nil {
		cancel.look()
	}
	return compile(source, atoms, opt, cancel)
}

// compile is CompileContext with its cancellation check.
func compile(source string, atoms *Strings, opt Options, cancel *cancelCheck) (*Program, *CompileError) {
	// The front end reads these two throughout.
	typescript, syncModule := opt.TypeScript, opt.SyncModule

	// Refuse source nested past MaxCompileLevels unparsed, as psychoscript's
	// compile entry does (run.rs 503-515). A bound never exceeds the byte
	// length, so only longer sources are scanned.
	if len(source) > MaxCompileLevels && nestingBound(source, typescript, cancel) > MaxCompileLevels {
		return nil, &CompileError{
			Kind:    DiagnosticParseError,
			Message: "SyntaxError: Program is nested too deeply to compile.",
		}
	}

	// Reject empty or whitespace-only source.
	if isBlankSource(source) {
		return nil, &CompileError{
			Kind:    DiagnosticParseError,
			Message: "Code cannot be empty.",
		}
	}
	if atoms == nil {
		atoms = NewStrings()
	}

	// Parse source into AST using a pooled parser released after codegen.
	p := newParserPooled(source, typescript, syncModule, opt.ESModule)
	defer releaseParser(p)
	p.cancel = cancel
	ast, err := p.parseProgram()
	if err != nil {
		return nil, p.flowError(p.awaitBindingFirst(err))
	}
	if p.escAwait.seen {
		if err := p.escapedAwaitOps(source, typescript); err != nil {
			return nil, p.flowError(err)
		}
	}
	if err := p.escapedAwaitLimit(); err != nil {
		return nil, p.flowError(err)
	}
	if p.moduleCode {
		if err := p.flowError(nil); err != nil {
			return nil, err
		}
	}

	// Refuse exports, then decorators, which psychoscript reads but does
	// not run.
	if p.exportErr != nil {
		return nil, p.exportErr
	}
	if p.exportAt != nil {
		return nil, &CompileError{
			Kind:    DiagnosticParseError,
			Message: "SyntaxError: Exports aren't available. Return the result instead.",
			Offset:  p.exportAt,
		}
	}
	if p.decoratorAt != nil {
		return nil, parseErrorAt("Unexpected character '@'", *p.decoratorAt)
	}

	// Refuse a program nested past psychoscript's limit before any later check.
	if err := checkDepth(ast, cancel); err != nil {
		return nil, err
	}

	// Apply the early errors that depend on where a construct stands.
	// oxc's parser reports some of these, which come before its semantic
	// errors. The parser found some semantic errors too; the earliest of
	// them comes first.
	parseErr, semErr := checkEarly(ast, source, syncModule, cancel)
	if parseErr != nil {
		return nil, p.flowError(p.awaitBindingFirst(parseErr))
	}

	// Retain only the parser's recorded semantic error for ordering with later passes.
	parserSemErr, parserSemKey := p.semanticErr, p.semanticKey
	semanticFirst := func(err *CompileError) *CompileError {
		if parserSemErr != nil && (err.Offset == nil || parserSemKey < *err.Offset) {
			return parserSemErr
		}
		return err
	}
	if semErr != nil {
		return nil, semanticFirst(semErr)
	}

	// Run semantic scope, capture, and constant-folding analysis.
	// A repeated private name comes after the parser's semantic errors too.
	a, sem, err := analyzeProgramPooled(ast, opt, cancel)
	defer releaseAnalyzer(a)
	if err != nil && err == ast.PrivateDup && parserSemErr != nil {
		return nil, parserSemErr
	}
	if err != nil {
		return nil, semanticFirst(err)
	}

	// Emit bytecode for the program and all nested prototypes.
	c := newBytecodeCompiler(source, sem, atoms, opt)
	defer c.releasePooledFns()
	c.cancel = cancel

	// The compiler finds the jumps with no target, which oxc's semantic
	// pass reports in source order with the parser's semantic errors.
	if err := c.compileProgram(ast); err != nil {
		if err.Kind != DiagnosticParseError && parserSemErr != nil {
			return nil, parserSemErr
		}
		return nil, semanticFirst(err)
	}
	if parserSemErr != nil {
		return nil, parserSemErr
	}
	return &Program{
		Source:           source,
		Protos:           c.protos,
		Consts:           c.consts,
		BigInts:          c.bigints,
		BigIntSlots:      c.bigintSlots,
		Globals:          c.globals,
		Templates:        c.templates,
		NamesConstructor: c.namesConstructor,
	}, nil
}

// storageKind describes how a symbol is stored in the current function frame.
type storageKind uint8

const (
	storeLocal storageKind = iota
	storeCell
	storeUpval
	// storeGlobal is a global slot, which every function reads by name.
	storeGlobal
)

type symStore struct {
	kind  storageKind
	index uint32
	tdz   bool
	isCon bool
}

type controlKind uint8

const (
	ctrlLoop controlKind = iota
	ctrlSwitch
	ctrlLabel
	ctrlTryFinally
	// ctrlTry is a try block guarded by a catch handler; leaving it pops
	// the handler.
	ctrlTry
	// ctrlIter is an array pattern's open iterator, guarded by a finally
	// handler; leaving it pops the handler and closes the iterator.
	ctrlIter
)

type controlEntry struct {
	kind      controlKind
	labels    []string
	breaks    []int
	continues []int
	iterSlot  uint32
	hasIter   bool
	iterAsync bool
	finBlock  *BlockStmt
}

// symStoreEntry maps one symbol ID to its storage descriptor in small functions.
type symStoreEntry struct {
	id symID
	st symStore
}

// protoBundle groups a FuncProto, its ProtoMeta, and its source text span into
// one slab-allocated record.
type protoBundle struct {
	proto FuncProto
	meta  ProtoMeta
	text  [2]uint32
}

type fnState struct {
	fnScope        int
	code           []Op
	pos            []uint32
	barrier        int
	nlocals        uint32
	callees        [][2]uint32
	inlineCallees  [8][2]uint32
	sites          [][3]uint32
	inlineSites    [8][3]uint32
	captures       []Capture
	inlineCaptures [4]Capture
	smallCount     uint8
	smallStores    [16]symStoreEntry
	stores         map[symID]symStore
	controls       []controlEntry
	isAsync        bool
	isGenerator    bool
	isArrow        bool
	isCtor         bool
	isDerived      bool
	// ntLocal is a derived constructor's local holding its new target, which
	// super() constructs the parent for.
	ntLocal uint32
	// thisSym is a derived constructor's this binding when hasThis is set;
	// see semanticInfo.thisSym.
	thisSym symID
	hasThis bool
	// chain collects the short-circuit jumps of the optional chain being
	// compiled, which compileChain patches to the chain's end.
	chain       *[]int
	hasHome     bool
	needsExtra  bool
	pendingLbls []string
}

// lookupStore returns the storage descriptor for sid in f, if already assigned.
func (f *fnState) lookupStore(sid symID) (symStore, bool) {
	if f.stores != nil {
		st, ok := f.stores[sid]
		return st, ok
	}
	for i := range f.smallCount {
		if f.smallStores[i].id == sid {
			return f.smallStores[i].st, true
		}
	}
	return symStore{}, false
}

// setStore records storage descriptor st for sid in f, promoting to a map past
// inline capacity.
func (f *fnState) setStore(sid symID, st symStore) {
	// Update an existing map or inline entry, or append inline while space remains.
	if f.stores != nil {
		f.stores[sid] = st
		return
	}
	for i := range f.smallCount {
		if f.smallStores[i].id == sid {
			f.smallStores[i].st = st
			return
		}
	}
	if int(f.smallCount) < len(f.smallStores) {
		f.smallStores[f.smallCount] = symStoreEntry{id: sid, st: st}
		f.smallCount++
		return
	}
	m := make(map[symID]symStore, len(f.smallStores)+8)
	for i := range f.smallCount {
		m[f.smallStores[i].id] = f.smallStores[i].st
	}
	f.smallCount = 0
	m[sid] = st
	f.stores = m
}

type bytecodeCompiler struct {
	Options
	source           string
	sem              *semanticInfo
	atoms            *Strings
	pos              uint32
	protos           []*FuncProto
	consts           []Value
	numConsts        map[uint64]uint32
	strConsts        map[string]uint32
	bigints          []*big.Int
	bigintSlots      []uint32
	globals          []Atom
	globalOf         map[Atom]uint32
	templates        []TemplateSite
	namesConstructor bool
	// defaultCtor is the synthetic body of the default constructor being
	// compiled, which has no scope of its own.
	defaultCtor Node
	fns           []*fnState
	inlineFns     [4]*fnState
	freeFns       []*fnState
	inlineFreeFns [4]*fnState
	err         *CompileError
	// lastHome reports whether the function finishProto registered last
	// reads its home object, so an object literal's accessor or computed
	// method that uses super gets one with OpSetHome.
	lastHome bool
	// cancel stops the compile once its context ends.
	cancel *cancelCheck
	// slabScale scales slab chunk sizes with source size so small compiles stay light.
	slabScale   int
	opSlab      growSlab[Op]
	posSlab     growSlab[uint32]
	icSlab      growSlab[uint32]
	calleeSlab  growSlab[[2]uint32]
	siteSlab    growSlab[[3]uint32]
	captureSlab growSlab[Capture]
	protoSlab   growSlab[protoBundle]
	// jumpBuf is a reusable LIFO stack for short-circuit branch jump offsets.
	jumpBuf []int
}

func newBytecodeCompiler(source string, sem *semanticInfo, atoms *Strings, opt Options) *bytecodeCompiler {
	// Scale slab sizes and table capacities to source length.
	srcLen := len(source)
	scale := 1
	switch {
	case srcLen >= 65536:
		scale = 16
	case srcLen >= 8192:
		scale = 8
	case srcLen >= 1024:
		scale = 4
	}
	estConsts := 0
	estProtos := 8
	if srcLen >= 4096 {
		estConsts = min(srcLen/48, 1<<18)
		estProtos = max(8, min(srcLen/512, 1<<16))
	} else if srcLen >= 256 {
		estConsts = max(16, srcLen/96)
	}

	// Reserve slot 0 in protos for the top-level program prototype so nested
	// closures receive their final prototype indices without a post-pass shift.
	protos := make([]*FuncProto, 1, estProtos)

	// Defer map allocation on small modules until the first constant of that kind.
	var numConsts map[uint64]uint32
	var strConsts map[string]uint32
	if estConsts > 0 {
		strConsts = make(map[string]uint32, estConsts)
	}
	c := &bytecodeCompiler{
		Options:   opt,
		source:    source,
		sem:       sem,
		atoms:     atoms,
		protos:    protos,
		consts:    make([]Value, 0, estConsts),
		numConsts: numConsts,
		strConsts: strConsts,
		slabScale: scale,
	}
	c.fns = c.inlineFns[:0]
	c.freeFns = c.inlineFreeFns[:0]
	return c
}

// fnStatePool recycles fnState scratch buffers across small module compiles.
var fnStatePool = sync.Pool{New: func() any {
	// Initialize a fresh scratch frame with inline backing slices.
	f := &fnState{
		code: make([]Op, 0, 32),
		pos:  make([]uint32, 0, 32),
	}
	f.callees = f.inlineCallees[:0]
	f.sites = f.inlineSites[:0]
	f.captures = f.inlineCaptures[:0]
	return f
}}

// releasePooledFns returns retained fnState scratch frames on c to fnStatePool.
func (c *bytecodeCompiler) releasePooledFns() {
	// Return every cached scratch frame to the pool and clear references.
	for i, f := range c.freeFns {
		c.freeFns[i] = nil
		if f != nil {
			fnStatePool.Put(f)
		}
	}
	c.freeFns = c.freeFns[:0]
}

// acquireFn pops a recycled fnState from the freelist or pool.
func (c *bytecodeCompiler) acquireFn(fnScope int) *fnState {
	// Reuse a local freelist frame before drawing from the shared pool.
	if n := len(c.freeFns); n > 0 {
		f := c.freeFns[n-1]
		c.freeFns[n-1] = nil
		c.freeFns = c.freeFns[:n-1]
		f.fnScope = fnScope
		return f
	}
	f := fnStatePool.Get().(*fnState)
	f.fnScope = fnScope
	return f
}

// releaseFn clears transient fields on f and returns it to the freelist.
func (c *bytecodeCompiler) releaseFn(f *fnState) {
	// Retain moderately sized scratch slices for reuse and drop oversized ones.
	const maxRetainedCode = 4096
	if cap(f.code) > maxRetainedCode {
		f.code, f.pos = nil, nil
	} else {
		f.code, f.pos = f.code[:0], f.pos[:0]
	}
	if cap(f.callees) > 256 {
		f.callees = f.inlineCallees[:0]
	} else {
		f.callees = f.callees[:0]
	}
	if cap(f.sites) > 256 {
		f.sites = f.inlineSites[:0]
	} else {
		f.sites = f.sites[:0]
	}
	if cap(f.captures) > 64 {
		f.captures = f.inlineCaptures[:0]
	} else {
		f.captures = f.captures[:0]
	}

	// Clear control, label, and symbol-store tables so no old AST/frame state leaks.
	clear(f.controls)
	f.controls = f.controls[:0]
	f.pendingLbls = f.pendingLbls[:0]
	f.smallCount = 0
	if f.stores != nil {
		if len(f.stores) > 128 {
			f.stores = nil
		} else {
			clear(f.stores)
		}
	}

	// Reset scalar frame flags and return f to the compiler freelist.
	f.barrier, f.nlocals, f.ntLocal = 0, 0, 0
	f.thisSym, f.hasThis, f.chain = 0, false, nil
	f.isAsync, f.isGenerator, f.isArrow = false, false, false
	f.isCtor, f.isDerived = false, false
	f.hasHome, f.needsExtra = false, false
	c.freeFns = append(c.freeFns, f)
}

// firstSlab returns the initial slab size for a bytecode slab whose small-file
// start is small and large-bundle start is large.
func (c *bytecodeCompiler) firstSlab(small, large int) int {
	if c.slabScale >= 16 {
		return large
	}
	return small
}

// allocProtoBundle carves one FuncProto+ProtoMeta+Text bundle from the slab.
func (c *bytecodeCompiler) allocProtoBundle() *protoBundle {
	return c.protoSlab.alloc(c.firstSlab(4, 16), 4*c.slabScale, protoBundle{})
}

// allocIcSlab carves n zeroed uint32 IC slots from a contiguous slab.
func (c *bytecodeCompiler) allocIcSlab(n int) Ic {
	if n <= 0 {
		return Ic{}
	}
	return Ic{Slots: c.icSlab.carveZero(c.firstSlab(64, 256), 256*c.slabScale, n)}
}

// allocPosZero carves n zeroed uint32 positions from the position slab.
func (c *bytecodeCompiler) allocPosZero(n int) []uint32 {
	return c.posSlab.carveZero(c.firstSlab(64, 256), 256*c.slabScale, n)
}

func (c *bytecodeCompiler) cur() *fnState {
	return c.fns[len(c.fns)-1]
}

// markHome marks the functions that read the home object for super: the
// running one and, through any arrows, the method enclosing them.
func (c *bytecodeCompiler) markHome() {
	for i := len(c.fns) - 1; i >= 0; i-- {
		c.fns[i].hasHome = true
		if !c.fns[i].isArrow {
			return
		}
	}
}

// setHome gives the method just compiled the object depth slots below it as
// its home when it reads super, as psychoscript's SetHome does.
func (c *bytecodeCompiler) setHome(depth uint32) {
	if c.lastHome {
		c.lastHome = false
		c.emit(Op{Code: OpSetHome, A: depth})
	}
}

func (c *bytecodeCompiler) atom(s string) Atom {
	if s == "constructor" {
		c.namesConstructor = true
	}
	return c.atoms.Intern(s)
}

func (c *bytecodeCompiler) globalIdx(name string) uint32 {
	// Intern global name into the program's globals table, allocating the map lazily.
	a := c.atom(name)
	if idx, ok := c.globalOf[a]; ok {
		return idx
	}
	if c.globalOf == nil {
		c.globalOf = make(map[Atom]uint32, 8)
	}
	idx := uint32(len(c.globals))
	c.globals = append(c.globals, a)
	c.globalOf[a] = idx
	return idx
}

func (c *bytecodeCompiler) addNumConst(n float64) uint32 {
	// Deduplicate float64 constants by canonical IEEE-754 bit pattern.
	if math.IsNaN(n) {
		n = math.NaN()
	}
	bits := math.Float64bits(n)
	if idx, ok := c.numConsts[bits]; ok {
		return idx
	}

	// Allocate the dedup map on first use and append the constant.
	if c.numConsts == nil {
		c.numConsts = make(map[uint64]uint32, 8)
	}
	idx := uint32(len(c.consts))
	c.consts = append(c.consts, NumValue(n))
	c.numConsts[bits] = idx
	return idx
}

func (c *bytecodeCompiler) addStrConst(s string) uint32 {
	// Deduplicate string constants in the program's constant pool.
	if idx, ok := c.strConsts[s]; ok {
		return idx
	}

	// Allocate the dedup map on first use and append the constant.
	if c.strConsts == nil {
		c.strConsts = make(map[string]uint32, 8)
	}
	idx := uint32(len(c.consts))
	c.consts = append(c.consts, StrValue(s))
	c.strConsts[s] = idx
	return idx
}

func (c *bytecodeCompiler) newLocal() uint32 {
	// Allocate the next local register slot in the active function frame.
	f := c.cur()
	slot := f.nlocals
	f.nlocals++
	return slot
}

func (c *bytecodeCompiler) here() uint32 {
	// Mark a jump target barrier so peephole fusion does not cross basic block boundaries.
	f := c.cur()
	f.barrier = len(f.code)
	return uint32(len(f.code))
}

func (c *bytecodeCompiler) patch(at int) {
	// Patch the jump target of instruction at to the current bytecode offset.
	target := c.here()
	c.cur().code[at].A = target
}

func (c *bytecodeCompiler) patchTo(at int, target uint32) {
	c.cur().code[at].A = target
}

// emit appends op with peephole fusion against preceding instructions in the same basic block.
func (c *bytecodeCompiler) emit(op Op) int {
	// Attempt peephole fusions before appending op and its source offset.
	c.cancel.step()
	pos := c.pos
	f := c.cur()

	// Fuse GetLocal2(a, b) + Lt/Le + JumpIfFalse(t) into JumpIfFalseLtLocal/LeLocal.
	if op.Code == OpJumpIfFalse {
		n := len(f.code)
		if n >= 2 && f.barrier+2 <= n && f.code[n-2].Code == OpGetLocal2 {
			a, b := f.code[n-2].A, f.code[n-2].B
			if a <= math.MaxUint16 && b <= math.MaxUint16 {
				ab := a | (b << 16)
				var fusedCode OpCode
				switch f.code[n-1].Code {
				case OpLt:
					fusedCode = OpJumpIfFalseLtLocal
				case OpLe:
					fusedCode = OpJumpIfFalseLeLocal
				}
				if fusedCode != 0 {
					cmpPos := f.pos[n-1]
					f.code = f.code[:n-1]
					f.pos = f.pos[:n-1]
					f.code[n-2] = Op{Code: fusedCode, A: op.A, B: ab}
					f.pos[n-2] = cmpPos
					return n - 2
				}
			}
		}
	}

	// Fuse single-instruction predecessor patterns when no jump lands between them.
	if f.barrier != len(f.code) && len(f.code) > 0 {
		lastIdx := len(f.code) - 1
		prev := f.code[lastIdx]

		// Int(k) + Arith -> AddI/SubI/MulI/DivI/ArithI.
		if prev.Code == OpInt {
			if arith, ok := ArithOf(op.Code); ok {
				f.pos[lastIdx] = pos
				if at, ok := fuseLocalImm(f, lastIdx, arith, prev.I); ok {
					return at
				}
				switch arith {
				case ArithAdd:
					f.code[lastIdx] = Op{Code: OpAddI, I: prev.I}
				case ArithSub:
					f.code[lastIdx] = Op{Code: OpSubI, I: prev.I}
				case ArithMul:
					f.code[lastIdx] = Op{Code: OpMulI, I: prev.I}
				case ArithDiv:
					f.code[lastIdx] = Op{Code: OpDivI, I: prev.I}
				default:
					f.code[lastIdx] = Op{Code: OpArithI, Arith: arith, I: prev.I}
				}
				return lastIdx
			}
		}

		// Const(s) + Arith -> ArithK(s), and Const(s) + ArithLocalR(l) ->
		// ConstArithLocal(s, l), for a string constant, as o.k + ',' or
		// 'k' + i. A string operand never takes the run loop's number case, so
		// one dispatch into the full operator replaces two; a number constant
		// stays unfused, where Const and the operator both run inline. The
		// constant has no effects, so reading it inside the operator keeps the
		// evaluation order. A comparison stays unfused for the JumpUnless
		// fusion below.
		if prev.Code == OpConst && c.consts[prev.A].Kind == ValueStr {
			if arith, ok := ArithOf(op.Code); ok && !arith.IsComparison() {
				f.pos[lastIdx] = pos
				f.code[lastIdx] = Op{Code: OpArithK, Arith: arith, A: prev.A}
				return lastIdx
			}
			if op.Code == OpArithLocalR {
				f.pos[lastIdx] = pos
				f.code[lastIdx] = Op{Code: OpConstArithLocal, Arith: op.Arith, A: prev.A, B: op.A}
				return lastIdx
			}
		}

		// ConstArithLocal(s, l) with ArithAdd + GetElem -> GetElemConcat(s,
		// l), as o['k' + i]: the read can find the key's atom from text
		// formatted on the stack instead of storing the key string first.
		if prev.Code == OpConstArithLocal && prev.Arith == ArithAdd && op.Code == OpGetElem {
			f.pos[lastIdx] = pos
			f.code[lastIdx] = Op{Code: OpGetElemConcat, A: prev.A, B: prev.B}
			return lastIdx
		}

		// SetLocal(l) + GetLocal(l) -> TeeLocal(l): store and keep the value
		// instead of popping and reloading it.
		if prev.Code == OpSetLocal && op.Code == OpGetLocal && prev.A == op.A {
			f.code[lastIdx].Code = OpTeeLocal
			return lastIdx
		}

		// GetLocal(a) + GetLocal(b) -> GetLocal2(a, b).
		if prev.Code == OpGetLocal && prev.Flags == 0 && op.Code == OpGetLocal {
			f.code[lastIdx] = Op{Code: OpGetLocal2, A: prev.A, B: op.A}
			return lastIdx
		}

		// GetLocal(i) + GetProp(a, _) -> GetPropLocal(i, a).
		if prev.Code == OpGetLocal && prev.Flags == 0 && op.Code == OpGetProp && op.Flags == 0 && prev.A <= math.MaxUint16 {
			f.pos[lastIdx] = pos
			f.code[lastIdx] = Op{Code: OpGetPropLocal, A: prev.A, B: op.A}
			return lastIdx
		}

		// GetLocal(i) + GetMethod(a, _) -> GetMethodLocal(a, _, i).
		if prev.Code == OpGetLocal && prev.Flags == 0 && op.Code == OpGetMethod {
			f.pos[lastIdx] = pos
			f.code[lastIdx] = Op{Code: OpGetMethodLocal, A: op.A, C: prev.A}
			return lastIdx
		}

		// GetLocal2(a, b) + GetMethod(k, _) -> GetLocal(a) + GetMethodLocal(k, _, b).
		if prev.Code == OpGetLocal2 && op.Code == OpGetMethod {
			f.code[lastIdx] = Op{Code: OpGetLocal, A: prev.A}
			f.code = append(f.code, Op{Code: OpGetMethodLocal, A: op.A, C: prev.B})
			f.pos = append(f.pos, pos)
			return len(f.code) - 1
		}

		// TeeLocal(i) + GetProp(a, _) -> TeeGetProp(i, a): a value stored and
		// then read through, as const o = {...}; o.x or for (const r of rs) r.x.
		if prev.Code == OpTeeLocal && prev.Flags == 0 && op.Code == OpGetProp && op.Flags == 0 {
			f.pos[lastIdx] = pos
			f.code[lastIdx] = Op{Code: OpTeeGetProp, A: prev.A, B: op.A}
			return lastIdx
		}

		// This + GetProp(a, _) -> GetPropThis(a).
		if prev.Code == OpThis && op.Code == OpGetProp && op.Flags == 0 {
			f.pos[lastIdx] = pos
			f.code[lastIdx] = Op{Code: OpGetPropThis, A: op.A}
			return lastIdx
		}

		// GetLocal2(a, b) + GetProp(k, _) -> GetLocal(a) + GetPropLocal(b, k).
		if prev.Code == OpGetLocal2 && op.Code == OpGetProp && op.Flags == 0 && prev.B <= math.MaxUint16 {
			f.code[lastIdx] = Op{Code: OpGetLocal, A: prev.A}
			f.code = append(f.code, Op{Code: OpGetPropLocal, A: prev.B, B: op.A})
			f.pos = append(f.pos, pos)
			return len(f.code) - 1
		}

		// ArithI(cmp, k) + JumpIfFalse(t) -> JumpUnlessI(cmp, k, t).
		if prev.Code == OpArithI && prev.Arith.IsComparison() && op.Code == OpJumpIfFalse {
			f.code[lastIdx] = Op{Code: OpJumpUnlessI, A: op.A, Arith: prev.Arith, I: prev.I}
			return lastIdx
		}

		// ArithLocals(Lt/Le, a, b) + JumpIfFalse(t) -> JumpIfFalseLtLocal/LeLocal.
		if prev.Code == OpArithLocals && op.Code == OpJumpIfFalse && prev.A <= math.MaxUint16 && prev.B <= math.MaxUint16 {
			if prev.Arith == ArithLt {
				f.code[lastIdx] = Op{Code: OpJumpIfFalseLtLocal, A: op.A, B: prev.A | (prev.B << 16)}
				return lastIdx
			}
			if prev.Arith == ArithLe {
				f.code[lastIdx] = Op{Code: OpJumpIfFalseLeLocal, A: op.A, B: prev.A | (prev.B << 16)}
				return lastIdx
			}
		}

		// Null or Undef + Eq or Ne + JumpIfFalse or JumpIfTrue(t) ->
		// JumpNullish(t): a loose test against null or undefined is true for
		// exactly those two, never converts or throws, and so needs only the
		// kind of the value under it. B selects jumping when it is neither.
		if (op.Code == OpJumpIfFalse || op.Code == OpJumpIfTrue) && (prev.Code == OpEq || prev.Code == OpNe) &&
			lastIdx >= 1 && f.barrier <= lastIdx-1 {
			if k := f.code[lastIdx-1].Code; k == OpNull || k == OpUndef {
				var notNullish uint32
				if (prev.Code == OpEq) == (op.Code == OpJumpIfFalse) {
					notNullish = 1
				}
				f.code[lastIdx-1] = Op{Code: OpJumpNullish, A: op.A, B: notNullish}
				f.pos[lastIdx-1] = f.pos[lastIdx]
				f.code = f.code[:lastIdx]
				f.pos = f.pos[:lastIdx]
				return lastIdx - 1
			}
		}

		// Int(k) + cmp + JumpIfFalse(t) -> JumpUnlessI(cmp, k, t), and
		// cmp + JumpIfFalse(t) -> JumpUnless(cmp, t), for any relational or
		// strict equality cmp. Int + < or <= already fused into ArithI above;
		// the other comparisons reach here unfused. A strict equality before
		// JumpIfTrue fuses as its negation, which is exact for === and !==
		// (not for a relational, which NaN makes false both ways). No jump
		// may land on the comparison when the Int folds into it.
		if op.Code == OpJumpIfFalse || op.Code == OpJumpIfTrue {
			if arith, ok := branchComparison(prev.Code, op.Code); ok {
				if lastIdx >= 1 && f.code[lastIdx-1].Code == OpInt && f.barrier <= lastIdx-1 {
					k := f.code[lastIdx-1].I
					f.code[lastIdx-1] = Op{Code: OpJumpUnlessI, A: op.A, Arith: arith, I: k}
					f.pos[lastIdx-1] = f.pos[lastIdx]
					f.code = f.code[:lastIdx]
					f.pos = f.pos[:lastIdx]
					return lastIdx - 1
				}
				f.code[lastIdx] = Op{Code: OpJumpUnless, A: op.A, Arith: arith}
				return lastIdx
			}
		}

		// This + Private(Get) -> the same read of the frame's this, and
		// Private(Set) + Pop -> the same store, dropping the value.
		if op.Code == OpPrivate && op.Flags == PrivateGet && prev.Code == OpThis {
			f.pos[lastIdx] = pos
			f.code[lastIdx] = op
			f.code[lastIdx].C |= PrivateThis
			return lastIdx
		}
		if op.Code == OpPop && prev.Code == OpPrivate && prev.Flags == PrivateSet && prev.C&PrivateDrop == 0 {
			f.code[lastIdx].C |= PrivateDrop
			return lastIdx
		}

		// SetProp/SetPropThis + Pop -> the same store with C=1, dropping the value.
		if op.Code == OpPop && (prev.Code == OpSetProp || prev.Code == OpSetPropThis) && prev.C == 0 {
			f.code[lastIdx].C = 1
			return lastIdx
		}

		// SetElem + Pop -> SetElemDrop, which drops the value with the
		// receiver and key.
		if op.Code == OpPop && prev.Code == OpSetElem {
			f.code[lastIdx].Code = OpSetElemDrop
			return lastIdx
		}

		// Dup + SetLocal(l) + Pop -> SetLocal(l): an assignment whose value is
		// discarded stores the top directly. The barrier check keeps every jump
		// target outside the rewritten pair.
		n := len(f.code)
		if op.Code == OpPop && n >= 2 && f.barrier+2 <= n &&
			f.code[n-2].Code == OpDup && f.code[n-1].Code == OpSetLocal {
			f.code[n-2] = f.code[n-1]
			f.pos[n-2] = f.pos[n-1]
			f.code = f.code[:n-1]
			f.pos = f.pos[:n-1]
			if n >= 3 && f.barrier+3 <= n && fuseArithStore(f, n-3) {
				return n - 3
			}
			if n >= 4 && f.barrier+4 <= n && fuseImmStore(f, n-4) {
				return n - 4
			}
			return n - 2
		}

		// Eliminate dead Uninit + SetLocal(l) immediately overwritten by SetLocal(l).
		if op.Code == OpSetLocal && n >= 2 && f.barrier+2 <= n &&
			f.code[n-2].Code == OpUninit && f.code[n-1].Code == OpSetLocal && f.code[n-1].A == op.A {
			f.code = f.code[:n-2]
			f.pos = f.pos[:n-2]
		}
	}

	// Append the instruction with its source position and return its index.
	f.code = append(f.code, op)
	f.pos = append(f.pos, pos)
	return len(f.code) - 1
}

func (c *bytecodeCompiler) emitAt(pos uint32, op Op) int {
	// Emit op with a temporary source offset without clobbering c.pos.
	saved := c.pos
	c.pos = pos
	at := c.emit(op)
	c.pos = saved
	return at
}

// fuseArithStore folds f.code[i], a local operand arithmetic instruction,
// and f.code[i+1], the SetLocal that ends the code, into one instruction
// that writes the result straight into the local, as a compound assignment
// statement such as t += o.x or t += u needs. ArithLocalL(t) then
// SetLocal(t) becomes ArithSetLocal(t): the compiler emits ArithLocalL only
// when the right side cannot write t, so reading t after it ran is the read
// the unfused code made. ArithLocals(a, b) then SetLocal(d) of + - * or /
// becomes the LocalStore form tryEmitLocalStore emits for d = a op b, when
// all three slots fit in 8 bits as that form requires. ArithI(%, k) then
// SetLocal(d), for k of 2 or more, becomes ArithI with RemStoreLocal and d
// in C, which the engine runs as OpRemI. The caller checks
// that no jump lands on f.code[i+1]. It reports whether it fused.
func fuseArithStore(f *fnState, i int) bool {
	// Only a SetLocal ending the code can fold into the instruction before it.
	ar, set := f.code[i], f.code[i+1]
	if set.Code != OpSetLocal {
		return false
	}

	// Rewrite the arithmetic instruction to store into the local.
	switch ar.Code {
	case OpArithLocalL:
		if ar.A != set.A {
			return false
		}
		f.code[i] = Op{Code: OpArithSetLocal, Arith: ar.Arith, A: ar.A}
	case OpArithLocals:
		kind, ok := localStoreKind(ar.Arith)
		if !ok || ar.A > math.MaxUint8 || ar.B > math.MaxUint8 || set.A > math.MaxUint8 {
			return false
		}
		f.code[i] = Op{Code: OpLocalStore, Flags: kind, A: set.A | ar.A<<16, B: ar.B}
	case OpArithLocalI:
		// t += k and t -= k in statement position update t in place.
		if ar.A != set.A || (ar.Arith != ArithAdd && ar.Arith != ArithSub) {
			return false
		}
		code := OpAddLocalI
		if ar.Arith == ArithSub {
			code = OpSubLocalI
		}
		f.code[i] = Op{Code: code, A: ar.A, I: ar.I}
	case OpArithI:
		// t = x % k stores the remainder the engine's OpRemI computes.
		if ar.Arith != ArithMod || ar.I < 2 || ar.Flags != 0 {
			return false
		}
		f.code[i].Flags, f.code[i].C = RemStoreLocal, set.A
	default:
		return false
	}

	// Drop the SetLocal; the rewritten instruction keeps its own position.
	f.code = f.code[:i+1]
	f.pos = f.pos[:i+1]
	return true
}

// fuseLocalImm folds the local read before f.code[i], an Int(k) the
// operator arith is consuming, into one ArithLocalI that pushes local op k,
// so x * 7 on a local takes one dispatch instead of two. A GetLocal2(a, b)
// gives up its second local: it becomes GetLocal(a) and the ArithLocalI
// reads b. Comparisons keep ArithI, which the following JumpIfFalse fuses
// into JumpUnlessI. A remainder keeps ArithI too, which the engine
// translates to the reciprocal OpRemI, which measured faster than a fused
// remainder.
// It reports the index of the
// ArithLocalI and whether it fused; f.pos[i] already holds the operator's
// position, which the ArithLocalI keeps for conversion errors.
func fuseLocalImm(f *fnState, i int, arith Arith, k int32) (int, bool) {
	// The local read must sit right before the Int with no jump landing on
	// the Int.
	if arith.IsComparison() || arith == ArithMod || i < 1 || f.barrier > i-1 {
		return 0, false
	}
	get := f.code[i-1]
	if get.Flags != 0 {
		return 0, false
	}
	switch get.Code {
	case OpGetLocal:
		f.code[i-1] = Op{Code: OpArithLocalI, Arith: arith, A: get.A, I: k}
		f.pos[i-1] = f.pos[i]
		f.code = f.code[:i]
		f.pos = f.pos[:i]
		return i - 1, true
	case OpGetLocal2:
		f.code[i-1] = Op{Code: OpGetLocal, A: get.A}
		f.code[i] = Op{Code: OpArithLocalI, Arith: arith, A: get.B, I: k}
		return i, true
	}
	return 0, false
}

// fuseImmStore folds f.code[i:i+3], GetLocal(t) then AddI(k) or SubI(k)
// then the SetLocal(t) that ends the code, into AddLocalI or SubLocalI of
// t, as t += k or t -= k in statement position needs: three dispatches
// become one. The VM computes a non-number through the full operator, so
// the fold keeps every result. The caller checks that no jump lands inside
// the window. It reports whether it fused.
func fuseImmStore(f *fnState, i int) bool {
	// Match a load, an immediate add or subtract, and a store to one local.
	get, ar, set := f.code[i], f.code[i+1], f.code[i+2]
	if get.Code != OpGetLocal || get.Flags != 0 || set.Code != OpSetLocal || get.A != set.A {
		return false
	}
	var code OpCode
	switch ar.Code {
	case OpAddI:
		code = OpAddLocalI
	case OpSubI:
		code = OpSubLocalI
	default:
		return false
	}

	// Keep the arithmetic's position, where a conversion error points.
	f.code[i] = Op{Code: code, A: get.A, I: ar.I}
	f.pos[i] = f.pos[i+1]
	f.code = f.code[:i+1]
	f.pos = f.pos[:i+1]
	return true
}

// finishCode applies the passes that run once a function's code is
// complete, threading its jumps and then numbering its inline cache slots,
// and returns the slot count. Every prototype's code, the program body's
// included, ends here.
func finishCode(code []Op) uint32 {
	threadJumps(code)
	return AssignICSlots(code)
}

// threadJumps retargets each jump that lands on an OpJump to where that
// jump chain ends, so a branch out of an if inside a loop goes straight to
// the loop head instead of through the back edge: one dispatch fewer each
// time it is taken. Only targets move; no instruction is added or removed,
// so every other offset stays valid. An OpJump meters its budget when it
// goes backward whichever way it pointed before, so it may take any final
// target. The conditional jumps meter nothing on the hot paths, so one is
// threaded only to a target past itself: threading never adds an unmetered
// back edge. The hop limit ends a chain of jumps that loops on itself.
//
// An unconditional jump whose chain ends on OpReturn becomes that return,
// so the arm of a conditional that returns (=return c ? a : b=) leaves in
// one dispatch instead of two. OpReturn reads no operand and depends on no
// position, so its copy behaves the same wherever it sits; the original
// stays in place for the code that reaches it.
func threadJumps(code []Op) {
	for i := range code {
		op := &code[i]
		if !jumpWithTarget(op.Code) {
			continue
		}

		// Follow the chain of unconditional jumps from the target.
		target := op.A
		for hops := 0; hops < 8 && int(target) < len(code) && code[target].Code == OpJump; hops++ {
			if code[target].A == target {
				break
			}
			target = code[target].A
		}
		if op.Code == OpJump && int(target) < len(code) && code[target].Code == OpReturn {
			*op = code[target]
			continue
		}
		if target == op.A || (op.Code != OpJump && int(target) <= i) {
			continue
		}
		op.A = target
	}
}

// jumpWithTarget reports whether the compiler's c jumps to the offset in A.
func jumpWithTarget(c OpCode) bool {
	switch c {
	case OpJump, OpJumpIfFalse, OpJumpIfFalseKeep, OpJumpIfTrue, OpJumpIfTrueKeep,
		OpJumpIfNotNullishKeep, OpJumpIfNotUndef, OpJumpNullish, OpJumpUnless, OpJumpUnlessI,
		OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal, OpJumpIfUnwalked, OpUnpackArray, OpJumpIfEntries:
		return true
	}
	return false
}

// localStoreKind returns the LocalStore operation flag for arithmetic kind k.
func localStoreKind(k Arith) (uint8, bool) {
	switch k {
	case ArithAdd:
		return LocalOpAdd, true
	case ArithSub:
		return LocalOpSub, true
	case ArithMul:
		return LocalOpMul, true
	case ArithDiv:
		return LocalOpDiv, true
	default:
		return 0, false
	}
}

// plainLocalExpr returns the symbol and slot of expr when it is a plain,
// initialized local of the current function, so an instruction may read the
// slot as its operand. Every fused read of a name asks it first. An imported
// name is none: it reads through its module's namespace, and its slot is never
// set.
func (c *bytecodeCompiler) plainLocalExpr(expr Expr) (symID, uint32, bool) {
	// Resolve expr as an initialized plain local in the active function frame.
	id, ok := unwrapParens(expr).(*IdentExpr)
	if !ok {
		return 0, 0, false
	}
	sid, ok := symID(id.sym-1), id.sym != 0
	if !ok || c.sem.symbols[sid].importIdx != 0 || int(c.sem.symbols[sid].fnScope) != c.cur().fnScope {
		return 0, 0, false
	}
	st := c.resolveStore(sid)
	if st.kind != storeLocal || st.tdz {
		return 0, 0, false
	}
	return sid, st.index, true
}

func (c *bytecodeCompiler) plainLocalReadU8(expr Expr) (uint8, bool) {
	_, slot, ok := c.plainLocalExpr(expr)
	if !ok || slot > math.MaxUint8 {
		return 0, false
	}
	return uint8(slot), true
}

func (c *bytecodeCompiler) i32Const(expr Expr) (int32, bool) {
	// Return exact 32-bit integer constant (excluding -0) for immediate superinstructions.
	cp, ok := evalConstExprCompile(c.sem, expr)
	if !ok || cp.kind != constPrimNum || math.IsNaN(cp.num) || math.IsInf(cp.num, 0) {
		return 0, false
	}
	i := int32(cp.num)
	if float64(i) != cp.num || (cp.num == 0 && math.Signbit(cp.num)) {
		return 0, false
	}
	return i, true
}

func (c *bytecodeCompiler) u8PosConst(expr Expr) (uint8, bool) {
	k, ok := c.i32Const(expr)
	if !ok || k <= 0 || k > math.MaxUint8 {
		return 0, false
	}
	return uint8(k), true
}

// localIndexOffset matches an element key that a fused element access
// computes from a plain local: idx itself, idx + k or idx - k with k a
// constant in 1..255. It returns the local and the signed offset.
func (c *bytecodeCompiler) localIndexOffset(key Expr) (uint8, int32, bool) {
	// A plain local index has no offset.
	key = unwrapParens(key)
	if i, ok := c.plainLocalReadU8(key); ok {
		return i, 0, true
	}

	// Otherwise match a local plus or minus a small positive constant.
	b, ok := key.(*BinaryExpr)
	if !ok || (b.Op != "+" && b.Op != "-") {
		return 0, 0, false
	}
	i, iok := c.plainLocalReadU8(b.Left)
	k, kok := c.u8PosConst(b.Right)
	if !iok || !kok {
		return 0, 0, false
	}

	// A subtraction stores its constant negated.
	if b.Op == "-" {
		return i, -int32(k), true
	}
	return i, int32(k), true
}

func (c *bytecodeCompiler) tryEmitLocalStore(dst uint8, rhs Expr) bool {
	// Emit OpLocalStore directly into dst for local-local arithmetic or local[idx + off] reads.
	switch r := unwrapParens(rhs).(type) {
	case *BinaryExpr:
		a, aok := c.plainLocalReadU8(r.Left)
		b, bok := c.plainLocalReadU8(r.Right)
		if !aok || !bok {
			return false
		}
		var kind uint8
		switch r.Op {
		case "+":
			kind = LocalOpAdd
		case "-":
			kind = LocalOpSub
		case "*":
			kind = LocalOpMul
		case "/":
			kind = LocalOpDiv
		default:
			return false
		}
		dstA := uint32(dst) | (uint32(a) << 16)
		c.emitAt(r.Sp.Start, Op{Code: OpLocalStore, Flags: kind, A: dstA, B: uint32(b)})
		return true
	case *MemberExpr:
		if !r.Computed || r.Optional {
			return false
		}
		arr, ok := c.plainLocalReadU8(r.Object)
		if !ok {
			return false
		}
		key := unwrapParens(r.Property)
		idx, off, ok := c.localIndexOffset(key)
		if !ok {
			return false
		}
		dstArr := uint32(dst) | (uint32(arr) << 16)
		idxOff := uint32(idx) | (uint32(uint16(int16(off))) << 16)
		at := c.emitAt(r.Sp.Start, Op{Code: OpLocalStore, Flags: LocalOpGetElem, A: dstArr, B: idxOff})
		objPos := unwrapParens(r.Object).Span().Start
		keyPos := key.Span().Start
		if objPos != r.Sp.Start || keyPos != r.Sp.Start {
			c.cur().sites = append(c.cur().sites, [3]uint32{uint32(at), objPos, keyPos})
		}
		return true
	}
	return false
}

func (c *bytecodeCompiler) tryEmitLocalStoreImm(dst uint8, rhs Expr) bool {
	// Emit OpLocalStore with a 32-bit integer immediate directly into dst.
	b, ok := unwrapParens(rhs).(*BinaryExpr)
	if !ok {
		return false
	}
	var kind uint8
	var src uint8
	var k int32
	switch b.Op {
	case "+":
		s, sok := c.plainLocalReadU8(b.Left)
		imm, kok := c.i32Const(b.Right)
		if !sok || !kok {
			return false
		}
		kind, src, k = LocalOpAddI, s, imm
	case "-":
		if s, sok := c.plainLocalReadU8(b.Left); sok {
			if imm, kok := c.i32Const(b.Right); kok {
				kind, src, k = LocalOpSubI, s, imm
				break
			}
		}
		if imm, kok := c.i32Const(b.Left); kok {
			if s, sok := c.plainLocalReadU8(b.Right); sok {
				kind, src, k = LocalOpSubImm, s, imm
				break
			}
		}
		return false
	case "*":
		if s, sok := c.plainLocalReadU8(b.Left); sok {
			if imm, kok := c.i32Const(b.Right); kok {
				kind, src, k = LocalOpMulI, s, imm
				break
			}
		}
		if imm, kok := c.i32Const(b.Left); kok {
			if s, sok := c.plainLocalReadU8(b.Right); sok {
				kind, src, k = LocalOpMulI, s, imm
				break
			}
		}
		return false
	case "/":
		s, sok := c.plainLocalReadU8(b.Left)
		imm, kok := c.i32Const(b.Right)
		if !sok || !kok {
			return false
		}
		kind, src, k = LocalOpDivI, s, imm
	default:
		return false
	}

	// Pack dst/src local slots and emit the immediate LocalStore instruction.
	dstSrc := uint32(dst) | (uint32(src) << 16)
	c.emitAt(b.Sp.Start, Op{Code: OpLocalStore, Flags: kind, A: dstSrc, B: uint32(k)})
	return true
}

func (c *bytecodeCompiler) emitNum(n float64) {
	// Emit compact OpInt for exact 32-bit integers (excluding -0), otherwise OpConst.
	if !math.IsNaN(n) && !math.IsInf(n, 0) {
		i := int32(n)
		if float64(i) == n && !(n == 0 && math.Signbit(n)) {
			c.emit(Op{Code: OpInt, I: i})
			return
		}
	}
	idx := c.addNumConst(n)
	c.emit(Op{Code: OpConst, A: idx})
}

func (c *bytecodeCompiler) emitConstPrim(cp constPrim) {
	switch cp.kind {
	case constPrimNum:
		c.emitNum(cp.num)
	case constPrimBool:
		if cp.b {
			c.emit(Op{Code: OpTrue})
		} else {
			c.emit(Op{Code: OpFalse})
		}
	case constPrimNull:
		c.emit(Op{Code: OpNull})
	case constPrimUndef:
		c.emit(Op{Code: OpUndef})
	}
}

func (c *bytecodeCompiler) allocSym(sid symID) symStore {
	// Allocate a local slot or heap cell for a symbol in the current function frame.
	f := c.cur()
	if st, ok := f.lookupStore(sid); ok {
		return st
	}
	sym := &c.sem.symbols[sid]
	if sym.global {
		return symStore{kind: storeGlobal, index: c.globalIdx(sym.name)}
	}
	slot := c.newLocal()
	kind := storeLocal
	if sym.captured {
		kind = storeCell
	}

	// Build the store for the symbol and remember it for later lookups.
	st := symStore{
		kind:  kind,
		index: slot,
		tdz:   sym.tdz,
		isCon: sym.kind == VarKindConst,
	}
	f.setStore(sid, st)
	return st
}

func (c *bytecodeCompiler) resolveStore(sid symID) symStore {
	// Return storage location for sid in the current function, creating an upvalue capture chain if needed.
	return c.resolveStoreAt(len(c.fns)-1, sid)
}

func (c *bytecodeCompiler) resolveStoreAt(fnIdx int, sid symID) symStore {
	// Reuse the store already resolved for this function.
	f := c.fns[fnIdx]
	if st, ok := f.lookupStore(sid); ok {
		return st
	}

	// A global needs no slot in any frame.
	sym := &c.sem.symbols[sid]
	if sym.global {
		return symStore{kind: storeGlobal, index: c.globalIdx(sym.name)}
	}

	// A symbol owned by this function gets a local slot, or a cell when closures capture it.
	if int(sym.fnScope) == f.fnScope {
		slot := f.nlocals
		f.nlocals++
		kind := storeLocal
		if sym.captured {
			kind = storeCell
		}
		st := symStore{kind: kind, index: slot, tdz: sym.tdz, isCon: sym.kind == VarKindConst}
		f.setStore(sid, st)
		return st
	}

	// Resolve in enclosing function and capture into current function's upvalue list.
	if fnIdx == 0 {
		slot := f.nlocals
		f.nlocals++
		st := symStore{kind: storeLocal, index: slot, tdz: sym.tdz, isCon: sym.kind == VarKindConst}
		f.setStore(sid, st)
		return st
	}

	// Capture the outer function's store as an upvalue of this function.
	outer := c.resolveStoreAt(fnIdx-1, sid)
	capKind := CaptureCell
	if outer.kind == storeUpval {
		capKind = CaptureUpval
	}
	upIdx := uint32(len(f.captures))
	f.captures = append(f.captures, Capture{Kind: capKind, Index: outer.index})
	st := symStore{kind: storeUpval, index: upIdx, tdz: sym.tdz, isCon: sym.kind == VarKindConst}
	f.setStore(sid, st)
	return st
}

func (c *bytecodeCompiler) emitGetSym(sid symID) {
	// Emit a folded constant or local/cell/upvalue load (with TDZ check when required).
	sym := &c.sem.symbols[sid]
	if sym.importIdx != 0 {
		imp := c.sem.esmImports[sym.importIdx-1]
		c.emitGetSym(imp.ns)
		c.emit(Op{Code: OpGetProp, A: uint32(c.atom(imp.prop))})
		return
	}
	if sym.safeFold && sym.constKind != constPrimNone {
		c.emitConstPrim(sym.constPrimVal())
		return
	}
	st := c.resolveStore(sid)
	switch st.kind {
	case storeLocal:
		if st.tdz {
			c.emit(Op{Code: OpGetLocalChk, A: st.index, B: uint32(c.atom(sym.name))})
		} else {
			c.emit(Op{Code: OpGetLocal, A: st.index})
		}
	case storeCell:
		if st.tdz {
			c.emit(Op{Code: OpGetCellChk, A: st.index, B: uint32(c.atom(sym.name))})
		} else {
			c.emit(Op{Code: OpGetCell, A: st.index})
		}
	case storeUpval:
		if st.tdz {
			c.emit(Op{Code: OpGetUpvalChk, A: st.index, B: uint32(c.atom(sym.name))})
		} else {
			c.emit(Op{Code: OpGetUpval, A: st.index})
		}
	case storeGlobal:
		c.emit(Op{Code: OpGetGlobal, A: st.index})
	}
}

// emitThis pushes this: the frame's, or, when the nearest enclosing
// non-arrow function is a derived constructor, its this binding, checked
// against use before super().
func (c *bytecodeCompiler) emitThis() {
	if sym, ok := c.thisBinding(); ok {
		c.emitGetSym(sym)
		return
	}
	c.emit(Op{Code: OpThis})
}

// thisBinding returns the symbol holding this when the nearest non-arrow
// function keeps it in a binding; otherwise this is the frame's own slot,
// which OpThis, OpGetPropThis and OpSetPropThis read.
func (c *bytecodeCompiler) thisBinding() (symID, bool) {
	for i := len(c.fns) - 1; i >= 0; i-- {
		f := c.fns[i]
		if f.isArrow {
			continue
		}
		if f.hasThis {
			return f.thisSym, true
		}
		break
	}
	return 0, false
}

func (c *bytecodeCompiler) emitSetSym(sid symID, isInit bool) {
	// Emit a local/cell/upvalue store, rejecting assignment to const bindings.
	if !isInit && c.sem.symbols[sid].importIdx != 0 {
		c.emit(Op{Code: OpThrowConst, A: uint32(c.atom(c.sem.symbols[sid].name))})
		return
	}
	st := c.resolveStore(sid)

	// An assignment to a binding in its dead zone throws before it stores,
	// and before a const binding refuses it.
	if !isInit && st.tdz {
		c.emitGetSym(sid)
		c.emit(Op{Code: OpPop})
	}
	if !isInit && st.isCon {
		c.emit(Op{Code: OpThrowConst, A: uint32(c.atom(c.sem.symbols[sid].name))})
		return
	}
	switch st.kind {
	case storeLocal:
		c.emit(Op{Code: OpSetLocal, A: st.index})
		c.markInit(sid, st, isInit)
	case storeCell:
		c.emit(Op{Code: OpSetCell, A: st.index})
		c.markInit(sid, st, isInit)
	case storeUpval:
		c.emit(Op{Code: OpSetUpval, A: st.index})
	case storeGlobal:
		c.emit(Op{Code: OpSetGlobal, A: st.index})
	}
}

func (c *bytecodeCompiler) initHoistedVars(fnScope int) {
	// Pre-allocate locals/cells for hoisted var and function declarations in fnScope.
	for _, id := range c.sem.hoistedVarsOf(fnScope) {
		st := c.allocSym(id)
		switch st.kind {
		case storeCell:
			c.emit(Op{Code: OpUndef})
			c.emit(Op{Code: OpNewCell})
			c.emit(Op{Code: OpSetLocal, A: st.index})
		case storeGlobal:
			c.emit(Op{Code: OpDeclareGlobal, A: st.index})
		}
	}
}

// emitPublish gives the session the program's Options.Publish bindings. Only
// closures may still use a binding then, and one they captured is a cell
// already, so the others keep their faster local slots until here.
func (c *bytecodeCompiler) emitPublish() {
	// Read the root scope, which is the first one the analyzer pushed.
	root := &c.sem.scopes[0]
	for _, name := range c.Publish {
		sid, ok := root.lookupBinding(name)
		if !ok || c.sem.symbols[sid].global {
			continue
		}

		// Name the binding's slot and how later programs may use it.
		kind := GlobalLet
		switch c.sem.symbols[sid].kind {
		case VarKindConst:
			kind = GlobalConst
		case VarKindVar:
			kind = GlobalVar
		}
		c.emit(Op{Code: OpBindGlobal, A: c.globalIdx(name), B: c.resolveStore(sid).index, Flags: kind})
	}
}

// markInit drops the TDZ check from later reads of sid in this function
// after an initializing store, which every later read in compile order
// follows at run time, unless the binding keeps its checks.
func (c *bytecodeCompiler) markInit(sid symID, st symStore, isInit bool) {
	if isInit && st.tdz && !c.sem.symbols[sid].keepCheck {
		st.tdz = false
		c.cur().setStore(sid, st)
	}
}

func (c *bytecodeCompiler) initLexicalSlot(sid symID) {
	// Initialize a lexical binding slot with the Uninit TDZ marker, or
	// undefined for a binding with no dead zone such as an import, wrapped
	// in a cell if captured. A local no access reads before its
	// initializing store needs neither.
	st := c.allocSym(sid)
	if st.kind == storeLocal && c.sem.symbols[sid].deadZoneUnread() {
		return
	}
	if c.sem.symbols[sid].tdz {
		c.emit(Op{Code: OpUninit})
	} else {
		c.emit(Op{Code: OpUndef})
	}
	if st.kind == storeCell {
		c.emit(Op{Code: OpNewCell})
	}
	c.emit(Op{Code: OpSetLocal, A: st.index})
}

// estimateTopOps estimates the top-level program bytecode length from the
// source bytes belonging to non-function top-level statements so large
// top-level literal tables avoid repeated code slice growth while IIFE bundles
// do not over-allocate.
func estimateTopOps(body []Stmt, srcLen int, esModule bool) int {
	if srcLen < 4096 {
		if len(body) == 0 {
			return 0
		}
		if esModule {
			return max(64, min(len(body)*16, 512))
		}
		return max(32, min(len(body)*8, 256))
	}
	var topBytes uint64
	for _, st := range body {
		if ed, ok := st.(*ExportDecl); ok && ed.Decl != nil {
			st = ed.Decl
		}
		switch s := st.(type) {
		case *FuncDecl:
			topBytes += 64
		case *ClassDecl:
			topBytes += 256
		case *ExprStmt:
			if isIIFEExpr(s.Expr) {
				topBytes += 64
			} else if sp := s.Span(); sp.End > sp.Start {
				topBytes += uint64(sp.End - sp.Start)
			}
		default:
			if sp := st.Span(); sp.End > sp.Start {
				topBytes += uint64(sp.End - sp.Start)
			}
		}
	}
	return int(min(topBytes/6, 1<<20))
}

// isIIFEExpr reports whether e is an immediately invoked function expression
// whose body compiles into a nested prototype rather than top-level code.
func isIIFEExpr(e Expr) bool {
	for {
		e = unwrapParens(e)
		switch x := e.(type) {
		case *UnaryExpr:
			e = x.Arg
		case *CallExpr:
			callee := unwrapParens(x.Callee)
			_, isFn := callee.(*FuncExpr)
			_, isArrow := callee.(*ArrowExpr)
			return isFn || isArrow
		default:
			return false
		}
	}
}

func (c *bytecodeCompiler) compileProgram(prog *ProgramAST) *CompileError {
	// Compile top-level statements directly into reserved program prototype slot 0.
	rootScope := int(prog.scopeID - 1)
	estOps := estimateTopOps(prog.Body, len(c.source), c.ESModule)
	f := &fnState{
		fnScope: rootScope,
		code:    make([]Op, 0, estOps),
		pos:     make([]uint32, 0, estOps),
		isAsync: !c.SyncModule,
	}
	c.fns = append(c.fns, f)
	nParams := uint32(0)
	if c.ESModule {
		// Reserve parameter slots 0, 1, 2 for (%exports, %import, %meta) and
		// box them into cells so nested closures and getters can capture them.
		nParams = 3
		for _, sid := range []symID{c.sem.esmExportsSym, c.sem.esmImportSym, c.sem.esmMetaSym} {
			st := c.allocSym(sid)
			if st.kind == storeCell {
				c.emit(Op{Code: OpGetLocal, A: st.index})
				c.emit(Op{Code: OpNewCell})
				c.emit(Op{Code: OpSetLocal, A: st.index})
			}
		}
		if c.sem.hasESMDefault {
			c.initLexicalSlot(c.sem.esmDefaultSym)
		}
		for _, entry := range c.sem.esmImportOrder {
			c.initLexicalSlot(entry.sym)
		}
	}
	c.initHoistedVars(rootScope)

	// Start the top-level bindings, load the imports into theirs, then
	// compile the top-level statements.
	c.initHoistedLexicals(prog.Body)
	if c.ESModule {
		if err := c.hoistESMFuncs(prog.Body); err != nil {
			return err
		}
		c.emitESMExportGetters(prog.Body)
	}
	if err := c.emitImports(prog.Body); err != nil {
		return err
	}
	if c.ESModule {
		c.emitESMReexports(prog.Body)
	}
	if err := c.compileProgramBody(prog.Body); err != nil {
		return err
	}

	// Return undefined from the program body and close its function state.
	c.emitPublish()
	c.emit(Op{Code: OpUndef})
	c.emit(Op{Code: OpReturn})
	c.fns = c.fns[:len(c.fns)-1]

	// Finish the code and store the program prototype in reserved slot 0.
	icLen := finishCode(f.code)
	var ic Ic
	if !c.SyncModule {
		ic = c.allocIcSlab(int(icLen))
	}
	b := c.allocProtoBundle()
	b.meta = ProtoMeta{Pos: f.pos, Callees: f.callees, Sites: f.sites, ICLen: icLen}
	b.proto = FuncProto{
		IC:            ic,
		Code:          f.code,
		Meta:          &b.meta,
		Name:          c.atom("<program>"),
		NParams:       nParams,
		NLocals:       f.nlocals,
		SourceTag:     ProgramSourceTag,
		IsAsync:       !c.SyncModule,
		IsProgram:     !c.SyncModule,
		IsModuleEntry: c.SyncModule,
	}
	c.protos[0] = &b.proto
	return nil
}

func (c *bytecodeCompiler) compileFuncDecl(fd *FuncDecl) *CompileError {
	// Compile function declaration and bind its closure to its hoisted symbol.
	idx, err := c.compileFunction(fd, fd.Name, fd.Params, fd.Body, nil, fd.Async, fd.Generator, false, false, false, fd.Sp)
	if err != nil {
		return err
	}
	c.pos = fd.Sp.Start
	c.emit(Op{Code: OpClosure, A: idx})
	if fd.sym != 0 {
		sid := symID(fd.sym - 1)
		c.emitSetSym(sid, true)
	} else {
		c.emit(Op{Code: OpPop})
	}
	return nil
}

func (c *bytecodeCompiler) compileFunction(
	node Node,
	name string,
	params []FuncParam,
	bodyStmt *BlockStmt,
	bodyExpr Expr,
	isAsync, isGen, isArrow, isCtor, isDerived bool,
	sp Span,
) (uint32, *CompileError) {
	// Push new function compilation state, bind parameters, emit body, and finalize FuncProto.
	fScope := nodeScopeID(node)
	f := c.acquireFn(fScope)
	f.isAsync = isAsync
	f.isGenerator = isGen
	f.isArrow = isArrow
	f.isCtor = isCtor
	f.isDerived = isDerived
	c.fns = append(c.fns, f)

	// Calculate formal parameter count and Function.prototype.length (params before first default/rest).
	var length uint32
	sawDefaultOrRest := false
	for _, param := range params {
		if param.Rest || param.Default != nil {
			sawDefaultOrRest = true
		}
		if !sawDefaultOrRest {
			length++
		}
	}
	nparams := uint32(len(params))
	for i, param := range params {
		if param.Rest {
			nparams = uint32(i)
			break
		}
	}

	// Reserve the parameter slots first: the frame passes parameter i in
	// local i. A plain parameter before any default, pattern or rest is
	// its own binding; any other parameter gets a slot that its pattern is
	// bound from below, after the defaults before it ran. A sloppy function
	// may repeat a plain name, whose last parameter is the binding: an
	// earlier one keeps a slot nothing binds from (shadowed).
	var slotBuf [8]symStore
	var plainBuf [8]bool
	var shadowBuf [8]bool
	var slots []symStore
	var plain, shadowed []bool
	if int(nparams) <= len(slotBuf) {
		slots, plain, shadowed = slotBuf[:nparams], plainBuf[:nparams], shadowBuf[:nparams]
	} else {
		slots = make([]symStore, nparams)
		plain = make([]bool, nparams)
		shadowed = make([]bool, nparams)
	}

	// Track the last occurrence of repeated plain parameter names for large lists.
	var last map[symID]int
	if int(nparams) > len(slotBuf) {
		last = make(map[symID]int, nparams)
		for i := range nparams {
			if ip, ok := params[i].Pattern.(*IdentPattern); ok && params[i].Default == nil && ip.sym != 0 {
				last[symID(ip.sym-1)] = int(i)
			}
		}
	}
	prefix := true
	for i := range slots {
		ip, ok := params[i].Pattern.(*IdentPattern)
		prefix = prefix && ok && params[i].Default == nil
		if prefix && ip.sym != 0 {
			sid := symID(ip.sym - 1)
			isLast := true
			if last != nil {
				isLast = last[sid] == i
			} else {
				for j := i + 1; j < int(nparams); j++ {
					if jp, ok2 := params[j].Pattern.(*IdentPattern); ok2 && params[j].Default == nil && jp.sym == ip.sym {
						isLast = false
						break
					}
				}
			}
			if isLast {
				slots[i], plain[i] = c.allocSym(sid), true
				continue
			}
			shadowed[i] = true
		}
		slots[i] = symStore{kind: storeLocal, index: c.newLocal()}
	}

	// Name the local that receives new.target, first of all the code.
	if sid, ok := c.sem.targetSym[fScope]; ok {
		st := c.allocSym(sid)
		c.emit(Op{Code: OpNewTarget, A: st.index})
		if st.kind == storeCell {
			c.emit(Op{Code: OpGetLocal, A: st.index})
			c.emit(Op{Code: OpNewCell})
			c.emit(Op{Code: OpSetLocal, A: st.index})
		}
	}

	// Build the arguments object once, before the parameters bind: a
	// captured parameter's slot turns into its cell.
	if sid, ok := c.sem.argsSym[fScope]; ok {
		f.needsExtra = true
		st := c.allocSym(sid)
		c.emit(Op{Code: OpArguments})
		if st.kind == storeCell {
			c.emit(Op{Code: OpNewCell})
		}
		c.emit(Op{Code: OpSetLocal, A: st.index})
	}

	// In standard JavaScript this is unbound while the parameters bind, and a
	// default may call super(); psychoscript starts the constructor after them.
	if isDerived && c.Standard {
		c.startDerived(f, node)
	}

	// Give each name a pattern, default or rest parameter binds its slot
	// first, a cell if it is captured, so the stores below find the cell
	// and a default's closure can capture a parameter bound after it.
	for i, param := range params {
		if param.Rest || !plain[i] && !shadowed[i] {
			c.initPatternSlots(param.Pattern)
		}
	}

	// Bind the parameters in order: box captured plain ones into cells,
	// apply defaults, destructure patterns and collect the rest.
	for i, param := range params {
		if param.Rest {
			c.emit(Op{Code: OpRest, A: uint32(i)})
			if err := c.bindPattern(param.Pattern, true); err != nil {
				return 0, err
			}
			continue
		}
		st := slots[i]
		if shadowed[i] {
			continue
		}
		if plain[i] {
			if st.kind == storeCell {
				c.emit(Op{Code: OpGetLocal, A: st.index})
				c.emit(Op{Code: OpNewCell})
				c.emit(Op{Code: OpSetLocal, A: st.index})
			}
			continue
		}
		c.emit(Op{Code: OpGetLocal, A: st.index})
		if param.Default != nil {
			skip := c.emit(Op{Code: OpJumpIfNotUndef})
			c.emit(Op{Code: OpPop})
			if err := c.compileNamed(param.Default, patternName(param.Pattern)); err != nil {
				return 0, err
			}
			c.patch(skip)
		}
		if err := c.bindPattern(param.Pattern, true); err != nil {
			return 0, err
		}
	}

	// The default derived constructor passes all its arguments to super().
	if isDerived && !c.Standard {
		c.startDerived(f, node)
	}
	if isDerived && node == c.defaultCtor {
		f.needsExtra = true
		c.emit(Op{Code: OpRest, Flags: RestArgs})
		c.emit(Op{Code: OpSuperCall, A: math.MaxUint32, B: f.ntLocal})
		c.emit(Op{Code: OpPop})
	}

	// A named function expression binds its own name to itself.
	if fe, ok := node.(*FuncExpr); ok {
		if fe.sym != 0 {
			sid := symID(fe.sym - 1)
			c.initLexicalSlot(sid)
			c.emit(Op{Code: OpCallee})
			c.emitSetSym(sid, true)
		}
	}

	// Start a generator and hoist the function's var declarations.
	if isGen {
		c.emit(Op{Code: OpGeneratorStart})
	}
	if node != c.defaultCtor {
		c.initHoistedVars(fScope)
	}

	// Compile function body (block or concise arrow expression).
	if bodyStmt != nil {
		if err := c.compileStmtList(bodyStmt.Body); err != nil {
			return 0, err
		}
		c.emit(Op{Code: OpUndef})
		if isCtor && isDerived {
			c.emit(Op{Code: OpCtorReturn})
		} else {
			c.emit(Op{Code: OpReturn})
		}
	} else if bodyExpr != nil {
		if err := c.compileExpr(bodyExpr); err != nil {
			return 0, err
		}
		c.emit(Op{Code: OpReturn})
	}

	// Close the function state and derive the class kind.
	c.fns = c.fns[:len(c.fns)-1]
	classKind := uint8(0)
	if isCtor {
		if isDerived {
			classKind = ClassDerived
		} else {
			classKind = ClassBase
		}
	}
	idx := c.finishProto(f, protoShape{
		name: name, nparams: nparams, length: length, text: [2]uint32{sp.Start, sp.End},
		isAsync: isAsync, isGen: isGen, isArrow: isArrow, class: classKind,
		implicit: node == c.defaultCtor,
	})
	c.releaseFn(f)
	return idx, nil
}

// startDerived begins derived constructor node, compiled in f. It receives its
// new target as this: keep the target in a local and leave this uninitialized
// until super() binds it, in the frame and in the this binding that the
// constructor and its arrows read.
func (c *bytecodeCompiler) startDerived(f *fnState, node Node) {
	// Move the new target out of the frame's this.
	f.ntLocal = c.newLocal()
	c.emit(Op{Code: OpThis})
	c.emit(Op{Code: OpSetLocal, A: f.ntLocal})
	c.emit(Op{Code: OpUninit})
	c.emit(Op{Code: OpSuperBind})

	// The default constructor has no code that could read a binding.
	if fe, ok := node.(*FuncExpr); ok && fe.thisSym != 0 {
		sid := symID(fe.thisSym - 1)
		f.thisSym, f.hasThis = sid, true
		c.initLexicalSlot(sid)
	}
}

// protoShape is what a finished prototype records beyond its code: its name,
// parameter counts, source text span and kind.
type protoShape struct {
	// name is the function's name.
	name string
	// nparams counts the formal parameters before a rest parameter.
	nparams uint32
	// length is Function.prototype.length.
	length uint32
	// text is the start and end of the function's source text.
	text [2]uint32
	// isAsync, isGen and isArrow mark the function's kind.
	isAsync, isGen, isArrow bool
	// class is ClassBase or ClassDerived for a class constructor.
	class uint8
	// implicit marks a default class constructor, which a stack leaves out.
	implicit bool
}

// finishProto registers closed function state f as a prototype and returns
// its index.
func (c *bytecodeCompiler) finishProto(f *fnState, shape protoShape) uint32 {
	// Copy finalized slices into tight slabs so f's scratch buffers can be reused.
	icLen := finishCode(f.code)
	code := c.opSlab.copy(c.firstSlab(64, 256), 256*c.slabScale, f.code)
	pos := c.posSlab.copy(c.firstSlab(64, 256), 256*c.slabScale, f.pos)
	captures := c.captureSlab.copy(c.firstSlab(8, 32), 32*c.slabScale, f.captures)
	callees := c.calleeSlab.copy(c.firstSlab(8, 64), 64*c.slabScale, f.callees)
	sites := c.siteSlab.copy(c.firstSlab(8, 64), 64*c.slabScale, f.sites)

	// Populate the slab-allocated prototype bundle and append it to c.protos.
	b := c.allocProtoBundle()
	b.text = shape.text
	b.meta = ProtoMeta{
		Pos:      pos,
		Captures: captures,
		Callees:  callees,
		Sites:    sites,
		Text:     &b.text,
		ICLen:    icLen,
	}
	b.proto = FuncProto{
		IC:          c.allocIcSlab(int(icLen)),
		Code:        code,
		Meta:        &b.meta,
		Name:        c.atom(shape.name),
		NParams:     shape.nparams,
		Length:      shape.length,
		NLocals:     f.nlocals,
		IsAsync:     shape.isAsync,
		IsGenerator: shape.isGen,
		IsArrow:     shape.isArrow,
		Class:       shape.class,
		Implicit:    shape.implicit || c.internal,
		Home:        f.hasHome,
		NeedsExtra:  f.needsExtra,
	}
	c.lastHome = f.hasHome
	protoIdx := uint32(len(c.protos))
	c.protos = append(c.protos, &b.proto)
	return protoIdx
}

func (c *bytecodeCompiler) compileStmt(st Stmt) *CompileError {
	c.cancel.step()
	if st == nil {
		return nil
	}
	c.pos = st.Span().Start
	// Dispatch bytecode emission for each statement node kind.
	switch s := st.(type) {
	case *ImportDecl:
		// A top-level import loaded before the body; one in a function
		// fails when it runs.
		if len(c.fns) > 1 {
			c.emitAt(s.Sp.Start, Op{Code: OpThrowSyntax, A: uint32(c.atom(importNotTop))})
		}
		return nil
	case *ExportDecl:
		if s.Decl != nil {
			if _, isFn := s.Decl.(*FuncDecl); isFn {
				return nil
			}
			return c.compileStmt(s.Decl)
		}
		if s.Kind == ExportDeclDefault && s.Expr != nil {
			if err := c.compileNamed(s.Expr, "default"); err != nil {
				return err
			}
			c.emitSetSym(c.sem.esmDefaultSym, true)
		}
		return nil
	case *EmptyStmt:
		return nil
	case *DebuggerStmt:
		c.emitAt(s.Sp.Start, Op{Code: OpThrowUnsupported, A: uint32(c.atom(syntaxUnsupported("DebuggerStatement")))})
		return nil
	case *UnsupportedStmt:
		c.emitAt(s.Sp.Start, Op{Code: OpThrowUnsupported, A: uint32(c.atom(syntaxUnsupported(s.Kind)))})
		return nil
	case *WithStmt:
		// The statement throws when it runs. Its body, which never runs, is
		// compiled for the jumps with no target that oxc's semantic pass
		// reports there.
		c.emitAt(s.Sp.Start, Op{Code: OpThrowUnsupported, A: uint32(c.atom(syntaxUnsupported("WithStatement")))})
		return c.compileStmt(s.Body)
	case *BlockStmt:
		return c.compileBlock(s)
	case *ExprStmt:
		return c.compileExprStmt(s.Expr)
	case *VarDecl:
		return c.compileVarDecl(s)
	case *FuncDecl:
		// A list defines its functions when its scope starts; one standing
		// as an if branch or a label's body is never defined, as in
		// psychoscript, so its binding stays undefined.
		return nil
	case *ClassDecl:
		if s.Declare {
			return nil
		}
		return c.compileClassDecl(s)
	case *IfStmt:
		return c.compileIf(s)
	case *WhileStmt:
		return c.compileWhile(s)
	case *DoWhileStmt:
		return c.compileDoWhile(s)
	case *ForStmt:
		return c.compileFor(s)
	case *ForInOfStmt:
		return c.compileForInOf(s)
	case *ReturnStmt:
		return c.compileReturn(s)
	case *ThrowStmt:
		if err := c.compileExpr(s.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpThrow})
		return nil
	case *BreakStmt:
		return c.compileJumpOut(true, s.Label, s.Sp.Start)
	case *ContinueStmt:
		return c.compileJumpOut(false, s.Label, s.Sp.Start)
	case *LabeledStmt:
		return c.compileLabeled(s)
	case *SwitchStmt:
		return c.compileSwitch(s)
	case *TryStmt:
		return c.compileTry(s)
	default:
		return nil
	}
}

func (c *bytecodeCompiler) compileBlock(b *BlockStmt) *CompileError {
	return c.compileStmtList(b.Body)
}

// compileStmtList compiles the statements of one scope: it starts the
// scope's hoisted lexical bindings in their dead zone, so closures made
// before a declaration share its cell, defines the function declarations,
// then compiles the other statements in order.
func (c *bytecodeCompiler) compileStmtList(stmts []Stmt) *CompileError {
	c.initHoistedLexicals(stmts)
	return c.compileStmtBody(stmts)
}

// compileProgramBody compiles a script's top-level stmts. As psychoscript's
// compile_program, the last runtime statement, past erased TypeScript
// declarations, returns its value when it is an expression statement: the
// program's completion value, which the host awaits and prints. A module
// entry returns nothing.
func (c *bytecodeCompiler) compileProgramBody(stmts []Stmt) *CompileError {
	// Find the last runtime statement; with none, or in a module entry, the
	// body compiles as any other.
	last := len(stmts) - 1
	for c.TypeScript && last >= 0 && erasedStmt(stmts[last]) {
		last--
	}
	if last < 0 || c.SyncModule || c.ESModule {
		return c.compileStmtBody(stmts)
	}
	es, ok := stmts[last].(*ExprStmt)
	if !ok {
		return c.compileStmtBody(stmts)
	}

	// The erased statements past last compile to nothing.
	if err := c.compileStmtBody(stmts[:last]); err != nil {
		return err
	}
	c.pos = es.Sp.Start
	if err := c.compileExpr(es.Expr); err != nil {
		return err
	}
	c.emitPublish()
	c.emit(Op{Code: OpReturn})
	return nil
}

// erasedStmt reports whether st is a TypeScript declaration that compiles
// to nothing, as psychoscript's is_erased_stmt.
func erasedStmt(st Stmt) bool {
	switch s := st.(type) {
	case *EmptyStmt:
		return s.Erased
	case *FuncDecl:
		return s.Declare
	case *VarDecl:
		return s.Declare
	case *ClassDecl:
		return s.Declare
	}
	return false
}

// compileStmtBody compiles stmts whose hoisted lexical bindings have
// started: their function declarations first, then the rest in order.
func (c *bytecodeCompiler) compileStmtBody(stmts []Stmt) *CompileError {
	if !c.ESModule || len(c.fns) > 1 {
		for _, st := range stmts {
			if fd, ok := st.(*FuncDecl); ok && !fd.Declare {
				if err := c.compileFuncDecl(fd); err != nil {
					return err
				}
			}
		}
	}
	for _, st := range stmts {
		if _, isFn := st.(*FuncDecl); isFn {
			continue
		}
		if err := c.compileStmt(st); err != nil {
			return err
		}
	}
	return nil
}

// initHoistedLexicals starts the let, const and class bindings the analyzer
// hoisted from stmts in their dead zone.
func (c *bytecodeCompiler) initHoistedLexicals(stmts []Stmt) {
	for _, st := range stmts {
		if ed, ok := st.(*ExportDecl); ok {
			if ed.Decl == nil {
				continue
			}
			st = ed.Decl
		}
		if !isHoistedStmt(st) {
			continue
		}
		switch s := st.(type) {
		case *VarDecl:
			for _, d := range s.Decls {
				c.initPatternSlots(d.ID)
			}
		case *ClassDecl:
			c.initLexicalSlot(symID(s.sym - 1))
		case *ImportDecl:
			for _, spec := range s.Specs {
				if spec.Local.sym != 0 {
					sid := symID(spec.Local.sym - 1)
					if c.sem.symbols[sid].importIdx != 0 {
						continue
					}
					c.initLexicalSlot(sid)
				}
			}
		}
	}
}

// hoistESMFuncs compiles top-level function declarations (including exported
// functions) before export getters and imports run, so circularly imported
// modules see initialized hoisted functions immediately.
func (c *bytecodeCompiler) hoistESMFuncs(stmts []Stmt) *CompileError {
	for _, st := range stmts {
		if fd, ok := st.(*FuncDecl); ok && !fd.Declare {
			if err := c.compileFuncDecl(fd); err != nil {
				return err
			}
			continue
		}
		if ed, ok := st.(*ExportDecl); ok && ed.Decl != nil {
			if fd, ok := ed.Decl.(*FuncDecl); ok && !fd.Declare {
				if err := c.compileFuncDecl(fd); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// emitESMExportGetters registers live getter accessors on %exports for every
// local export declared in stmts.
func (c *bytecodeCompiler) emitESMExportGetters(stmts []Stmt) {
	var emitPat func(pat Pattern)
	emitPat = func(pat Pattern) {
		switch p := pat.(type) {
		case *IdentPattern:
			if p.sym != 0 {
				c.emitExportGetter(p.Name, symID(p.sym-1))
			}
		case *ArrayPattern:
			for _, el := range p.Elems {
				if el.Pattern != nil {
					emitPat(el.Pattern)
				}
			}
		case *ObjectPattern:
			for _, prop := range p.Props {
				if prop.Value != nil {
					emitPat(prop.Value)
				}
			}
		}
	}

	for _, st := range stmts {
		ed, ok := st.(*ExportDecl)
		if !ok {
			continue
		}
		switch ed.Kind {
		case ExportDeclDefault:
			if ed.Decl != nil {
				if sid, ok := nodeSymID(ed.Decl); ok {
					c.emitExportGetter("default", sid)
				}
			} else if ed.Expr != nil && c.sem.hasESMDefault {
				c.emitExportGetter("default", c.sem.esmDefaultSym)
			}
		case ExportDeclNamed:
			if ed.Decl != nil {
				switch d := ed.Decl.(type) {
				case *VarDecl:
					for _, decl := range d.Decls {
						emitPat(decl.ID)
					}
				case *FuncDecl:
					if d.sym != 0 {
						c.emitExportGetter(d.Name, symID(d.sym-1))
					}
				case *ClassDecl:
					if d.sym != 0 {
						c.emitExportGetter(d.Name, symID(d.sym-1))
					}
				}
			} else if ed.Source == "" {
				for _, spec := range ed.Specs {
					if spec.LocalIdent != nil && spec.LocalIdent.sym != 0 {
						c.emitExportGetter(spec.Exported, symID(spec.LocalIdent.sym-1))
					}
				}
			}
		}
	}
}

// emitExportGetter compiles a minimal upvalue-reading getter closure for sid
// and registers it as an enumerable getter named exportedName on %exports.
func (c *bytecodeCompiler) emitExportGetter(exportedName string, sid symID) {
	// Re-export of a live import binding: forward from its import namespace.
	sym := &c.sem.symbols[sid]
	if sym.importIdx != 0 {
		imp := c.sem.esmImports[sym.importIdx-1]
		c.emitGetSym(c.sem.esmImportSym)
		c.emit(Op{Code: OpUndef})
		c.emitGetSym(c.sem.esmExportsSym)
		c.emitNum(importReexport)
		c.emitGetSym(imp.ns)
		c.emit(Op{Code: OpConst, A: c.addStrConst(exportedName)})
		c.emit(Op{Code: OpConst, A: c.addStrConst(imp.prop)})
		c.emit(Op{Code: OpCall, A: 5})
		c.emit(Op{Code: OpPop})
		return
	}

	// An unmutated hoisted top-level function declaration already holds its final
	// closure value before imports or module code run, so export it directly
	// without allocating a getter prototype, closure, or accessor entry.
	if sym.isFuncDecl && !sym.mutated && !sym.tdz && sym.fnScope == 0 {
		c.emitGetSym(c.sem.esmImportSym)
		c.emit(Op{Code: OpUndef})
		c.emitGetSym(c.sem.esmExportsSym)
		c.emitNum(importExportValue)
		c.emit(Op{Code: OpConst, A: c.addStrConst(exportedName)})
		c.emitGetSym(sid)
		c.emit(Op{Code: OpCall, A: 4})
		c.emit(Op{Code: OpPop})
		return
	}

	// Build a two-instruction getter reading sid from its captured cell.
	st := c.resolveStore(sid)
	var codeBuf [2]Op
	if sym.tdz {
		codeBuf[0] = Op{Code: OpGetUpvalChk, A: 0, B: uint32(c.atom(sym.name))}
	} else {
		codeBuf[0] = Op{Code: OpGetUpval, A: 0}
	}
	codeBuf[1] = Op{Code: OpReturn}

	// Populate the getter prototype bundle in slabs and register it on %exports.
	var capBuf [1]Capture
	capBuf[0] = Capture{Kind: CaptureCell, Index: st.index}
	b := c.allocProtoBundle()
	b.meta = ProtoMeta{
		Pos:      c.allocPosZero(2),
		Captures: c.captureSlab.copy(c.firstSlab(8, 32), 32*c.slabScale, capBuf[:]),
	}

	// Intern the getter name without heap formatting and register the prototype.
	var getterNameBuf [64]byte
	getterName := append(getterNameBuf[:0], "get "...)
	getterName = append(getterName, exportedName...)
	b.proto = FuncProto{
		Code:    c.opSlab.copy(c.firstSlab(64, 256), 256*c.slabScale, codeBuf[:]),
		Meta:    &b.meta,
		Name:    c.atoms.internBytes(getterName),
		IsArrow: true,
	}
	protoIdx := uint32(len(c.protos))
	c.protos = append(c.protos, &b.proto)

	// Register the getter closure on %exports via the module import helper.
	c.emitGetSym(c.sem.esmImportSym)
	c.emit(Op{Code: OpUndef})
	c.emitGetSym(c.sem.esmExportsSym)
	c.emitNum(importExportGetter)
	c.emit(Op{Code: OpConst, A: c.addStrConst(exportedName)})
	c.emit(Op{Code: OpClosure, A: protoIdx})
	c.emit(Op{Code: OpCall, A: 4})
	c.emit(Op{Code: OpPop})
}

// emitESMReexports links `export { ... } from "..."` and `export * [as ns] from "..."`.
func (c *bytecodeCompiler) emitESMReexports(stmts []Stmt) {
	for _, st := range stmts {
		ed, ok := st.(*ExportDecl)
		if !ok || ed.Source == "" {
			continue
		}
		switch ed.Kind {
		case ExportDeclNamed:
			for _, spec := range ed.Specs {
				c.emitGetSym(c.sem.esmImportSym)
				c.emit(Op{Code: OpUndef})
				c.emitGetSym(c.sem.esmExportsSym)
				c.emitNum(importReexport)
				c.emitImportCall(spec.Sp.Start, ed.Source, uint32(ImportSpecNamespace), "")
				c.emit(Op{Code: OpConst, A: c.addStrConst(spec.Exported)})
				c.emit(Op{Code: OpConst, A: c.addStrConst(spec.Local)})
				c.emit(Op{Code: OpCall, A: 5})
				c.emit(Op{Code: OpPop})
			}
		case ExportDeclAll:
			if ed.StarAs != "" {
				c.emitGetSym(c.sem.esmImportSym)
				c.emit(Op{Code: OpUndef})
				c.emitGetSym(c.sem.esmExportsSym)
				c.emitNum(importExportValue)
				c.emit(Op{Code: OpConst, A: c.addStrConst(ed.StarAs)})
				c.emitImportCall(ed.Sp.Start, ed.Source, uint32(ImportSpecNamespace), "")
				c.emit(Op{Code: OpCall, A: 4})
				c.emit(Op{Code: OpPop})
			} else {
				c.emitGetSym(c.sem.esmImportSym)
				c.emit(Op{Code: OpUndef})
				c.emitGetSym(c.sem.esmExportsSym)
				c.emitNum(importReexportAll)
				c.emitImportCall(ed.Sp.Start, ed.Source, uint32(ImportSpecNamespace), "")
				c.emit(Op{Code: OpCall, A: 3})
				c.emit(Op{Code: OpPop})
			}
		}
	}
}

// emitImports loads each top-level import declaration's bindings in source
// order through the host's %import(specifier, kind, name) hook: kind 0 a
// default import, 1 a namespace, 2 a named export, 3 a bare import. A
// phased declaration is refused at its start when it is reached, as
// psychoscript does (compiler.rs 1948-1950).
func (c *bytecodeCompiler) emitImports(stmts []Stmt) *CompileError {
	if c.ESModule {
		// Track loaded import specifiers in a stack array for typical modules.
		var loadedBuf [16]bool
		loaded := loadedBuf[:0]
		if n := len(c.sem.esmImportOrder); n <= len(loadedBuf) {
			loaded = loadedBuf[:n]
		} else {
			loaded = make([]bool, n)
		}
		for _, st := range stmts {
			d, ok := st.(*ImportDecl)
			if !ok {
				continue
			}
			if d.Phase {
				return unsupportedAt("This form of `import`", d.Sp.Start)
			}
			idx, nsSym, ok := c.sem.esmImportNsLookup(d.Source)
			if ok && !loaded[idx] {
				loaded[idx] = true
				c.emitImportCall(d.Sp.Start, d.Source, uint32(ImportSpecNamespace), "")
				c.emitSetSym(nsSym, true)
			}
			for _, spec := range d.Specs {
				if spec.Kind == ImportSpecNamespace && spec.Local.sym != 0 {
					c.emitGetSym(nsSym)
					c.emitSetSym(symID(spec.Local.sym-1), true)
				}
			}
		}
		return nil
	}
	for _, st := range stmts {
		d, ok := st.(*ImportDecl)
		if !ok {
			continue
		}
		if d.Phase {
			return unsupportedAt("This form of `import`", d.Sp.Start)
		}
		if len(d.Specs) == 0 {
			c.emitImportCall(d.Sp.Start, d.Source, importBare, "")
			c.emit(Op{Code: OpPop})
			continue
		}
		for _, spec := range d.Specs {
			c.emitImportCall(spec.Sp.Start, d.Source, uint32(spec.Kind), spec.Imported)
			if spec.Local.sym != 0 {
				sid := symID(spec.Local.sym - 1)
				c.emitSetSym(sid, true)
			} else {
				c.emit(Op{Code: OpPop})
			}
		}
	}
	return nil
}

// importGlobal names the host's import hook, host.ImportGlobal.
const importGlobal = "%import"

// importNotTop is the SyntaxError an import declaration in a function
// throws when it runs.
const importNotTop = "An import declaration may only appear at the top level of the program."

// The %import kinds beyond an ImportSpecKind.
const (
	importBare         = 3
	importDynamic      = 4
	importExportGetter = 5
	importReexport     = 6
	importReexportAll  = 7
	importExportValue  = 8
)

// emitImportCall emits %import(source, kind[, name]) at pos.
func (c *bytecodeCompiler) emitImportCall(pos uint32, source string, kind uint32, name string) {
	// Push the hook, an undefined this, the specifier, the kind and a named
	// import's export name, then call the hook.
	if c.ESModule {
		c.emitGetSym(c.sem.esmImportSym)
	} else {
		c.emit(Op{Code: OpGetGlobal, A: c.globalIdx(importGlobal)})
	}
	c.emit(Op{Code: OpUndef})
	c.emit(Op{Code: OpConst, A: c.addStrConst(source)})
	c.emitNum(float64(kind))
	argc := uint32(2)
	if kind == uint32(ImportSpecNamed) {
		c.emit(Op{Code: OpConst, A: c.addStrConst(name)})
		argc = 3
	}
	c.emitAt(pos, Op{Code: OpCall, A: argc})
}

// compileImportCall compiles a dynamic import: the specifier, converted
// to a string, then the options, evaluated and dropped.
func (c *bytecodeCompiler) compileImportCall(e *ImportCallExpr) *CompileError {
	// Push the hook, an undefined this and the specifier.
	if c.ESModule {
		c.emitGetSym(c.sem.esmImportSym)
	} else {
		c.emit(Op{Code: OpGetGlobal, A: c.globalIdx(importGlobal)})
	}
	c.emit(Op{Code: OpUndef})
	if err := c.compileExpr(e.Source); err != nil {
		return err
	}

	// Convert the specifier before the options run, then drop them.
	if e.Options != nil {
		c.emitAt(e.Source.Span().Start, Op{Code: OpToStr})
		if err := c.compileExpr(e.Options); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
	}

	// Call the hook as a dynamic import.
	c.emitNum(importDynamic)
	c.emitAt(e.Sp.Start, Op{Code: OpCall, A: 2})
	return nil
}

func (c *bytecodeCompiler) compileExprStmt(e Expr) *CompileError {
	// Lower standalone increment/decrement and yield statements cleanly without extra stack traffic.
	if u, ok := e.(*UpdateExpr); ok {
		if id, ok := unwrapParens(u.Arg).(*IdentExpr); ok {
			if id.sym != 0 {
				sid := symID(id.sym - 1)
				st := c.resolveStore(sid)
				if st.kind == storeLocal && !st.tdz && !st.isCon {
					if u.Op == "++" {
						c.emit(Op{Code: OpIncLocal, A: st.index})
					} else {
						c.emit(Op{Code: OpDecLocal, A: st.index})
					}
					return nil
				}
			}
		}
		if err := c.compileUpdateAs(u, true); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
		return nil
	}
	if a, ok := e.(*AssignExpr); ok {
		if ok, err := c.assignLiteral(a); ok || err != nil {
			return err
		}
	}
	if a, ok := e.(*AssignExpr); ok && a.Op == "=" {
		if id, ok := unwrapParens(a.Left).(*IdentExpr); ok {
			if id.sym != 0 {
				sid := symID(id.sym - 1)
				st := c.resolveStore(sid)
				if st.kind == storeLocal && !st.tdz && !st.isCon && st.index <= math.MaxUint8 {
					dst := uint8(st.index)
					if c.tryEmitLocalStore(dst, a.Right) || c.tryEmitLocalStoreImm(dst, a.Right) {
						return nil
					}
				}
			}
		}
	}
	if y, ok := e.(*YieldExpr); ok && !y.Delegate {
		if y.Arg != nil {
			if err := c.compileExpr(y.Arg); err != nil {
				return err
			}
		} else {
			c.emit(Op{Code: OpUndef})
		}
		return c.emitYield(OpYieldDrop)
	}
	if err := c.compileExpr(e); err != nil {
		return err
	}
	c.emit(Op{Code: OpPop})
	return nil
}

func (c *bytecodeCompiler) compileVarDecl(d *VarDecl) *CompileError {
	if d.Declare {
		return nil
	}
	// Initialize each declarator in order, preserving TDZ markers for lexical bindings.
	for _, decl := range d.Decls {
		if decl.Init != nil {
			if idPat, ok := decl.ID.(*IdentPattern); ok {
				if idPat.sym != 0 {
					sid := symID(idPat.sym - 1)
					st := c.resolveStore(sid)
					if st.kind == storeLocal && st.index <= math.MaxUint8 {
						dst := uint8(st.index)
						if c.tryEmitLocalStore(dst, decl.Init) || c.tryEmitLocalStoreImm(dst, decl.Init) {
							c.markInit(sid, st, true)
							continue
						}
					}
				}
			}
		}
		if d.Kind != VarKindVar && !d.hoisted {
			c.initPatternSlots(decl.ID)
		}
		if decl.Init != nil {
			if ok, err := c.bindLiteral(decl.ID, decl.Init, true); ok || err != nil {
				if err != nil {
					return err
				}
				continue
			}
			if err := c.compileNamed(decl.Init, patternName(decl.ID)); err != nil {
				return err
			}
			if err := c.bindPattern(decl.ID, true); err != nil {
				return err
			}
		} else if d.Kind != VarKindVar {
			c.emit(Op{Code: OpUndef})
			if err := c.bindPattern(decl.ID, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *bytecodeCompiler) initPatternSlots(pat Pattern) {
	switch p := pat.(type) {
	case *IdentPattern:
		if p.sym != 0 {
			c.initLexicalSlot(symID(p.sym - 1))
		}
	case *ArrayPattern:
		for _, el := range p.Elems {
			if el.Pattern != nil {
				c.initPatternSlots(el.Pattern)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			c.initPatternSlots(prop.Value)
		}
	}
}

// branchComparison maps a comparison followed by a conditional jump to the
// kind JumpUnless tests: JumpIfFalse takes any comparison as it is, and
// JumpIfTrue takes a strict equality negated.
func branchComparison(cmp, jump OpCode) (Arith, bool) {
	arith, ok := ComparisonOf(cmp)
	if !ok || jump == OpJumpIfFalse {
		return arith, ok
	}
	switch arith {
	case ArithStrictEq:
		return ArithStrictNe, true
	case ArithStrictNe:
		return ArithStrictEq, true
	}
	return 0, false
}

// jumpIfFalse compiles test where only its truthiness is read, as an if,
// a loop or a conditional tests it, and returns the jumps the caller
// patches to where control goes when test is falsy; control falls through
// when it is truthy. &&, || and ! become jumps instead of values, so each
// operand ends in its own conditional jump, where emit fuses a comparison
// into it, and no Keep jump, Pop or Not runs. Operands still evaluate once,
// left to right, as far as the short circuit reaches.
func (c *bytecodeCompiler) jumpIfFalse(test Expr) *CompileError {
	// Split a short circuit or a negation into jumps appended to c.jumpBuf.
	switch e := unwrapParens(test).(type) {
	case *LogicalExpr:
		switch e.Op {
		case "&&":
			if err := c.jumpIfFalse(e.Left); err != nil {
				return err
			}
			return c.jumpIfFalse(e.Right)
		case "||":
			leftBase := len(c.jumpBuf)
			if err := c.jumpIfTrue(e.Left); err != nil {
				c.jumpBuf = c.jumpBuf[:leftBase]
				return err
			}
			rightBase := len(c.jumpBuf)
			err := c.jumpIfFalse(e.Right)
			c.patchAll(c.jumpBuf[leftBase:rightBase])
			nRight := copy(c.jumpBuf[leftBase:], c.jumpBuf[rightBase:])
			c.jumpBuf = c.jumpBuf[:leftBase+nRight]
			return err
		}
	case *UnaryExpr:
		if e.Op == "!" {
			return c.jumpIfTrue(e.Arg)
		}
	}

	// Any other test is a value the jump pops.
	if err := c.compileExpr(test); err != nil {
		return err
	}
	c.jumpBuf = append(c.jumpBuf, c.emit(Op{Code: OpJumpIfFalse}))
	return nil
}

// jumpIfTrue is jumpIfFalse with the sense reversed: the appended jumps go
// where control goes when test is truthy, and control falls through when it
// is falsy.
func (c *bytecodeCompiler) jumpIfTrue(test Expr) *CompileError {
	// Split a short circuit or a negation into jumps appended to c.jumpBuf.
	switch e := unwrapParens(test).(type) {
	case *LogicalExpr:
		switch e.Op {
		case "||":
			if err := c.jumpIfTrue(e.Left); err != nil {
				return err
			}
			return c.jumpIfTrue(e.Right)
		case "&&":
			leftBase := len(c.jumpBuf)
			if err := c.jumpIfFalse(e.Left); err != nil {
				c.jumpBuf = c.jumpBuf[:leftBase]
				return err
			}
			rightBase := len(c.jumpBuf)
			err := c.jumpIfTrue(e.Right)
			c.patchAll(c.jumpBuf[leftBase:rightBase])
			nRight := copy(c.jumpBuf[leftBase:], c.jumpBuf[rightBase:])
			c.jumpBuf = c.jumpBuf[:leftBase+nRight]
			return err
		}
	case *UnaryExpr:
		if e.Op == "!" {
			return c.jumpIfFalse(e.Arg)
		}
	}

	// Any other test is a value the jump pops.
	if err := c.compileExpr(test); err != nil {
		return err
	}
	c.jumpBuf = append(c.jumpBuf, c.emit(Op{Code: OpJumpIfTrue}))
	return nil
}

// patchJumpsFrom patches all pending jumps in c.jumpBuf[base:] to the current
// offset and pops them off the scratch stack.
func (c *bytecodeCompiler) patchJumpsFrom(base int) {
	c.patchAll(c.jumpBuf[base:])
	c.jumpBuf = c.jumpBuf[:base]
}

// patchAll points each jump in jumps at the current offset.
func (c *bytecodeCompiler) patchAll(jumps []int) {
	for _, at := range jumps {
		c.patch(at)
	}
}

func (c *bytecodeCompiler) compileIf(s *IfStmt) *CompileError {
	// Emit conditional branch around consequent and optional alternate.
	jmpBase := len(c.jumpBuf)
	if err := c.jumpIfFalse(s.Test); err != nil {
		c.jumpBuf = c.jumpBuf[:jmpBase]
		return err
	}
	if err := c.compileStmt(s.Cons); err != nil {
		c.jumpBuf = c.jumpBuf[:jmpBase]
		return err
	}
	if s.Alt != nil {
		jmpEnd := c.emit(Op{Code: OpJump})
		c.patchJumpsFrom(jmpBase)
		if err := c.compileStmt(s.Alt); err != nil {
			return err
		}
		c.patch(jmpEnd)
	} else {
		c.patchJumpsFrom(jmpBase)
	}
	return nil
}

func (c *bytecodeCompiler) takePendingLabels() []string {
	f := c.cur()
	lbls := f.pendingLbls
	f.pendingLbls = nil
	return lbls
}

func (c *bytecodeCompiler) compileWhile(w *WhileStmt) *CompileError {
	// Emit while-loop test, body, and jump back with break/continue control entry.
	lbls := c.takePendingLabels()
	f := c.cur()
	f.controls = append(f.controls, controlEntry{kind: ctrlLoop, labels: lbls})

	// Compile the loop test, body and back-edge jump.
	loopTop := c.here()
	exitBase := len(c.jumpBuf)
	if err := c.jumpIfFalse(w.Test); err != nil {
		c.jumpBuf = c.jumpBuf[:exitBase]
		return err
	}
	if err := c.compileStmt(w.Body); err != nil {
		c.jumpBuf = c.jumpBuf[:exitBase]
		return err
	}
	c.emit(Op{Code: OpJump, A: loopTop})
	c.patchJumpsFrom(exitBase)

	// Pop the loop control entry and patch continues to the loop top and breaks to the end.
	ctrl := f.controls[len(f.controls)-1]
	f.controls = f.controls[:len(f.controls)-1]
	for _, cont := range ctrl.continues {
		c.patchTo(cont, loopTop)
	}
	endPos := c.here()
	for _, brk := range ctrl.breaks {
		c.patchTo(brk, endPos)
	}
	return nil
}

func (c *bytecodeCompiler) compileDoWhile(w *DoWhileStmt) *CompileError {
	// Emit do-while body followed by test and conditional back-edge.
	lbls := c.takePendingLabels()
	f := c.cur()
	f.controls = append(f.controls, controlEntry{kind: ctrlLoop, labels: lbls})

	// Compile the body, then the test that jumps back while it is true.
	bodyTop := c.here()
	if err := c.compileStmt(w.Body); err != nil {
		return err
	}
	contPos := c.here()
	backBase := len(c.jumpBuf)
	if err := c.jumpIfTrue(w.Test); err != nil {
		c.jumpBuf = c.jumpBuf[:backBase]
		return err
	}
	for _, at := range c.jumpBuf[backBase:] {
		c.patchTo(at, bodyTop)
	}
	c.jumpBuf = c.jumpBuf[:backBase]

	// Pop the loop control entry and patch continues to the test and breaks to the end.
	ctrl := f.controls[len(f.controls)-1]
	f.controls = f.controls[:len(f.controls)-1]
	for _, cont := range ctrl.continues {
		c.patchTo(cont, contPos)
	}
	endPos := c.here()
	for _, brk := range ctrl.breaks {
		c.patchTo(brk, endPos)
	}
	return nil
}

// fusedForLoop describes a classic for-loop that runs as OpForLoopLt/Le.
// The bound is either the plain local boundSym or, when boundLit is
// set, a numeric literal the loop stores once into a hidden local.
type fusedForLoop struct {
	idxSym   symID
	boundSym symID
	boundLit *NumLit
	op       OpCode
}

// tryFuseNumericForLoop checks whether a classic for-loop can safely fuse into OpForLoopLt/Le.
func (c *bytecodeCompiler) tryFuseNumericForLoop(s *ForStmt) (fusedForLoop, bool) {
	// Require a simple numeric init (let/var i = <num> or i = <num>) without side-effecting mutations of i.
	if s.Test == nil || s.Update == nil {
		return fusedForLoop{}, false
	}

	// Find the induction variable declared in the init clause.
	var initSym symID
	hasInit := false
	if s.InitDecl != nil {
		if s.InitDecl.Kind == VarKindConst || len(s.InitDecl.Decls) != 1 {
			return fusedForLoop{}, false
		}
		d := s.InitDecl.Decls[0]
		ip, isIdent := d.ID.(*IdentPattern)
		if !isIdent || d.Init == nil {
			return fusedForLoop{}, false
		}
		if _, isNum := unwrapParens(d.Init).(*NumLit); !isNum {
			return fusedForLoop{}, false
		}
		sid, found := nodeSymID(ip)
		if !found {
			return fusedForLoop{}, false
		}
		initSym = sid
		hasInit = true
	} else if s.InitExpr != nil {
		as, isAssign := unwrapParens(s.InitExpr).(*AssignExpr)
		if !isAssign || as.Op != "=" {
			return fusedForLoop{}, false
		}
		id, isIdent := unwrapParens(as.Left).(*IdentExpr)
		if !isIdent {
			return fusedForLoop{}, false
		}
		if _, isNum := unwrapParens(as.Right).(*NumLit); !isNum {
			return fusedForLoop{}, false
		}
		sid, found := symID(id.sym-1), id.sym != 0
		if !found {
			return fusedForLoop{}, false
		}
		initSym = sid
		hasInit = true
	}
	if !hasInit {
		return fusedForLoop{}, false
	}

	// Reject an induction variable that closures capture or that is const.
	sym := &c.sem.symbols[initSym]
	if sym.captured || sym.kind == VarKindConst {
		return fusedForLoop{}, false
	}

	// Require test of the form: i < bound or i <= bound, where bound is a
	// plain local or a numeric literal.
	bin, isBin := unwrapParens(s.Test).(*BinaryExpr)
	if !isBin || (bin.Op != "<" && bin.Op != "<=") {
		return fusedForLoop{}, false
	}
	leftID, isLeftID := unwrapParens(bin.Left).(*IdentExpr)
	if !isLeftID {
		return fusedForLoop{}, false
	}
	if leftID.sym != uint32(initSym)+1 {
		return fusedForLoop{}, false
	}
	loop := fusedForLoop{idxSym: initSym, op: OpForLoopLt}
	if bin.Op == "<=" {
		loop.op = OpForLoopLe
	}
	switch r := unwrapParens(bin.Right).(type) {
	case *NumLit:
		loop.boundLit = r
	case *IdentExpr:
		rSid, _, plain := c.plainLocalExpr(r)
		if !plain || rSid == initSym {
			return fusedForLoop{}, false
		}
		loop.boundSym = rSid
	default:
		return fusedForLoop{}, false
	}

	// Require update of the form: i++, ++i, i += 1, or i = i + 1.
	if !c.isSimpleAddOneUpdate(s.Update, initSym) {
		return fusedForLoop{}, false
	}

	// Verify the loop body never mutates or redeclares the induction variable.
	if c.stmtMutatesSym(s.Body, initSym) {
		return fusedForLoop{}, false
	}

	return loop, true
}

func (c *bytecodeCompiler) isSimpleAddOneUpdate(upd Expr, target symID) bool {
	// Recognize i++, ++i, i += 1, or i = i + 1.
	switch u := unwrapParens(upd).(type) {
	case *UpdateExpr:
		if u.Op != "++" {
			return false
		}
		if id, ok := unwrapParens(u.Arg).(*IdentExpr); ok {
			return id.sym == uint32(target)+1
		}
	case *AssignExpr:
		id, ok := unwrapParens(u.Left).(*IdentExpr)
		if !ok || id.sym != uint32(target)+1 {
			return false
		}
		if u.Op == "+=" {
			if n, ok := unwrapParens(u.Right).(*NumLit); ok && n.Val == 1 {
				return true
			}
		}
		if u.Op == "=" {
			if b, ok := unwrapParens(u.Right).(*BinaryExpr); ok && b.Op == "+" {
				if lid, ok := unwrapParens(b.Left).(*IdentExpr); ok && lid.sym == uint32(target)+1 {
					if n, ok := unwrapParens(b.Right).(*NumLit); ok && n.Val == 1 {
						return true
					}
				}
			}
		}
	}
	return false
}

func (c *bytecodeCompiler) stmtMutatesSym(st Stmt, target symID) bool {
	c.cancel.step()
	// Conservatively check whether st assigns to, updates, or re-initializes target.
	if st == nil {
		return false
	}
	switch s := st.(type) {
	case *BlockStmt:
		for _, child := range s.Body {
			if c.stmtMutatesSym(child, target) {
				return true
			}
		}
	case *ExprStmt:
		return c.exprMutatesSym(s.Expr, target)
	case *VarDecl:
		for _, d := range s.Decls {
			if c.patternHasSym(d.ID, target) {
				return true
			}
			if d.Init != nil && c.exprMutatesSym(d.Init, target) {
				return true
			}
		}
	case *IfStmt:
		return c.exprMutatesSym(s.Test, target) || c.stmtMutatesSym(s.Cons, target) || c.stmtMutatesSym(s.Alt, target)
	case *WhileStmt:
		return c.exprMutatesSym(s.Test, target) || c.stmtMutatesSym(s.Body, target)
	case *WithStmt:
		return c.exprMutatesSym(s.Object, target) || c.stmtMutatesSym(s.Body, target)
	case *DoWhileStmt:
		return c.stmtMutatesSym(s.Body, target) || c.exprMutatesSym(s.Test, target)
	case *ForStmt:
		if s.InitDecl != nil && c.stmtMutatesSym(s.InitDecl, target) {
			return true
		}
		return c.exprMutatesSym(s.InitExpr, target) || c.exprMutatesSym(s.Test, target) ||
			c.exprMutatesSym(s.Update, target) || c.stmtMutatesSym(s.Body, target)
	case *ForInOfStmt:
		if s.LeftDecl != nil && c.stmtMutatesSym(s.LeftDecl, target) {
			return true
		}
		return c.exprMutatesSym(s.LeftExpr, target) || c.exprMutatesSym(s.Right, target) || c.stmtMutatesSym(s.Body, target)
	case *ReturnStmt:
		return c.exprMutatesSym(s.Arg, target)
	case *ThrowStmt:
		return c.exprMutatesSym(s.Arg, target)
	case *LabeledStmt:
		return c.stmtMutatesSym(s.Body, target)
	case *SwitchStmt:
		if c.exprMutatesSym(s.Disc, target) {
			return true
		}
		for _, cs := range s.Cases {
			if c.exprMutatesSym(cs.Test, target) {
				return true
			}
			for _, sub := range cs.Cons {
				if c.stmtMutatesSym(sub, target) {
					return true
				}
			}
		}
	case *TryStmt:
		if c.stmtMutatesSym(s.Block, target) {
			return true
		}
		if s.Handler != nil && c.stmtMutatesSym(s.Handler.Body, target) {
			return true
		}
		// A nil *BlockStmt would arrive as a non-nil Stmt, so test it here.
		return s.Final != nil && c.stmtMutatesSym(s.Final, target)
	}
	return false
}

func (c *bytecodeCompiler) patternHasSym(pat Pattern, target symID) bool {
	switch p := pat.(type) {
	case *IdentPattern:
		return p.sym == uint32(target)+1
	case *ArrayPattern:
		for _, el := range p.Elems {
			if c.patternHasSym(el.Pattern, target) {
				return true
			}
		}
	case *ObjectPattern:
		for _, prop := range p.Props {
			if c.patternHasSym(prop.Value, target) {
				return true
			}
		}
	}
	return false
}

func (c *bytecodeCompiler) exprMutatesSym(expr Expr, target symID) bool {
	c.cancel.step()
	if expr == nil {
		return false
	}
	switch e := expr.(type) {
	case *ParenExpr:
		return c.exprMutatesSym(e.Expr, target)
	case *AssignExpr:
		if c.targetHasSym(e.Left, target) {
			return true
		}
		return c.exprMutatesSym(e.Left, target) || c.exprMutatesSym(e.Right, target)
	case *UpdateExpr:
		if c.targetHasSym(e.Arg, target) {
			return true
		}
		return c.exprMutatesSym(e.Arg, target)
	case *BinaryExpr:
		return c.exprMutatesSym(e.Left, target) || c.exprMutatesSym(e.Right, target)
	case *LogicalExpr:
		return c.exprMutatesSym(e.Left, target) || c.exprMutatesSym(e.Right, target)
	case *CondExpr:
		return c.exprMutatesSym(e.Test, target) || c.exprMutatesSym(e.Cons, target) || c.exprMutatesSym(e.Alt, target)
	case *UnaryExpr:
		return c.exprMutatesSym(e.Arg, target)
	case *SeqExpr:
		for _, sub := range e.Exprs {
			if c.exprMutatesSym(sub, target) {
				return true
			}
		}
	case *ImportCallExpr:
		return c.exprMutatesSym(e.Source, target) || c.exprMutatesSym(e.Options, target)
	case *CallExpr:
		if c.exprMutatesSym(e.Callee, target) {
			return true
		}
		for _, a := range e.Args {
			if c.exprMutatesSym(a, target) {
				return true
			}
		}
	case *MemberExpr:
		return c.exprMutatesSym(e.Object, target) || (e.Computed && c.exprMutatesSym(e.Property, target))
	case *ArrayExpr:
		for _, el := range e.Elems {
			if c.exprMutatesSym(el, target) {
				return true
			}
		}
	case *ObjectExpr:
		for _, prop := range e.Props {
			if c.exprMutatesSym(prop.Value, target) {
				return true
			}
		}
	}
	return false
}

func (c *bytecodeCompiler) targetHasSym(expr Expr, target symID) bool {
	switch t := unwrapParens(expr).(type) {
	case *IdentExpr:
		return t.sym == uint32(target)+1
	case *ArrayExpr:
		for _, el := range t.Elems {
			if c.targetHasSym(el, target) {
				return true
			}
		}
	case *ObjectExpr:
		for _, prop := range t.Props {
			if c.targetHasSym(prop.Value, target) {
				return true
			}
		}
	case *SpreadExpr:
		return c.targetHasSym(t.Arg, target)
	case *AssignExpr:
		return c.targetHasSym(t.Left, target)
	}
	return false
}

func (c *bytecodeCompiler) compileFor(s *ForStmt) *CompileError {
	// Emit init, then either fused ForLoopLt/Le or standard test/body/update loop.
	lbls := c.takePendingLabels()
	if s.InitDecl != nil {
		if err := c.compileVarDecl(s.InitDecl); err != nil {
			return err
		}
	} else if s.InitExpr != nil {
		if err := c.compileExpr(s.InitExpr); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
	}

	// Register the loop's control entry.
	f := c.cur()
	f.controls = append(f.controls, controlEntry{kind: ctrlLoop, labels: lbls})

	// Emit the fused numeric loop when the loop shape allows it.
	if loop, ok := c.tryFuseNumericForLoop(s); ok {
		loopOp := loop.op
		iStore := c.resolveStore(loop.idxSym)
		var bound uint32
		if loop.boundLit != nil {
			// Store the literal bound once in a hidden local; no code writes it.
			bound = c.newLocal()
			if err := c.compileExpr(loop.boundLit); err != nil {
				return err
			}
			c.emit(Op{Code: OpSetLocal, A: bound})
		} else {
			bound = c.resolveStore(loop.boundSym).index
		}
		// Initial guard check before entering fused body.
		c.emit(Op{Code: OpGetLocal, A: iStore.index})
		c.emit(Op{Code: OpGetLocal, A: bound})
		if loopOp == OpForLoopLt {
			c.emit(Op{Code: OpLt})
		} else {
			c.emit(Op{Code: OpLe})
		}
		exitJmp := c.emit(Op{Code: OpJumpIfFalse})
		bodyTop := c.here()
		if err := c.compileStmt(s.Body); err != nil {
			return err
		}
		contPos := c.here()
		c.emit(Op{Code: loopOp, A: iStore.index, B: bound, C: bodyTop})
		c.patch(exitJmp)

		ctrl := f.controls[len(f.controls)-1]
		f.controls = f.controls[:len(f.controls)-1]
		for _, cont := range ctrl.continues {
			c.patchTo(cont, contPos)
		}
		endPos := c.here()
		for _, brk := range ctrl.breaks {
			c.patchTo(brk, endPos)
		}
		return nil
	}

	// Give the first iteration its own copy of the captured let bindings.
	perIter := c.perIterationCells(s.InitDecl)
	c.copyCells(perIter)

	// Compile the test and body of the general loop.
	loopTop := c.here()
	exitBase := len(c.jumpBuf)
	if s.Test != nil {
		if err := c.jumpIfFalse(s.Test); err != nil {
			c.jumpBuf = c.jumpBuf[:exitBase]
			return err
		}
	}
	if err := c.compileStmt(s.Body); err != nil {
		c.jumpBuf = c.jumpBuf[:exitBase]
		return err
	}

	// Copy the bindings for the next iteration, then run the update.
	contPos := c.here()
	c.copyCells(perIter)
	if s.Update != nil {
		if err := c.compileExprStmt(s.Update); err != nil {
			c.jumpBuf = c.jumpBuf[:exitBase]
			return err
		}
	}
	c.emit(Op{Code: OpJump, A: loopTop})
	c.patchJumpsFrom(exitBase)

	// Pop the control entry and patch continues to the update and breaks to the end.
	ctrl := f.controls[len(f.controls)-1]
	f.controls = f.controls[:len(f.controls)-1]
	for _, cont := range ctrl.continues {
		c.patchTo(cont, contPos)
	}
	endPos := c.here()
	for _, brk := range ctrl.breaks {
		c.patchTo(brk, endPos)
	}
	return nil
}

// perIterationCells returns the cell slots of the captured let bindings a
// for loop's head declares, which each iteration copies.
func (c *bytecodeCompiler) perIterationCells(d *VarDecl) []uint32 {
	// Only a let head has bindings an iteration can change.
	if d == nil || d.Kind != VarKindLet {
		return nil
	}

	// Collect the cells of the identifiers in each declarator's pattern.
	var slots []uint32
	var walk func(Pattern)
	walk = func(pat Pattern) {
		switch p := pat.(type) {
		case *IdentPattern:
			if p.sym != 0 {
				sid := symID(p.sym - 1)
				if st := c.resolveStore(sid); st.kind == storeCell {
					slots = append(slots, st.index)
				}
			}
		case *ArrayPattern:
			for _, el := range p.Elems {
				walk(el.Pattern)
			}
		case *ObjectPattern:
			for _, prop := range p.Props {
				walk(prop.Value)
			}
		}
	}
	for _, decl := range d.Decls {
		walk(decl.ID)
	}
	return slots
}

// copyCells replaces each cell in slots with a new cell holding its value,
// leaving closures made earlier with the old one.
func (c *bytecodeCompiler) copyCells(slots []uint32) {
	for _, slot := range slots {
		c.emit(Op{Code: OpGetCell, A: slot})
		c.emit(Op{Code: OpNewCell})
		c.emit(Op{Code: OpSetLocal, A: slot})
	}
}

func (c *bytecodeCompiler) compileForInOf(s *ForInOfStmt) *CompileError {
	// Open the loop's iterator record. A for-of or for-await loop guards its
	// body with a finally handler that closes the iterator when the binding
	// or body throws, as psychoscript's for_of does; a for-in key list needs
	// no closing.
	// A loop over x.entries(a) that unpacks plain names guards the call
	// with OpJumpIfEntries, which opens the record past the call and the
	// OpGetIter when the call is Object.entries over a data object.
	lbls := c.takePendingLabels()
	entries := -1
	if call := c.entriesLoopCall(s); call != nil {
		at, err := c.compileEntriesCall(call)
		if err != nil {
			return err
		}
		entries = at
	} else if err := c.compileExpr(s.Right); err != nil {
		return err
	}
	if s.IsAwait {
		return c.compileForAwait(s, lbls)
	}

	// for...in opens at its right side, where a promise fails; for...of at
	// the statement, as in psychoscript.
	slot := c.newIterSlot()
	guard := -1
	right := unwrapParens(s.Right).Span().Start
	switch {
	case !s.IsOf:
		c.emitAt(right, Op{Code: OpForIn, A: slot})
	default:
		c.emit(Op{Code: OpGetIter, A: slot, Flags: IterForOf})
	}
	if entries >= 0 {
		c.cur().code[entries].B = slot
		c.patch(entries)
	}
	if s.IsOf {
		guard = c.emit(Op{Code: OpPushFinally})
	}

	// Register the loop control entry with its iterator slot.
	f := c.cur()
	f.controls = append(f.controls, controlEntry{
		kind:     ctrlLoop,
		labels:   lbls,
		iterSlot: slot,
		hasIter:  s.IsOf,
	})

	// Step the iterator, leaving the loop when it is done, then bind the
	// value and run the body. The loop tests at the bottom: the back edge
	// is a second IterNext that steps and jumps back to the body with the
	// value, so an iteration takes one dispatch for the step, not a jump
	// and a step.
	exit := c.emit(Op{Code: OpIterNext, A: slot})
	body := c.here()
	if err := c.compileForBody(s); err != nil {
		return err
	}

	// The back edge keeps the first step's source offset, so a throwing
	// next() reports the same position on every iteration.
	next := c.here()
	c.emitAt(f.pos[exit], Op{Code: OpIterNext, A: slot, B: body, Flags: IterNextLoop})
	c.patchExit(exit)

	// Pop the control entry and point continues at the back edge.
	ctrl := f.controls[len(f.controls)-1]
	f.controls = f.controls[:len(f.controls)-1]
	for _, cont := range ctrl.continues {
		c.patchTo(cont, next)
	}

	// Drop the guard on the way out; the guard closes the iterator quietly
	// and rethrows.
	if guard >= 0 {
		c.emit(Op{Code: OpPopTry})
		end := c.emit(Op{Code: OpJump})
		c.patch(guard)
		c.emitCloseRethrow(slot)
		c.patch(end)
	}

	// Breaks land past the guard, which they popped before closing.
	endPos := c.here()
	for _, brk := range ctrl.breaks {
		c.patchTo(brk, endPos)
	}
	return nil
}

// compileForBody binds the value on the stack to the loop's left side and
// compiles its body.
func (c *bytecodeCompiler) compileForBody(s *ForInOfStmt) *CompileError {
	// Bind the value to the declaration or the assignment target.
	// A lexical head unpacked from a plain array sets its slots up after
	// the unpack, keeping OpUnpackArray first (bindUnpacked).
	if s.LeftDecl != nil && len(s.LeftDecl.Decls) > 0 {
		id := s.LeftDecl.Decls[0].ID
		if ap, ok := id.(*ArrayPattern); ok && s.LeftDecl.Kind != VarKindVar && c.unpackable(ap) {
			if err := c.bindUnpacked(ap, true, true); err != nil {
				return err
			}
			return c.compileStmt(s.Body)
		}
		if s.LeftDecl.Kind != VarKindVar {
			c.initHeadSlots(id)
		}
		if err := c.bindPattern(id, true); err != nil {
			return err
		}
	} else if s.LeftExpr != nil {
		if err := c.assignPatternTarget(s.LeftExpr); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
	}
	return c.compileStmt(s.Body)
}

// compileForAwait compiles a for await loop over the iterable on the stack,
// as psychoscript's for_await does. Each step awaits next() outside the
// body's handler, so a failed step does not close the iterator, while a
// throw from the binding or body closes it, awaiting return(), and rethrows.
// The handler guards one iteration: a continue pops it before stepping.
func (c *bytecodeCompiler) compileForAwait(s *ForInOfStmt, lbls []string) *CompileError {
	// Open the record and register the loop.
	slot := c.newIterSlot()
	c.emit(Op{Code: OpGetAsyncIter, A: slot, Flags: IterForAwait})
	f := c.cur()
	f.controls = append(f.controls, controlEntry{
		kind:      ctrlLoop,
		labels:    lbls,
		iterSlot:  slot,
		hasIter:   true,
		iterAsync: true,
	})

	// Await the next result, leaving with its value once done.
	loopTop := c.here()
	c.emit(Op{Code: OpUndef})
	c.emit(Op{Code: OpDelegateCall, A: slot, Flags: DelegateAsync | DelegateNoArg | ReqNext})
	c.emit(Op{Code: OpAwait})
	exit := c.emit(Op{Code: OpDelegateResult, B: uint32(ReqNext)})

	// Guard the binding and body, then pop the guard and step again.
	guard := c.emit(Op{Code: OpPushFinally})
	if err := c.compileForBody(s); err != nil {
		return err
	}
	cont := c.here()
	c.emit(Op{Code: OpPopTry})
	c.emit(Op{Code: OpJump, A: loopTop})
	ctrl := f.controls[len(f.controls)-1]
	f.controls = f.controls[:len(f.controls)-1]
	for _, at := range ctrl.continues {
		c.patchTo(at, cont)
	}

	// The handler closes the iterator, ignoring a failed close, and
	// rethrows.
	c.patch(guard)
	exc := c.newLocal()
	c.emit(Op{Code: OpSetLocal, A: exc})

	// Await the close under a catch; a missing return skips it.
	swallow := c.emit(Op{Code: OpPushCatch})
	skip := c.emit(Op{Code: OpAsyncClose, A: slot})
	c.emit(Op{Code: OpAwait})
	c.emit(Op{Code: OpPop})
	c.patchMissing(skip)
	c.emit(Op{Code: OpPopTry})
	rethrow := c.emit(Op{Code: OpJump})

	// A failed close is dropped before the original exception rethrows.
	c.patch(swallow)
	c.emit(Op{Code: OpPop})
	c.patch(rethrow)
	c.emit(Op{Code: OpGetLocal, A: exc})
	c.emit(Op{Code: OpThrow})

	// The done result's value is dropped; breaks land past it.
	c.patch(exit)
	c.emit(Op{Code: OpPop})
	end := c.here()
	for _, at := range ctrl.breaks {
		c.patchTo(at, end)
	}
	return nil
}

// newIterSlot allocates an iterator record: two adjacent locals holding the
// iterator and the next method the VM calls to step it.
func (c *bytecodeCompiler) newIterSlot() uint32 {
	slot := c.newLocal()
	c.newLocal()
	return slot
}

// patchExit points the exit of OpIterNext at to the current offset.
func (c *bytecodeCompiler) patchExit(at int) {
	c.cur().code[at].B = c.here()
}

// emitCloseRethrow emits a finally handler's body for an iterator record:
// it closes the iterator in slot quietly and rethrows the exception the
// handler received.
func (c *bytecodeCompiler) emitCloseRethrow(slot uint32) {
	// Save the exception, close quietly and rethrow it.
	exc := c.newLocal()
	c.emit(Op{Code: OpSetLocal, A: exc})
	c.emit(Op{Code: OpIterCloseQuiet, A: slot})
	c.emit(Op{Code: OpGetLocal, A: exc})
	c.emit(Op{Code: OpThrow})
}

// openPatternIter opens the iterator record of an array pattern over the
// value on the stack, guarded by a finally handler and a ctrlIter control so
// an abrupt exit closes it, and returns its slot and the guard.
func (c *bytecodeCompiler) openPatternIter() (uint32, int) {
	// Open the record, push the guard and track it for abrupt exits.
	slot := c.newIterSlot()
	c.emit(Op{Code: OpGetIter, A: slot, Flags: IterDestructure})
	guard := c.emit(Op{Code: OpPushFinally})
	f := c.cur()
	f.controls = append(f.controls, controlEntry{kind: ctrlIter, iterSlot: slot, hasIter: true})
	return slot, guard
}

// closePatternIter ends an array pattern opened by openPatternIter: the
// iterator closes, unless done, and the guard closes it quietly and
// rethrows, as psychoscript's close_iter_guard does.
func (c *bytecodeCompiler) closePatternIter(slot uint32, guard int) {
	// Drop the control, close on the normal path and emit the guard.
	f := c.cur()
	f.controls = f.controls[:len(f.controls)-1]
	c.emit(Op{Code: OpPopTry})
	c.emit(Op{Code: OpIterClose, A: slot})
	end := c.emit(Op{Code: OpJump})
	c.patch(guard)
	c.emitCloseRethrow(slot)
	c.patch(end)
}

func (c *bytecodeCompiler) compileReturn(s *ReturnStmt) *CompileError {
	// Evaluate return value, unwind enclosing finally/iterator blocks, and emit OpReturn.
	if s.Arg != nil {
		if err := c.compileExpr(s.Arg); err != nil {
			return err
		}
		f := c.cur()
		c.emitAwaitIf(f.isAsync && f.isGenerator)
	} else {
		c.emit(Op{Code: OpUndef})
	}
	return c.emitReturn()
}

// emitReturn returns the value on the stack, closing the enclosing iterators
// and running the enclosing finally blocks first.
func (c *bytecodeCompiler) emitReturn() *CompileError {
	f := c.cur()
	if err := c.unwindControls(len(f.controls)-1, 0); err != nil {
		return err
	}
	if f.isCtor && f.isDerived {
		c.emit(Op{Code: OpCtorReturn})
	} else {
		c.emit(Op{Code: OpReturn})
	}
	return nil
}

// emitYield emits yield op, OpYield or OpYieldDrop, as psychoscript's
// yield_expr does: next() resumes at the op's target A, and a return(v)
// request resumes at the return path that follows it with v on the stack.
func (c *bytecodeCompiler) emitYield(code OpCode) *CompileError {
	// Suspend, then lay out the return path a return request resumes at;
	// an async generator awaits the yielded and the returned value.
	isAsync := c.cur().isAsync
	c.emitAwaitIf(isAsync)
	at := c.emit(Op{Code: code})
	c.emitAwaitIf(isAsync)
	if err := c.emitReturn(); err != nil {
		return err
	}

	// Point next() past the return path.
	c.patch(at)
	return nil
}

func (c *bytecodeCompiler) unwindControls(from, to int) *CompileError {
	// Close active iterators and run enclosing finally blocks before leaving control scopes.
	f := c.cur()
	for i := from; i >= to; i-- {
		ctrl := f.controls[i]
		if ctrl.hasIter {
			// Pop the iterator's guard, then close it; an async close
			// awaits its result.
			c.emit(Op{Code: OpPopTry})
			c.emitCloseIter(ctrl.iterSlot, ctrl.iterAsync)
		}
		if ctrl.kind == ctrlTry {
			c.emit(Op{Code: OpPopTry})
		}
		if ctrl.kind == ctrlTryFinally && ctrl.finBlock != nil {
			c.emit(Op{Code: OpPopTry})
			if err := c.compileOuterFinally(i, ctrl.finBlock); err != nil {
				return err
			}
		}
	}
	return nil
}

// compileOuterFinally inlines the finally block of control entry i, which
// runs outside its try: a return, break or continue inside it sees only the
// entries enclosing the try. The block compiles against a copy of those
// entries, whose recorded jumps are copied back.
func (c *bytecodeCompiler) compileOuterFinally(i int, fin *BlockStmt) *CompileError {
	// Compile against a copy of the outer entries and keep their new jumps.
	f := c.cur()
	saved := f.controls
	f.controls = append([]controlEntry(nil), saved[:i]...)
	err := c.compileBlock(fin)
	copy(saved, f.controls[:i])
	f.controls = saved
	return err
}

// outerLabel reports whether a function enclosing the current one has label
// on a control entry it is still compiling.
func (c *bytecodeCompiler) outerLabel(label string) bool {
	for _, f := range c.fns[:len(c.fns)-1] {
		for _, ctrl := range f.controls {
			if slices.Contains(ctrl.labels, label) {
				return true
			}
		}
	}
	return false
}

// labelAt returns the offset of label in the break or continue statement
// starting at at: the first occurrence after the keyword. A comment between
// the keyword and the label that contains the label text misplaces it.
func (c *bytecodeCompiler) labelAt(label string, at uint32) uint32 {
	// Skip the keyword, keeping at when the statement is out of range.
	if int(at) > len(c.source) {
		return at
	}
	rest := c.source[at:]
	kw := len("continue")
	if strings.HasPrefix(rest, "break") {
		kw = len("break")
	}
	if kw > len(rest) {
		return at
	}
	i := strings.Index(rest[kw:], label)
	if i < 0 {
		return at
	}
	return at + uint32(kw+i)
}

func (c *bytecodeCompiler) compileJumpOut(isBreak bool, label string, at uint32) *CompileError {
	// Resolve target loop/switch/label control entry, unwind intermediate frames, and emit jump.
	f := c.cur()
	target := -1
	for i := len(f.controls) - 1; i >= 0; i-- {
		ctrl := f.controls[i]
		if label != "" {
			matched := false
			for _, l := range ctrl.labels {
				if l == label {
					matched = true
					break
				}
			}
			if matched {
				if !isBreak && ctrl.kind != ctrlLoop {
					return parseErrorAt("Unsyntactic continue", at)
				}
				target = i
				break
			}
		} else {
			if isBreak && (ctrl.kind == ctrlLoop || ctrl.kind == ctrlSwitch) {
				target = i
				break
			}
			if !isBreak && ctrl.kind == ctrlLoop {
				target = i
				break
			}
		}
	}

	// Report a jump with no matching target. A label that an enclosing
	// function declares fails at the label as oxc does, since a jump
	// cannot leave its function.
	if target < 0 {
		if label != "" && c.outerLabel(label) {
			return parseErrorAt("Jump target cannot cross function boundary.", c.labelAt(label, at))
		}
		if isBreak {
			return parseErrorAt("Unsyntactic break", at)
		}
		return parseErrorAt("Unsyntactic continue", at)
	}

	// Unwind the intervening control entries and emit the jump, recording it for patching.
	unwindTo := target
	if !isBreak {
		unwindTo = target + 1
	}
	if err := c.unwindControls(len(f.controls)-1, unwindTo); err != nil {
		return err
	}
	jmp := c.emit(Op{Code: OpJump})
	if isBreak {
		f.controls[target].breaks = append(f.controls[target].breaks, jmp)
	} else {
		f.controls[target].continues = append(f.controls[target].continues, jmp)
	}
	return nil
}

func (c *bytecodeCompiler) compileLabeled(s *LabeledStmt) *CompileError {
	// Attach label to a loop/switch or wrap a non-loop statement in a label control entry.
	f := c.cur()
	switch s.Body.(type) {
	case *WhileStmt, *DoWhileStmt, *ForStmt, *ForInOfStmt, *SwitchStmt, *LabeledStmt:
		f.pendingLbls = append(f.pendingLbls, s.Label)
		return c.compileStmt(s.Body)
	default:
		lbls := append(c.takePendingLabels(), s.Label)
		f.controls = append(f.controls, controlEntry{kind: ctrlLabel, labels: lbls})
		if err := c.compileStmt(s.Body); err != nil {
			return err
		}
		ctrl := f.controls[len(f.controls)-1]
		f.controls = f.controls[:len(f.controls)-1]
		endPos := c.here()
		for _, brk := range ctrl.breaks {
			c.patchTo(brk, endPos)
		}
		return nil
	}
}

func (c *bytecodeCompiler) compileSwitch(s *SwitchStmt) *CompileError {
	// Emit discriminant evaluation, strict equality dispatch table, and case bodies.
	lbls := c.takePendingLabels()
	if err := c.compileExpr(s.Disc); err != nil {
		return err
	}
	discSlot := c.newLocal()
	c.emit(Op{Code: OpSetLocal, A: discSlot})
	for _, cs := range s.Cases {
		c.initHoistedLexicals(cs.Cons)
	}
	for _, cs := range s.Cases {
		for _, st := range cs.Cons {
			if fd, ok := st.(*FuncDecl); ok && !fd.Declare {
				if err := c.compileFuncDecl(fd); err != nil {
					return err
				}
			}
		}
	}

	// Register the switch control entry.
	f := c.cur()
	f.controls = append(f.controls, controlEntry{kind: ctrlSwitch, labels: lbls})

	// Emit the case tests, each jumping to its case body when it matches.
	caseJmps := make([]int, len(s.Cases))
	defaultIdx := -1
	for i, cs := range s.Cases {
		if cs.Test == nil {
			defaultIdx = i
			caseJmps[i] = -1
			continue
		}
		c.emit(Op{Code: OpGetLocal, A: discSlot})
		if err := c.compileExpr(cs.Test); err != nil {
			return err
		}
		c.emit(Op{Code: OpStrictEq})
		caseJmps[i] = c.emit(Op{Code: OpJumpIfTrue})
	}
	defaultJmp := c.emit(Op{Code: OpJump})

	// Emit the case bodies in source order and patch the case jumps.
	for i, cs := range s.Cases {
		if caseJmps[i] >= 0 {
			c.patch(caseJmps[i])
		}
		if i == defaultIdx {
			c.patch(defaultJmp)
		}
		for _, sub := range cs.Cons {
			if err := c.compileStmt(sub); err != nil {
				return err
			}
		}
	}
	if defaultIdx < 0 {
		c.patch(defaultJmp)
	}

	// Pop the control entry and patch breaks to the end.
	ctrl := f.controls[len(f.controls)-1]
	f.controls = f.controls[:len(f.controls)-1]
	endPos := c.here()
	for _, brk := range ctrl.breaks {
		c.patchTo(brk, endPos)
	}
	return nil
}

func (c *bytecodeCompiler) compileTry(t *TryStmt) *CompileError {
	// Emit PushFinally/PushCatch guards, try block, catch handler, and finally block.
	f := c.cur()
	pushFin := -1
	if t.Final != nil {
		pushFin = c.emit(Op{Code: OpPushFinally})
		f.controls = append(f.controls, controlEntry{kind: ctrlTryFinally, finBlock: t.Final})
	}

	// Guard the try block with the catch handler and compile the catch clause.
	pushCatch := -1
	if t.Handler != nil {
		pushCatch = c.emit(Op{Code: OpPushCatch})
		f.controls = append(f.controls, controlEntry{kind: ctrlTry})
	}
	if err := c.compileBlock(t.Block); err != nil {
		return err
	}
	if t.Handler != nil {
		f.controls = f.controls[:len(f.controls)-1]
		c.emit(Op{Code: OpPopTry})
		skipCatch := c.emit(Op{Code: OpJump})
		c.patch(pushCatch)
		if t.Handler.Param != nil {
			c.initPatternSlots(t.Handler.Param)
			if err := c.bindPattern(t.Handler.Param, true); err != nil {
				return err
			}
		} else {
			c.emit(Op{Code: OpPop})
		}
		if err := c.compileBlock(t.Handler.Body); err != nil {
			return err
		}
		c.patch(skipCatch)
	}

	// Compile the finally block on both the normal path and the throwing path.
	if t.Final != nil {
		f.controls = f.controls[:len(f.controls)-1]
		c.emit(Op{Code: OpPopTry})
		if err := c.compileBlock(t.Final); err != nil {
			return err
		}
		skipErrFin := c.emit(Op{Code: OpJump})
		c.patch(pushFin)
		errSlot := c.newLocal()
		c.emit(Op{Code: OpSetLocal, A: errSlot})
		if err := c.compileBlock(t.Final); err != nil {
			return err
		}
		c.emit(Op{Code: OpGetLocal, A: errSlot})
		c.emit(Op{Code: OpThrow})
		c.patch(skipErrFin)
	}
	return nil
}

// --- Patterns and Assignment Targets ---

// bindPattern binds the value on the stack to pat, then puts back the
// enclosing source offset: a pattern's instructions are at the pattern and
// each element, as psychoscript's bind_pattern places them.
func (c *bytecodeCompiler) bindPattern(pat Pattern, isInit bool) *CompileError {
	saved := c.pos
	err := c.bindPatternAt(pat, isInit)
	c.pos = saved
	return err
}

func (c *bytecodeCompiler) bindPatternAt(pat Pattern, isInit bool) *CompileError {
	// Bind value on top of stack into an identifier, array pattern, or object pattern.
	switch p := pat.(type) {
	case *IdentPattern:
		if p.sym != 0 {
			c.emitSetSym(symID(p.sym-1), isInit)
		} else {
			c.emit(Op{Code: OpPop})
		}
		return nil
	case *ArrayPattern:
		if c.unpackable(p) {
			return c.bindUnpacked(p, isInit, false)
		}
		return c.bindArrayPattern(p, isInit)
	case *ObjectPattern:
		// Keep the source on the stack: each property reads a copy, and the
		// rest, or a Pop, consumes it.
		c.pos = p.Sp.Start
		c.emit(Op{Code: OpRequireCoercible})
		keep := hasRestProp(p.Props)
		var keys []destructKeyRef
		for _, prop := range p.Props {
			c.pos = prop.Sp.Start
			if prop.Rest {
				c.pushKeys(keys)
				c.emit(Op{Code: OpObjRest, A: uint32(len(keys))})
				if err := c.bindPattern(prop.Value, isInit); err != nil {
					return err
				}
				return nil
			}
			c.emit(Op{Code: OpDup})
			k, err := c.destructKey(prop.Key, prop.KeyName, prop.Computed, keep)
			if err != nil {
				return err
			}
			if keep {
				keys = append(keys, k)
			}
			if prop.Default != nil {
				skip := c.emit(Op{Code: OpJumpIfNotUndef})
				c.emit(Op{Code: OpPop})
				if err := c.compileNamed(prop.Default, patternName(prop.Value)); err != nil {
					return err
				}
				c.patch(skip)
			}
			if err := c.bindPattern(prop.Value, isInit); err != nil {
				return err
			}
		}
		c.emit(Op{Code: OpPop})
		return nil
	}
	return nil
}

// bindArrayPattern binds the value on the stack to array pattern p through
// an iterator record: each element steps the record and binds, and the
// record closes after the last, or quietly on a throw.
func (c *bytecodeCompiler) bindArrayPattern(p *ArrayPattern, isInit bool) *CompileError {
	// Open the record, then step it once per element and bind the value.
	c.pos = p.Sp.Start
	slot, guard := c.openPatternIter()
	for _, el := range p.Elems {
		c.pos = p.Sp.Start
		if el.Pattern != nil {
			c.pos = el.Sp.Start
		}
		if el.Rest {
			c.emit(Op{Code: OpIterRest, A: slot})
			if err := c.bindPattern(el.Pattern, isInit); err != nil {
				return err
			}
			continue
		}
		c.emit(Op{Code: OpIterStep, A: slot})
		if el.Pattern == nil {
			c.emit(Op{Code: OpPop})
			continue
		}
		if el.Default != nil {
			skip := c.emit(Op{Code: OpJumpIfNotUndef})
			c.emit(Op{Code: OpPop})
			if err := c.compileNamed(el.Default, patternName(el.Pattern)); err != nil {
				return err
			}
			c.patch(skip)
		}
		if err := c.bindPattern(el.Pattern, isInit); err != nil {
			return err
		}
	}
	c.pos = p.Sp.Start
	c.closePatternIter(slot, guard)
	return nil
}

// assignTarget assigns the value on the stack to target, then puts back the
// enclosing source offset: a target's instructions are at the target and
// each element, as psychoscript's assign_target places them.
func (c *bytecodeCompiler) assignTarget(target Expr) *CompileError {
	saved := c.pos
	err := c.assignTargetAt(target)
	c.pos = saved
	return err
}

// assignPatternTarget assigns to a destructuring or for-in/of head target.
// A super member there compiles to a throw, as psychoscript's super_target
// does; a plain assignment to one is supported.
func (c *bytecodeCompiler) assignPatternTarget(target Expr) *CompileError {
	if err := c.privateRefused(target, "This assignment target"); err != nil {
		return err
	}
	if m, ok := unwrapParens(target).(*MemberExpr); ok {
		if sup, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
			saved := c.pos
			c.pos = sup.Span().Start
			c.emit(Op{Code: OpThrowUnsupported, A: uint32(c.atom(superDestructureUnsupported))})
			c.pos = saved
			return nil
		}
	}
	return c.assignTarget(target)
}

// constGlobal reports whether name is a global no session can assign to.
func constGlobal(name string) bool {
	return name == "undefined" || name == "NaN" || name == "Infinity"
}

func (c *bytecodeCompiler) assignTargetAt(target Expr) *CompileError {
	// Assign value on top of stack to target, leaving the assigned value on the stack.
	if err := CheckAssignment(target); err != nil {
		return err
	}
	switch t := unwrapParens(target).(type) {
	case *IdentExpr:
		c.emit(Op{Code: OpDup})
		if t.sym != 0 {
			c.emitSetSym(symID(t.sym-1), false)
		} else if c.Session && !constGlobal(t.Name) {
			c.emit(Op{Code: OpSetGlobal, A: c.globalIdx(t.Name)})
		} else {
			// Globals are constants, as in psychoscript: reading the name
			// throws for an unknown identifier, and a known one refuses
			// the store.
			c.emit(Op{Code: OpGetGlobal, A: c.globalIdx(t.Name)})
			c.emit(Op{Code: OpPop})
			c.emit(Op{Code: OpThrowConst, A: uint32(c.atom(t.Name))})
		}
		return nil
	case *MemberExpr:
		c.pos = t.Sp.Start
		// A static store to the frame's this reads this after the value,
		// so the value needs no temporary.
		if c.thisStoreTarget(t) {
			id := t.Property.(*IdentExpr)
			c.emitMember(Op{Code: OpSetPropThis, A: uint32(c.atom(id.Name))}, t.Object, nil)
			return nil
		}
		valSlot := c.newLocal()
		c.emit(Op{Code: OpSetLocal, A: valSlot})
		if _, isSuper := unwrapParens(t.Object).(*SuperExpr); isSuper {
			key, flags, err := c.emitSuperBase(t)
			if err != nil {
				return err
			}
			c.emit(Op{Code: OpGetLocal, A: valSlot})
			c.emit(Op{Code: OpPutSuper, A: key, Flags: flags})
			return nil
		}
		if err := c.compileExpr(t.Object); err != nil {
			return err
		}
		if priv, err := c.privateMember(t); err != nil {
			return err
		} else if priv {
			c.emit(Op{Code: OpGetLocal, A: valSlot})
			c.emitPrivate(PrivateSet, t, 0)
		} else if t.Computed {
			if err := c.compileExpr(t.Property); err != nil {
				return err
			}
			c.emit(Op{Code: OpGetLocal, A: valSlot})
			c.emitMember(Op{Code: OpSetElem}, t.Object, t.Property)
		} else {
			id := t.Property.(*IdentExpr)
			c.emit(Op{Code: OpGetLocal, A: valSlot})
			c.emitMember(Op{Code: OpSetProp, A: uint32(c.atom(id.Name))}, t.Object, nil)
		}
		return nil
	case *ArrayExpr:
		valSlot := c.newLocal()
		c.emit(Op{Code: OpDup})
		c.emit(Op{Code: OpSetLocal, A: valSlot})
		c.pos = t.Span().Start
		slot, guard := c.openPatternIter()
		for _, el := range t.Elems {
			c.pos = t.Span().Start
			if el != nil {
				c.pos = el.Span().Start
			}
			if el == nil {
				c.emit(Op{Code: OpIterStep, A: slot})
				c.emit(Op{Code: OpPop})
				continue
			}
			if sp, ok := el.(*SpreadExpr); ok {
				c.emit(Op{Code: OpIterRest, A: slot})
				if err := c.assignPatternTarget(sp.Arg); err != nil {
					return err
				}
				c.emit(Op{Code: OpPop})
				continue
			}
			c.emit(Op{Code: OpIterStep, A: slot})
			if as, ok := el.(*AssignExpr); ok && as.Op == "=" {
				skip := c.emit(Op{Code: OpJumpIfNotUndef})
				c.emit(Op{Code: OpPop})
				if err := c.compileExpr(as.Right); err != nil {
					return err
				}
				c.patch(skip)
				if err := c.assignPatternTarget(as.Left); err != nil {
					return err
				}
			} else {
				if err := c.assignPatternTarget(el); err != nil {
					return err
				}
			}
			c.emit(Op{Code: OpPop})
		}
		c.pos = t.Span().Start
		c.closePatternIter(slot, guard)
		c.emit(Op{Code: OpGetLocal, A: valSlot})
		return nil
	case *ObjectExpr:
		valSlot := c.newLocal()
		c.emit(Op{Code: OpDup})
		c.emit(Op{Code: OpSetLocal, A: valSlot})
		c.pos = t.Span().Start
		c.emit(Op{Code: OpRequireCoercible})
		keep := false
		for _, prop := range t.Props {
			keep = keep || prop.Kind == ObjPropSpread
		}
		var keys []destructKeyRef
		restDone := false
		for _, prop := range t.Props {
			c.pos = prop.Sp.Start
			if prop.Kind == ObjPropSpread {
				c.pushKeys(keys)
				c.emit(Op{Code: OpObjRest, A: uint32(len(keys))})
				if err := c.assignPatternTarget(prop.Value); err != nil {
					return err
				}
				c.emit(Op{Code: OpPop})
				restDone = true
				break
			}
			c.emit(Op{Code: OpDup})
			k, err := c.destructKey(prop.Key, prop.KeyName, prop.Computed, keep)
			if err != nil {
				return err
			}
			if keep {
				keys = append(keys, k)
			}
			if as, ok := prop.Value.(*AssignExpr); ok && as.Op == "=" {
				skip := c.emit(Op{Code: OpJumpIfNotUndef})
				c.emit(Op{Code: OpPop})
				// Only a shorthand target names its default, as in psychoscript.
				hint := ""
				if prop.Shorthand {
					hint = targetName(as.Left)
				}
				if err := c.compileNamed(as.Right, hint); err != nil {
					return err
				}
				c.patch(skip)
				if err := c.assignPatternTarget(as.Left); err != nil {
					return err
				}
			} else {
				if err := c.assignPatternTarget(prop.Value); err != nil {
					return err
				}
			}
			c.emit(Op{Code: OpPop})
		}
		if !restDone {
			c.emit(Op{Code: OpPop})
		}
		c.emit(Op{Code: OpGetLocal, A: valSlot})
		return nil
	}
	return nil
}

// --- Expressions ---

// compileExpr emits expr with its instructions at expr's start, then puts
// back the enclosing expression's source offset, as psychoscript's expr does,
// so an instruction emitted after a subexpression keeps its own site.
func (c *bytecodeCompiler) compileExpr(expr Expr) *CompileError {
	saved := c.pos
	err := c.compileExprAt(expr)
	c.pos = saved
	return err
}

// compileExprAt emits expr with c.pos at its start.
func (c *bytecodeCompiler) compileExprAt(expr Expr) *CompileError {
	if expr == nil {
		c.emit(Op{Code: OpUndef})
		return nil
	}
	c.pos = expr.Span().Start
	// Dispatch bytecode emission across expression node kinds.
	switch e := expr.(type) {
	case *ParenExpr:
		return c.compileExpr(e.Expr)
	case *NullLit:
		c.emit(Op{Code: OpNull})
	case *BoolLit:
		if e.Val {
			c.emit(Op{Code: OpTrue})
		} else {
			c.emit(Op{Code: OpFalse})
		}
	case *NumLit:
		c.emitNum(e.Val)
	case *BigIntLit:
		// Reserve a const slot the loader fills with the BigInt value.
		idx := uint32(len(c.consts))
		c.consts = append(c.consts, UndefValue())
		c.bigints = append(c.bigints, new(big.Int).Set(e.Val))
		c.bigintSlots = append(c.bigintSlots, idx)
		c.emit(Op{Code: OpConst, A: idx})
	case *StrLit:
		idx := c.addStrConst(e.Val)
		c.emit(Op{Code: OpConst, A: idx})
	case *RegExpLit:
		patIdx := c.addStrConst(e.Pattern)
		flagIdx := c.addStrConst(e.Flags)
		c.emit(Op{Code: OpRegExp, A: patIdx, B: flagIdx})
	case *ThisExpr:
		c.emitThis()
	case *SuperExpr:
		c.markHome()
		c.emit(Op{Code: OpHome})
	case *MetaPropExpr:
		if c.ESModule && e.Meta == "import" && e.Prop == "meta" {
			c.emitGetSym(c.sem.esmMetaSym)
			return nil
		}
		if c.Standard && e.Meta == "new" {
			if e.sym != 0 {
				c.emitGetSym(symID(e.sym - 1))
			} else {
				c.emit(Op{Code: OpUndef})
			}
			return nil
		}
		// new.target parses but is unsupported, as in psychoscript: it
		// throws a SyntaxError only when it runs.
		c.emit(Op{Code: OpThrowUnsupported, A: uint32(c.atom("new.target is not supported."))})
	case *IdentExpr:
		if e.sym != 0 {
			c.emitGetSym(symID(e.sym - 1))
		} else if e.Name == "undefined" {
			c.emit(Op{Code: OpUndef})
		} else {
			g := c.globalIdx(e.Name)
			c.emit(Op{Code: OpGetGlobal, A: g})
		}
	case *TemplateExpr:
		return c.compileTemplate(e)
	case *ImportCallExpr:
		return c.compileImportCall(e)
	case *TaggedTemplateExpr:
		return c.compileTaggedTemplate(e)
	case *ArrayExpr:
		return c.compileArrayLit(e)
	case *ObjectExpr:
		return c.compileObjectLit(e)
	case *FuncExpr:
		return c.compileFuncExpr(e, e.Name)
	case *ArrowExpr:
		return c.compileArrowExpr(e, "")
	case *ClassExpr:
		return c.compileClassExpr(e, e.Name)
	case *UnaryExpr:
		if cp, ok := evalConstExprCompile(c.sem, e); ok {
			c.emitConstPrim(cp)
			return nil
		}
		return c.compileUnary(e)
	case *UpdateExpr:
		return c.compileUpdate(e)
	case *BinaryExpr:
		if cp, ok := evalConstExprCompile(c.sem, e); ok {
			c.emitConstPrim(cp)
			return nil
		}
		return c.compileBinary(e)
	case *LogicalExpr:
		return c.compileLogical(e)
	case *CondExpr:
		return c.compileCond(e)
	case *AssignExpr:
		return c.compileAssign(e)
	case *SeqExpr:
		for i, sub := range e.Exprs {
			if err := c.compileExpr(sub); err != nil {
				return err
			}
			if i+1 < len(e.Exprs) {
				c.emit(Op{Code: OpPop})
			}
		}
	case *MemberExpr:
		return c.compileMember(e, false)
	case *CallExpr:
		return c.compileCall(e)
	case *NewExpr:
		return c.compileNew(e)
	case *ChainExpr:
		return c.compileChain(e)
	case *AwaitExpr:
		if err := c.compileExpr(e.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpAwait})
	case *YieldExpr:
		return c.compileYield(e)
	}
	return nil
}

func (c *bytecodeCompiler) compileTemplate(t *TemplateExpr) *CompileError {
	// Emit string concatenation for template literal quasis and interpolated expressions.
	if len(t.Exprs) == 0 {
		idx := c.addStrConst(t.Quasis[0])
		c.emit(Op{Code: OpConst, A: idx})
		return nil
	}
	parts := uint32(0)
	if t.Quasis[0] != "" {
		c.emit(Op{Code: OpConst, A: c.addStrConst(t.Quasis[0])})
		parts++
	}

	// When an OpConcat joins the parts, each OpToStr only converts an object
	// in order (A is 1); OpConcat formats a primitive without interning it.
	toStr := Op{Code: OpToStr}
	if len(t.Exprs) > 1 || t.Quasis[0] != "" || t.Quasis[len(t.Quasis)-1] != "" {
		toStr.A = 1
	}
	for i, expr := range t.Exprs {
		if err := c.compileExpr(expr); err != nil {
			return err
		}
		c.emit(toStr)
		parts++
		if i+1 < len(t.Quasis) && t.Quasis[i+1] != "" {
			c.emit(Op{Code: OpConst, A: c.addStrConst(t.Quasis[i+1])})
			parts++
		}
	}
	if parts == 1 {
		return nil
	}
	c.emit(Op{Code: OpConcat, A: parts})
	return nil
}

func (c *bytecodeCompiler) compileTaggedTemplate(t *TaggedTemplateExpr) *CompileError {
	// Register TemplateSite in Program.Templates and invoke tag(templateObj, ...exprs).
	siteIdx := uint32(len(c.templates))
	c.templates = append(c.templates, TemplateSite{
		Cooked:      append([]string(nil), t.Quasi.Quasis...),
		CookedValid: append([]bool(nil), t.Quasi.QuasisValid...),
		Raw:         append([]string(nil), t.Quasi.RawQuasis...),
	})
	if err := c.emitTagCallee(t.Tag); err != nil {
		return err
	}
	c.emit(Op{Code: OpTemplate, A: siteIdx})
	for _, expr := range t.Quasi.Exprs {
		if err := c.compileExpr(expr); err != nil {
			return err
		}
	}
	c.emit(Op{Code: OpCall, A: uint32(1 + len(t.Quasi.Exprs))})
	return nil
}

// emitTagCallee pushes a template tag and its receiver the way a call reads
// its callee: a member tag leaves the method under its object, a super
// member runs on this, and any other tag gets an undefined receiver.
func (c *bytecodeCompiler) emitTagCallee(tag Expr) *CompileError {
	// Read a member tag as a method of its object.
	if m, ok := unwrapParens(tag).(*MemberExpr); ok && !m.Optional {
		if err := c.privateRefused(m, "Private fields"); err != nil {
			return err
		}
		if _, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
			return c.emitSuperRead(m, SuperKeep)
		}
		if err := c.compileExpr(m.Object); err != nil {
			return err
		}
		if _, priv := m.Property.(*PrivateNameExpr); priv {
			c.emitPrivate(PrivateGet, m, PrivateKeep)
			return nil
		}
		if m.Computed {
			c.emit(Op{Code: OpDup})
			if err := c.compileExpr(m.Property); err != nil {
				return err
			}
			c.emitMember(Op{Code: OpGetElem}, m.Object, m.Property)
			c.emit(Op{Code: OpSwap})
			return nil
		}
		id := m.Property.(*IdentExpr)
		c.emitMember(Op{Code: OpGetMethod, A: uint32(c.atom(id.Name))}, m.Object, nil)
		return nil
	}

	// Any other tag is called with an undefined receiver.
	if err := c.compileExpr(tag); err != nil {
		return err
	}
	c.emit(Op{Code: OpUndef})
	return nil
}

func (c *bytecodeCompiler) compileArrayLit(a *ArrayExpr) *CompileError {
	// Emit fast OpNewArray for non-spread literals or incremental push/spread otherwise.
	if n, static := ArrayLen(a.Elems); static {
		for _, el := range a.Elems {
			if el == nil {
				c.emit(Op{Code: OpUninit})
			} else if err := c.compileExpr(el); err != nil {
				return err
			}
		}
		c.emit(Op{Code: OpNewArray, A: n})
		return nil
	}
	c.emit(Op{Code: OpNewArray, A: 0})
	for _, el := range a.Elems {
		if el == nil {
			c.emit(Op{Code: OpUninit})
			c.emit(Op{Code: OpArrayPush})
			continue
		}
		if sp, ok := el.(*SpreadExpr); ok {
			if err := c.compileExpr(sp.Arg); err != nil {
				return err
			}
			c.emitAt(sp.Sp.Start, Op{Code: OpArraySpread})
			continue
		}
		if err := c.compileExpr(el); err != nil {
			return err
		}
		c.emit(Op{Code: OpArrayPush})
	}
	return nil
}

func (c *bytecodeCompiler) compileObjectLit(o *ObjectExpr) *CompileError {
	// Count the named entries, and for each run of them the slots it
	// needs: OpNewObject reserves the run before the first spread, and each
	// spread reserves the run after it along with its own keys, so the
	// definitions fill the table without regrowing it.
	named := 0
	runs := []uint32{0}
	for _, prop := range o.Props {
		if prop.Kind == ObjPropSpread {
			runs = append(runs, 0)
			continue
		}
		named++
		runs[len(runs)-1]++
	}

	// A literal of plain fields only evaluates its values, then builds the
	// object in one instruction.
	setsProto := c.Standard && slices.ContainsFunc(o.Props, isLiteralProto)
	if named == len(o.Props) && named > 0 && named <= maxLiteralFields && !setsProto && plainFields(o) {
		return c.compileFieldLit(o)
	}

	// Emit OpNewObject followed by field, method, accessor, and spread definitions.
	c.emit(Op{Code: OpNewObject, A: runs[0]})
	spread := 0
	for _, prop := range o.Props {
		if prop.Kind == ObjPropSpread {
			if err := c.compileExpr(prop.Value); err != nil {
				return err
			}
			spread++
			c.emitAt(prop.Sp.Start, Op{Code: OpObjectSpread, A: runs[spread]})
			continue
		}
		if prop.Computed {
			// The key converts once, before the value, and names an
			// anonymous function value when the literal runs.
			if err := c.compileExpr(prop.Key); err != nil {
				return err
			}
			c.emitAt(unwrapParens(prop.Key).Span().Start, Op{Code: OpToKey})
			c.lastHome = false
			if err := c.compileExpr(prop.Value); err != nil {
				return err
			}
			if isAnonymousFn(prop.Value) {
				c.emit(Op{Code: OpNameByKey, A: nameByKeyMode(prop.Kind)})
			}
			if prop.Kind != ObjPropInit {
				c.setHome(2)
			}
			switch prop.Kind {
			case ObjPropGet:
				c.emit(Op{Code: OpDefineAccessorElem, Flags: 0})
			case ObjPropSet:
				c.emit(Op{Code: OpDefineAccessorElem, Flags: 1})
			default:
				c.emit(Op{Code: OpDefineElem})
			}
			continue
		}
		if setsProto && isLiteralProto(prop) {
			if err := c.compileExpr(prop.Value); err != nil {
				return err
			}
			c.emit(Op{Code: OpSetLiteralProto})
			continue
		}
		keyAtom := c.atom(prop.KeyName)
		c.lastHome = false
		if err := c.compilePropValue(prop); err != nil {
			return err
		}
		if prop.Kind == ObjPropGet || prop.Kind == ObjPropSet {
			c.setHome(1)
		}
		switch prop.Kind {
		case ObjPropGet:
			c.emit(Op{Code: OpDefineAccessor, A: uint32(keyAtom), Flags: 0})
		case ObjPropSet:
			c.emit(Op{Code: OpDefineAccessor, A: uint32(keyAtom), Flags: 1})
		case ObjPropMethod:
			c.emit(Op{Code: OpDefineMethod, A: uint32(keyAtom)})
		default:
			c.emit(Op{Code: OpDefineField, A: uint32(keyAtom)})
		}
	}
	return nil
}

// isLiteralProto reports whether prop is __proto__: value, which in standard
// JavaScript gives the literal its prototype and no property.
func isLiteralProto(prop ObjProp) bool {
	return prop.Kind == ObjPropInit && !prop.Computed && !prop.Shorthand && prop.KeyName == "__proto__"
}

// maxLiteralFields bounds the values a fused object literal holds on the
// operand stack at once.
const maxLiteralFields = 64

// plainFields reports whether every property of o is a field with a static
// key, key: value or shorthand, so that no value needs the object itself as
// a method's home.
func plainFields(o *ObjectExpr) bool {
	for _, prop := range o.Props {
		if prop.Kind != ObjPropInit || prop.Computed {
			return false
		}
	}
	return true
}

// compileFieldLit compiles object literal o of plain fields as its values in
// order, then OpNewLiteral followed by one OpDefineField per field naming
// its key. The key instructions are appended past the peephole rules, which
// match only other opcodes, and OpNewLiteral skips them when it runs.
func (c *bytecodeCompiler) compileFieldLit(o *ObjectExpr) *CompileError {
	// Push each value in source order, naming anonymous functions by key.
	var keyBuf [16]Atom
	var keys []Atom
	if len(o.Props) <= len(keyBuf) {
		keys = keyBuf[:len(o.Props)]
	} else {
		keys = make([]Atom, len(o.Props))
	}
	for i, prop := range o.Props {
		keys[i] = c.atom(prop.KeyName)
		c.lastHome = false
		if err := c.compilePropValue(prop); err != nil {
			return err
		}
	}

	// Build the object, with its keys as the data that follows.
	c.emit(Op{Code: OpNewLiteral, A: uint32(len(keys))})
	f := c.cur()
	f.code = slices.Grow(f.code, len(keys))
	f.pos = slices.Grow(f.pos, len(keys))
	for _, k := range keys {
		f.code = append(f.code, Op{Code: OpDefineField, A: uint32(k)})
		f.pos = append(f.pos, c.pos)
	}
	return nil
}

// compileDeleteChain compiles delete of optional chain member m, which is
// true when the chain short-circuits.
func (c *bytecodeCompiler) compileDeleteChain(m *MemberExpr) *CompileError {
	// Delete within the chain, collecting its short-circuit jumps.
	f := c.cur()
	saved := f.chain
	var jumps []int
	f.chain = &jumps
	err := c.compileUnary(&UnaryExpr{Sp: m.Sp, Op: "delete", Arg: m})
	f.chain = saved
	if err != nil {
		return err
	}

	// A short-circuit leaves undefined, which becomes true.
	done := c.emit(Op{Code: OpJump})
	for _, j := range jumps {
		c.patch(j)
	}
	c.emit(Op{Code: OpPop})
	c.emit(Op{Code: OpTrue})
	c.patch(done)
	return nil
}

func (c *bytecodeCompiler) compileUnary(u *UnaryExpr) *CompileError {
	// Emit unary operations including typeof global and delete member.
	switch u.Op {
	case "typeof":
		// An unbound name reads as "undefined", except a top level
		// arguments, which throws as psychoscript's does.
		if id, ok := unwrapParens(u.Arg).(*IdentExpr); ok && id.Name != "arguments" {
			if id.sym == 0 {
				g := c.globalIdx(id.Name)
				c.emit(Op{Code: OpTypeofGlobal, A: g})
				return nil
			}
		}
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpTypeof})
	case "delete":
		if ch, ok := unwrapParens(u.Arg).(*ChainExpr); ok {
			if m, ok := ch.Expr.(*MemberExpr); ok {
				return c.compileDeleteChain(m)
			}
		}
		if m, ok := unwrapParens(u.Arg).(*MemberExpr); ok {
			// Deleting through super evaluates a computed key, then fails with
			// psychoscript's ReferenceError.
			if _, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
				if m.Computed {
					if err := c.compileExpr(m.Property); err != nil {
						return err
					}
				}
				c.pos = m.Sp.Start
				c.emit(Op{Code: OpThrowReference, A: uint32(c.atom("Unsupported reference to 'super'."))})
				return nil
			}
			if err := c.compileExpr(m.Object); err != nil {
				return err
			}
			if m.Optional {
				c.emitOptJump(OpOptChain)
			}
			c.pos = m.Sp.Start
			if m.Computed {
				if err := c.compileExpr(m.Property); err != nil {
					return err
				}
				c.emitMember(Op{Code: OpDelElem}, m.Object, m.Property)
			} else {
				id := m.Property.(*IdentExpr)
				c.emitMember(Op{Code: OpDelProp, A: uint32(c.atom(id.Name))}, m.Object, nil)
			}
			return nil
		}
		// Deleting a name fails when it runs, as in psychoscript; the true
		// after the throw keeps the stack shape of a delete.
		if _, ok := unwrapParens(u.Arg).(*IdentExpr); ok {
			c.emit(Op{Code: OpThrowType, A: uint32(c.atom("Only data fields may be deleted."))})
			c.emit(Op{Code: OpTrue})
			return nil
		}
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
		c.emit(Op{Code: OpTrue})
	case "void":
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpPop})
		c.emit(Op{Code: OpUndef})
	case "+":
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpToNumber})
	case "-":
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpNeg})
	case "!":
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpNot})
	case "~":
		if err := c.compileExpr(u.Arg); err != nil {
			return err
		}
		c.emit(Op{Code: OpBitNot})
	}
	return nil
}

func (c *bytecodeCompiler) compileUpdate(u *UpdateExpr) *CompileError {
	return c.compileUpdateAs(u, u.Prefix)
}

// compileUpdateAs emits ++/-- on an identifier or member expression in its
// prefix or postfix form. A statement whose value is discarded uses the
// prefix form for either: OpInc and OpDec convert the operand exactly as
// OpToNumeric does, and only the yielded value differs.
func (c *bytecodeCompiler) compileUpdateAs(u *UpdateExpr, prefix bool) *CompileError {
	// Reject an invalid target before emitting anything.
	if err := CheckAssignmentAt(u.Arg, u.Sp.Start); err != nil {
		return err
	}
	if err := c.privateRefused(u.Arg, "This update target"); err != nil {
		return err
	}

	// Pick the increment or decrement instruction.
	op := OpInc
	if u.Op == "--" {
		op = OpDec
	}

	// A member is read and written through one evaluation of its base.
	dec := uint32(0)
	if u.Op == "--" {
		dec = 1
	}
	if m, ok := superMemberTarget(u.Arg); ok {
		return c.compileSuperUpdate(m, op, dec, prefix)
	}
	if m, ok := plainMemberTarget(u.Arg); ok && !c.thisStoreTarget(m) {
		return c.compileMemberUpdate(m, op, dec, prefix)
	}

	// Evaluate the operand; a prefix update stores the new value and finishes.
	if err := c.compileExpr(u.Arg); err != nil {
		return err
	}
	if prefix {
		c.emit(Op{Code: op})
		return c.assignTarget(u.Arg)
	}

	// A postfix update keeps the old numeric value, stores the new one and yields the old.
	c.emit(Op{Code: OpToNumeric, A: dec})
	oldSlot := c.newLocal()
	c.emit(Op{Code: OpDup})
	c.emit(Op{Code: OpSetLocal, A: oldSlot})
	c.emit(Op{Code: op})

	// Store the incremented value, then replace it on the stack with the old value.
	if err := c.assignTarget(u.Arg); err != nil {
		return err
	}
	c.emit(Op{Code: OpPop})
	c.emit(Op{Code: OpGetLocal, A: oldSlot})
	return nil
}

func (c *bytecodeCompiler) compileBinary(b *BinaryExpr) *CompileError {
	// Emit fused local-operand arithmetic when operands are plain initialized locals.
	opCode := binaryOpCode(b.Op)
	if arith, ok := ArithOf(opCode); ok {
		lsym, lslot, lok := c.plainLocalExpr(b.Left)
		_, rslot, rok := c.plainLocalExpr(b.Right)
		_, rightIsInt := c.i32Const(b.Right)
		switch {
		case lok && rok:
			c.emit(Op{Code: OpArithLocals, Arith: arith, A: lslot, B: rslot})
			return nil
		case !lok && rok:
			if err := c.compileExpr(b.Left); err != nil {
				return err
			}
			c.emit(Op{Code: OpArithLocalR, Arith: arith, A: rslot})
			return nil
		case lok && !rok && !rightIsInt && !c.exprMutatesSym(b.Right, lsym):
			if err := c.compileExpr(b.Right); err != nil {
				return err
			}
			c.emit(Op{Code: OpArithLocalL, Arith: arith, A: lslot})
			return nil
		}
	}

	// An integer constant added to or multiplied by a numeric result commutes:
	// the result is a Number or BigInt primitive, so neither side converts
	// with side effects, and Number addition and multiplication commute while
	// a BigInt throws the same error on either side. Emitting the constant
	// last lets the peephole fuse it into AddI or MulI.
	if k, ok := c.i32Const(b.Left); ok && (b.Op == "+" || b.Op == "*") && numericExpr(b.Right) {
		if err := c.compileExpr(b.Right); err != nil {
			return err
		}
		c.emit(Op{Code: OpInt, I: k})
		c.emit(Op{Code: opCode})
		return nil
	}

	// A private name on the left tests the object for that member.
	if name, priv := b.Left.(*PrivateNameExpr); priv {
		sid, err := c.privateSym(name)
		if err != nil {
			return err
		}
		if err := c.compileExpr(b.Right); err != nil {
			return err
		}
		c.emit(c.privateOp(PrivateHas, sid, 0))
		return nil
	}

	// Emit operands and corresponding binary opcode.
	if err := c.compileExpr(b.Left); err != nil {
		return err
	}
	if err := c.compileExpr(b.Right); err != nil {
		return err
	}
	c.emit(Op{Code: opCode})
	return nil
}

// numericExpr reports whether e always yields a Number or BigInt: every
// arithmetic and bitwise operator but + applies ToNumeric to its result, as
// do unary minus and bitwise not. Parentheses change nothing.
func numericExpr(e Expr) bool {
	switch e := e.(type) {
	case *ParenExpr:
		return numericExpr(e.Expr)
	case *BinaryExpr:
		switch e.Op {
		case "-", "*", "/", "%", "**", "&", "|", "^", "<<", ">>", ">>>":
			return true
		}
	case *UnaryExpr:
		return e.Op == "-" || e.Op == "~"
	}
	return false
}

func binaryOpCode(op string) OpCode {
	switch op {
	case "+":
		return OpAdd
	case "-":
		return OpSub
	case "*":
		return OpMul
	case "/":
		return OpDiv
	case "%":
		return OpMod
	case "**":
		return OpPow
	case "&":
		return OpBitAnd
	case "|":
		return OpBitOr
	case "^":
		return OpBitXor
	case "<<":
		return OpShl
	case ">>":
		return OpShr
	case ">>>":
		return OpUShr
	case "==":
		return OpEq
	case "!=":
		return OpNe
	case "===":
		return OpStrictEq
	case "!==":
		return OpStrictNe
	case "<":
		return OpLt
	case "<=":
		return OpLe
	case ">":
		return OpGt
	case ">=":
		return OpGe
	case "in":
		return OpIn
	case "instanceof":
		return OpInstanceOf
	default:
		return OpNop
	}
}

func (c *bytecodeCompiler) compileLogical(l *LogicalExpr) *CompileError {
	// Emit short-circuiting &&, ||, or ?? expression.
	if err := c.compileExpr(l.Left); err != nil {
		return err
	}
	var jmp int
	switch l.Op {
	case "&&":
		jmp = c.emit(Op{Code: OpJumpIfFalseKeep})
	case "||":
		jmp = c.emit(Op{Code: OpJumpIfTrueKeep})
	case "??":
		jmp = c.emit(Op{Code: OpJumpIfNotNullishKeep})
	}
	if err := c.compileExpr(l.Right); err != nil {
		return err
	}
	c.patch(jmp)
	return nil
}

func (c *bytecodeCompiler) compileCond(cond *CondExpr) *CompileError {
	// Emit ternary conditional expression.
	jmpBase := len(c.jumpBuf)
	if err := c.jumpIfFalse(cond.Test); err != nil {
		c.jumpBuf = c.jumpBuf[:jmpBase]
		return err
	}
	if err := c.compileExpr(cond.Cons); err != nil {
		c.jumpBuf = c.jumpBuf[:jmpBase]
		return err
	}
	jmpEnd := c.emit(Op{Code: OpJump})
	c.patchJumpsFrom(jmpBase)
	if err := c.compileExpr(cond.Alt); err != nil {
		return err
	}
	c.patch(jmpEnd)
	return nil
}

func (c *bytecodeCompiler) compileAssign(a *AssignExpr) *CompileError {
	// Emit plain, compound, or logical assignment.
	if err := CheckAssignmentAt(a.Left, a.Sp.Start); err != nil {
		return err
	}
	if err := c.privateRefused(a.Left, "This assignment target"); err != nil {
		return err
	}
	if m, ok := superMemberTarget(a.Left); ok {
		return c.compileSuperAssign(a, m)
	}
	if m, ok := plainMemberTarget(a.Left); ok && !c.thisStoreTarget(m) {
		return c.compileMemberAssign(a, m)
	}
	if a.Op == "=" {
		if err := c.compileNamed(a.Right, targetName(a.Left)); err != nil {
			return err
		}
		return c.assignTarget(a.Left)
	}

	// Logical assignments (&&=, ||=, ??=).
	if a.Op == "&&=" || a.Op == "||=" || a.Op == "??=" {
		if err := c.compileExpr(a.Left); err != nil {
			return err
		}
		var jmp int
		switch a.Op {
		case "&&=":
			jmp = c.emit(Op{Code: OpJumpIfFalseKeep})
		case "||=":
			jmp = c.emit(Op{Code: OpJumpIfTrueKeep})
		case "??=":
			jmp = c.emit(Op{Code: OpJumpIfNotNullishKeep})
		}
		if err := c.compileNamed(a.Right, targetName(a.Left)); err != nil {
			return err
		}
		if err := c.assignTarget(a.Left); err != nil {
			return err
		}
		c.patch(jmp)
		return nil
	}

	// Compound assignments (+=, -=, etc.) compute the binary expression they
	// abbreviate, so a plain local target takes compileBinary's local operand
	// forms when the right side cannot change it before the read.
	bin := &BinaryExpr{Sp: a.Sp, Op: a.Op[:len(a.Op)-1], Left: a.Left, Right: a.Right}
	if err := c.compileBinary(bin); err != nil {
		return err
	}
	return c.assignTarget(a.Left)
}

func (c *bytecodeCompiler) compileMember(m *MemberExpr, forOpt bool) *CompileError {
	// Emit property or element read, recording site metadata and supporting super.
	// A private member is refused at its start, before its object.
	if err := c.privateRefused(m, "Private fields"); err != nil {
		return err
	}
	if _, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
		return c.emitSuperRead(m, 0)
	}

	// Fuse plain local[idx + off] element reads into OpGetElemLocalOff.
	if m.Computed && !m.Optional {
		if arr, ok := c.plainLocalReadU8(m.Object); ok {
			if idx, off, ok := c.localIndexOffset(m.Property); ok && off != 0 {
				at := c.emit(Op{Code: OpGetElemLocalOff, I: off, A: uint32(arr), B: uint32(idx)})
				objPos := unwrapParens(m.Object).Span().Start
				keyPos := unwrapParens(m.Property).Span().Start
				if objPos != c.pos || keyPos != c.pos {
					c.cur().sites = append(c.cur().sites, [3]uint32{uint32(at), objPos, keyPos})
				}
				return nil
			}
		}
	}

	// Evaluate the object and emit the property read.
	if err := c.compileExpr(m.Object); err != nil {
		return err
	}
	if m.Optional {
		c.emitOptJump(OpOptChain)
	}
	_ = forOpt
	if priv, err := c.privateMember(m); err != nil {
		return err
	} else if priv {
		c.emitPrivate(PrivateGet, m, 0)
	} else if m.Computed {
		if err := c.compileExpr(m.Property); err != nil {
			return err
		}
		c.emitMember(Op{Code: OpGetElem}, m.Object, m.Property)
	} else {
		id := m.Property.(*IdentExpr)
		c.emitMember(Op{Code: OpGetProp, A: uint32(c.atom(id.Name))}, m.Object, nil)
	}
	return nil
}

// emitMember emits member instruction op and records where its object and
// key start, without parentheses, when either differs from its position, as
// psychoscript's emit_member does: an error from it may point at either. key
// is nil for a static member, whose key is at the instruction.
func (c *bytecodeCompiler) emitMember(op Op, object, key Expr) int {
	// Emit the instruction, then record its parts when they start elsewhere.
	at := c.emit(op)
	objPos := unwrapParens(object).Span().Start
	keyPos := c.pos
	if key != nil {
		keyPos = unwrapParens(key).Span().Start
	}
	if objPos != c.pos || keyPos != c.pos {
		c.cur().sites = append(c.cur().sites, [3]uint32{uint32(at), objPos, keyPos})
	}
	return at
}

func (c *bytecodeCompiler) compileCall(call *CallExpr) *CompileError {
	// Handle internal $Call / $ArraySet intrinsics, super(), method calls, and regular calls.
	if c.internal {
		if id, ok := unwrapParens(call.Callee).(*IdentExpr); ok {
			if id.Name == "$Call" && len(call.Args) >= 2 {
				if err := c.compileExpr(call.Args[0]); err != nil {
					return err
				}
				if err := c.compileExpr(call.Args[1]); err != nil {
					return err
				}
				return c.emitCallArgs(nil, call.Args[2:], false)
			}
			if id.Name == "$ArraySet" && len(call.Args) == 3 {
				if err := c.compileExpr(call.Args[0]); err != nil {
					return err
				}
				if err := c.compileExpr(call.Args[1]); err != nil {
					return err
				}
				if err := c.compileExpr(call.Args[2]); err != nil {
					return err
				}
				c.emit(Op{Code: OpSetElem})
				return nil
			}
		}
	}

	// Super constructor call: super(...args).
	if _, isSuper := unwrapParens(call.Callee).(*SuperExpr); isSuper {
		return c.compileSuperCall(call.Args)
	}

	// Super method call: super.m(...args) runs on this.
	if m, ok := unwrapParens(call.Callee).(*MemberExpr); ok && !m.Optional {
		if _, isSuper := unwrapParens(m.Object).(*SuperExpr); isSuper {
			if err := c.emitSuperRead(m, SuperKeep); err != nil {
				return err
			}
			c.emitOptCall(call)
			return c.emitCallArgs(call.Callee, call.Args, false)
		}
	}

	// Method call: obj.method(...args), or obj?.method(...args), which
	// short-circuits on a nullish obj.
	if m, ok := unwrapParens(call.Callee).(*MemberExpr); ok {
		if err := c.privateRefused(m, "Private fields"); err != nil {
			return err
		}
		if err := c.compileExpr(m.Object); err != nil {
			return err
		}
		if m.Optional {
			c.emitOptJump(OpOptChain)
		}
		if _, priv := m.Property.(*PrivateNameExpr); priv {
			c.emitPrivate(PrivateGet, m, PrivateKeep)
		} else if m.Computed {
			c.emit(Op{Code: OpDup})
			if err := c.compileExpr(m.Property); err != nil {
				return err
			}
			c.emitMember(Op{Code: OpGetElem}, m.Object, m.Property)
			c.emit(Op{Code: OpSwap})
		} else {
			// GetMethod leaves the method under its receiver in one step.
			id := m.Property.(*IdentExpr)
			c.emitMember(Op{Code: OpGetMethod, A: uint32(c.atom(id.Name))}, m.Object, nil)
		}
		c.emitOptCall(call)
		return c.emitCallArgs(call.Callee, call.Args, false)
	}

	// Compile the callee, push an undefined receiver and emit the call arguments.
	if err := c.compileExpr(call.Callee); err != nil {
		return err
	}
	c.emitThisUndef()
	c.emitOptCall(call)
	return c.emitCallArgs(call.Callee, call.Args, false)
}

// emitThisUndef pushes a plain call's undefined receiver: a callee read
// from a local or upvalue, or stored to a local and kept, in the same
// basic block takes LoadThisUndef, so
// the pair costs one dispatch, and any other callee gets an OpUndef.
func (c *bytecodeCompiler) emitThisUndef() {
	f := c.cur()
	if n := len(f.code); n > 0 && f.barrier != n {
		if last := &f.code[n-1]; (last.Code == OpGetLocal || last.Code == OpTeeLocal || last.Code == OpGetUpval) && last.Flags == 0 {
			last.Flags = LoadThisUndef
			return
		}
	}
	c.emit(Op{Code: OpUndef})
}

// emitOptCall emits, for an optional call f?.(...) with [callee, receiver]
// on the stack, the short-circuit taken when the callee is nullish.
func (c *bytecodeCompiler) emitOptCall(call *CallExpr) {
	if call.Optional {
		c.emitOptJump(OpOptCall)
	}
}

// emitOptJump emits optional chain check code, whose jump to the end of the
// enclosing chain compileChain patches.
func (c *bytecodeCompiler) emitOptJump(code OpCode) {
	at := c.emit(Op{Code: code})
	if f := c.cur(); f.chain != nil {
		*f.chain = append(*f.chain, at)
	}
}

// emitCallArgs emits the arguments and the call or new instruction for
// callee, whose name it records for errors; callee is nil for internal calls.
func (c *bytecodeCompiler) emitCallArgs(callee Expr, args []Expr, isNew bool) *CompileError {
	// Emit argument list, using spread call/new instructions when any SpreadExpr is present.
	hasSpread := false
	for _, a := range args {
		if _, ok := a.(*SpreadExpr); ok {
			hasSpread = true
			break
		}
	}
	if !hasSpread {
		for _, a := range args {
			if err := c.compileExpr(a); err != nil {
				return err
			}
		}
		if isNew {
			c.emit(Op{Code: OpNew, A: uint32(len(args))})
		} else {
			c.calleeSite(callee, c.emit(Op{Code: OpCall, A: uint32(len(args))}))
		}
		c.nameCallee(callee)
		return nil
	}
	if err := c.compileSpreadArgs(args); err != nil {
		return err
	}
	if isNew {
		c.emit(Op{Code: OpNewSpread})
	} else {
		c.calleeSite(callee, c.emit(Op{Code: OpCallSpread}))
	}
	c.nameCallee(callee)
	return nil
}

// compileSpreadArgs leaves an argument list with a spread in it on the stack
// as a plain call's arguments, with their count on top for OpCallSpread,
// OpNewSpread or a spread OpSuperCall. The arguments before the first spread
// are pushed as they are, under a constant count; each later one goes below
// the count with OpArgPush or OpArgSpread, so no arguments array is built.
func (c *bytecodeCompiler) compileSpreadArgs(args []Expr) *CompileError {
	// Push the leading plain arguments and their count.
	lead := 0
	for lead < len(args) {
		if _, ok := args[lead].(*SpreadExpr); ok {
			break
		}
		if err := c.compileExpr(args[lead]); err != nil {
			return err
		}
		lead++
	}
	c.emitNum(float64(lead))

	// Slide each later argument, or a spread's values, below the count.
	for _, a := range args[lead:] {
		if sp, ok := a.(*SpreadExpr); ok {
			if err := c.compileExpr(sp.Arg); err != nil {
				return err
			}
			c.emitAt(sp.Sp.Start, Op{Code: OpArgSpread})
			continue
		}
		if err := c.compileExpr(a); err != nil {
			return err
		}
		c.emit(Op{Code: OpArgPush})
	}
	return nil
}

// calleeSite records where callee starts without its parentheses for the
// call at, when that differs from the call's position: a callee that is not
// a function fails there, as psychoscript's call does.
func (c *bytecodeCompiler) calleeSite(callee Expr, at int) {
	if callee == nil {
		return
	}
	if start := unwrapParens(callee).Span().Start; start != c.pos {
		c.cur().sites = append(c.cur().sites, [3]uint32{uint32(at), start, start})
	}
}

func (c *bytecodeCompiler) compileNew(n *NewExpr) *CompileError {
	if err := c.compileExpr(n.Callee); err != nil {
		return err
	}
	return c.emitCallArgs(n.Callee, n.Args, true)
}

// compileChain compiles optional chain ch: a nullish link skips the rest of
// the chain, which then evaluates to undefined.
func (c *bytecodeCompiler) compileChain(ch *ChainExpr) *CompileError {
	// Compile the chain collecting its short-circuits, then land them here.
	f := c.cur()
	saved := f.chain
	var jumps []int
	f.chain = &jumps
	err := c.compileExpr(ch.Expr)
	f.chain = saved
	for _, j := range jumps {
		c.patch(j)
	}
	return err
}

func (c *bytecodeCompiler) compileYield(y *YieldExpr) *CompileError {
	// Emit yield or yield* delegation sequence.
	if y.Arg != nil {
		if err := c.compileExpr(y.Arg); err != nil {
			return err
		}
	} else {
		c.emit(Op{Code: OpUndef})
	}

	// A plain yield suspends and finishes.
	if !y.Delegate {
		return c.emitYield(OpYield)
	}

	return c.emitYieldDelegate()
}

// delegateThrowMissing is the TypeError of a yield* whose iterator has no
// throw method when a throw request reaches it.
const delegateThrowMissing = "The delegated iterator does not provide a throw() method."

// emitYieldDelegate emits yield* over the iterable on the stack, forwarding
// next, throw and return requests to its iterator, as psychoscript's
// yield_delegate does. OpYieldStar resumes a next at the first
// OpDelegateCall, a return one past itself and a throw two past itself; a
// done result leaves its value as the expression's, or, for a return,
// returns it.
func (c *bytecodeCompiler) emitYieldDelegate() *CompileError {
	// Open the record and forward the first next with undefined.
	isAsync := c.cur().isAsync
	flags := uint8(0)
	slot := c.newIterSlot()
	if isAsync {
		flags = DelegateAsync
		c.emit(Op{Code: OpGetAsyncIter, A: slot, Flags: IterDelegate})
	} else {
		c.emit(Op{Code: OpGetIter, A: slot, Flags: IterDelegate})
	}

	// The first request is a next with undefined.
	c.emit(Op{Code: OpUndef})
	loop := c.here()
	c.emit(Op{Code: OpDelegateCall, A: slot, Flags: flags})
	c.emitAwaitIf(isAsync)
	dones := []int{c.emit(Op{Code: OpDelegateResult, B: uint32(ReqNext)})}

	// Yield each value; a return request lands on the jump after it.
	ys := c.here()
	c.emit(Op{Code: OpYieldStar, A: loop})
	toReturn := c.emit(Op{Code: OpJump})

	// A throw request forwards to the iterator's throw method; without one
	// the iterator closes and the yield* throws a TypeError.
	noThrow := c.emit(Op{Code: OpDelegateCall, A: slot, Flags: flags | ReqThrow})
	c.emitAwaitIf(isAsync)
	dones = append(dones, c.emit(Op{Code: OpDelegateResult, B: uint32(ReqThrow)}))
	c.emit(Op{Code: OpJump, A: ys})
	c.patchMissing(noThrow)
	c.emit(Op{Code: OpPop})
	c.emitCloseIter(slot, isAsync)
	c.emit(Op{Code: OpThrowType, A: uint32(c.atom(delegateThrowMissing))})

	// A return request forwards to the iterator's return method; without
	// one, or once it is done, the generator returns the value.
	c.patch(toReturn)
	c.emitAwaitIf(isAsync)
	plain := c.emit(Op{Code: OpDelegateCall, A: slot, Flags: flags | ReqReturn})
	c.emitAwaitIf(isAsync)
	retDone := c.emit(Op{Code: OpDelegateResult, B: uint32(ReqReturn)})
	c.emit(Op{Code: OpJump, A: ys})

	// Return the value of a done return, or the request's own value.
	c.patchMissing(plain)
	c.patch(retDone)
	if err := c.emitReturn(); err != nil {
		return err
	}

	// A done next or throw leaves the value here.
	for _, d := range dones {
		c.patch(d)
	}
	return nil
}

// emitAwaitIf emits an await in an async function.
func (c *bytecodeCompiler) emitAwaitIf(isAsync bool) {
	if isAsync {
		c.emit(Op{Code: OpAwait})
	}
}

// patchMissing points target B of the OpDelegateCall or OpAsyncClose at at,
// taken when the method is missing, to the current offset.
func (c *bytecodeCompiler) patchMissing(at int) {
	c.cur().code[at].B = c.here()
}

// emitCloseIter closes the iterator in slot on a normal completion; an async
// close awaits the return method's result and checks it is an object, and
// skips both when there is none.
func (c *bytecodeCompiler) emitCloseIter(slot uint32, isAsync bool) {
	// Close synchronously, or await the result and check it.
	if !isAsync {
		c.emit(Op{Code: OpIterClose, A: slot})
		return
	}
	skip := c.emit(Op{Code: OpAsyncClose, A: slot})
	c.emit(Op{Code: OpAwait})
	c.emit(Op{Code: OpCheckObject})
	c.emit(Op{Code: OpPop})
	c.patchMissing(skip)
}

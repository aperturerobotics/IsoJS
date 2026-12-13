package run

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Stack budget constants governing inline vs bounded compilation.
const (
	CompileStackPerLevel = 1 << 10
	RunStackBudget       = 512 << 10
	ThreadStackBase      = 256 << 10
	MaxCompileLevels     = 1 << 16
	compileNestedBase    = 64 << 10
)

// Binary module serialization header constants.
const (
	psbcMagic   = "PSBC"
	psbcVersion = uint32(1)
	// Cap decoded table counts so malformed inputs cannot trigger excessive allocations.
	maxDecodedStrings = 1 << 20
	maxDecodedProtos  = 1 << 16
	maxDecodedOps     = 1 << 20
	// Minimum encoded sizes used to bound decoded counts by the remaining payload.
	minStringBytes   = 4                             // uint32 length prefix
	globalAtomBytes  = 4                             // uint32 atom
	protoHeaderBytes = 4 + 2 + 2 + 2 + 4 + 1 + 2 + 4 // name, nparams, length, nlocals, sourceTag, class, flags, opCount
)

// DecodeError reports a corrupt, truncated, or incompatible serialized module blob.
type DecodeError struct {
	Message string
}

// Error implements the error interface for DecodeError.
func (e *DecodeError) Error() string {
	return e.Message
}

// Compiled holds an immutable, reusable compiled program ready to run across goroutines.
type Compiled struct {
	code       string
	program    *Program
	atoms      *Strings
	typescript bool
	lineOffset uint32
}

// Code returns the program's source text.
func (c *Compiled) Code() string {
	return c.code
}

// IsTypeScript reports whether the program was compiled in erasable TypeScript mode.
func (c *Compiled) IsTypeScript() bool {
	return c.typescript
}

// LineOffset returns the number of prepended wrapper lines subtracted from reported locations.
func (c *Compiled) LineOffset() uint32 {
	return c.lineOffset
}

// String formats a compact debug representation of the compiled program.
func (c *Compiled) String() string {
	return fmt.Sprintf("Compiled{bytes: %d}", len(c.code))
}

// CodeKind discriminates between raw source text and a precompiled program.
type CodeKind uint8

const (
	CodeKindSource CodeKind = iota
	CodeKindCompiled
)

// Code represents a program to run: either source text or a Compiled artifact.
type Code struct {
	Kind     CodeKind
	Source   string
	Compiled *Compiled
}

// SourceCode wraps raw source text as a Code input.
func SourceCode(src string) Code {
	return Code{Kind: CodeKindSource, Source: src}
}

// CompiledCode wraps a precompiled program as a Code input.
func CompiledCode(c *Compiled) Code {
	return Code{Kind: CodeKindCompiled, Compiled: c}
}

// CompiledModule holds an immutable compiled named module safe for concurrent reuse.
type CompiledModule struct {
	source  *ModuleSource
	program *Program
	atoms   ModuleStrings
}

// Name returns the module's name shown in stack traces.
func (m *CompiledModule) Name() string {
	return m.source.Name
}

// Code returns the module's source text.
func (m *CompiledModule) Code() string {
	return m.source.Code
}

// IsTypeScript reports whether the module was compiled in erasable TypeScript mode.
func (m *CompiledModule) IsTypeScript() bool {
	return m.source.TypeScript
}

// LineOffset returns the number of prepended wrapper lines subtracted from reported locations.
func (m *CompiledModule) LineOffset() uint32 {
	return m.source.LineOffset
}

// String formats a compact debug representation of the compiled module.
func (m *CompiledModule) String() string {
	return fmt.Sprintf("CompiledModule{name: %q, bytes: %d}", m.source.Name, len(m.source.Code))
}

// ToBytes encodes the compiled module into a versioned, checksummed binary representation.
func (m *CompiledModule) ToBytes() []byte {
	// Encode module source metadata into the payload buffer.
	var payload bytes.Buffer
	writeString(&payload, m.source.Name)
	writeString(&payload, m.source.Code)
	writeBool(&payload, m.source.TypeScript)
	_ = binary.Write(&payload, binary.LittleEndian, m.source.LineOffset)

	// Encode interned module strings.
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(m.atoms.Entries)))
	for _, s := range m.atoms.Entries {
		writeString(&payload, s)
	}

	// Encode program entry, globals, and prototypes.
	_ = binary.Write(&payload, binary.LittleEndian, uint32(m.program.Entry))
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(m.program.Globals)))
	for _, g := range m.program.Globals {
		_ = binary.Write(&payload, binary.LittleEndian, uint32(g))
	}
	_ = binary.Write(&payload, binary.LittleEndian, uint32(len(m.program.Protos)))
	for _, pr := range m.program.Protos {
		writeProto(&payload, pr)
	}

	// Prefix header: magic(4) + version(4) + fnv64(8) + payload.
	h := fnv.New64a()
	_, _ = h.Write(payload.Bytes())
	sum := h.Sum64()

	var out bytes.Buffer
	out.Grow(16 + payload.Len())
	out.WriteString(psbcMagic)
	_ = binary.Write(&out, binary.LittleEndian, psbcVersion)
	_ = binary.Write(&out, binary.LittleEndian, sum)
	out.Write(payload.Bytes())
	return out.Bytes()
}

// CompiledModuleFromBytes decodes and validates a binary blob produced by ToBytes.
func CompiledModuleFromBytes(data []byte) (*CompiledModule, error) {
	// Verify header magic, format version, and 64-bit FNV payload checksum.
	if len(data) < 16 {
		return nil, &DecodeError{Message: "truncated module header"}
	}
	if string(data[:4]) != psbcMagic {
		return nil, &DecodeError{Message: "invalid module magic"}
	}
	ver := binary.LittleEndian.Uint32(data[4:8])
	if ver != psbcVersion {
		return nil, &DecodeError{Message: fmt.Sprintf("unsupported module version %d", ver)}
	}

	wantSum := binary.LittleEndian.Uint64(data[8:16])
	payload := data[16:]
	h := fnv.New64a()
	_, _ = h.Write(payload)
	if h.Sum64() != wantSum {
		return nil, &DecodeError{Message: "module checksum mismatch"}
	}

	// Decode and structurally validate source metadata, strings, and prototypes.
	r := bytes.NewReader(payload)
	name, err := readString(r)
	if err != nil {
		return nil, err
	}
	code, err := readString(r)
	if err != nil {
		return nil, err
	}
	ts, err := readBool(r)
	if err != nil {
		return nil, err
	}

	var lineOffset uint32
	if err := binary.Read(r, binary.LittleEndian, &lineOffset); err != nil {
		return nil, &DecodeError{Message: "truncated line offset"}
	}

	entries, err := readStringTable(r)
	if err != nil {
		return nil, err
	}
	prog, err := readProgram(r, code)
	if err != nil {
		return nil, err
	}
	if r.Len() != 0 {
		return nil, &DecodeError{Message: "trailing bytes in module payload"}
	}

	return &CompiledModule{
		source: &ModuleSource{
			Name:       name,
			Code:       code,
			TypeScript: ts,
			LineOffset: lineOffset,
		},
		program: prog,
		atoms:   ModuleStrings{Entries: entries},
	}, nil
}

func writeString(b *bytes.Buffer, s string) {
	_ = binary.Write(b, binary.LittleEndian, uint32(len(s)))
	b.WriteString(s)
}

func writeBool(b *bytes.Buffer, v bool) {
	if v {
		b.WriteByte(1)
	} else {
		b.WriteByte(0)
	}
}

func writeProto(b *bytes.Buffer, pr *FuncProto) {
	// Serialize prototype flags, counters, and opcode slice.
	var flags uint16
	if pr.IsAsync {
		flags |= 1 << 0
	}
	if pr.IsGenerator {
		flags |= 1 << 1
	}
	if pr.IsArrow {
		flags |= 1 << 2
	}
	if pr.IsProgram {
		flags |= 1 << 3
	}
	if pr.IsModuleEntry {
		flags |= 1 << 4
	}

	if pr.Home {
		flags |= 1 << 5
	}
	if pr.NeedsExtra {
		flags |= 1 << 6
	}
	if pr.Implicit {
		flags |= 1 << 7
	}

	_ = binary.Write(b, binary.LittleEndian, uint32(pr.Name))
	_ = binary.Write(b, binary.LittleEndian, pr.NParams)
	_ = binary.Write(b, binary.LittleEndian, pr.Length)
	_ = binary.Write(b, binary.LittleEndian, pr.NLocals)
	_ = binary.Write(b, binary.LittleEndian, pr.SourceTag)
	_ = binary.Write(b, binary.LittleEndian, pr.Class)

	_ = binary.Write(b, binary.LittleEndian, flags)
	_ = binary.Write(b, binary.LittleEndian, uint32(len(pr.Code)))
	for _, op := range pr.Code {
		b.WriteByte(byte(op))
	}
}

func readString(r *bytes.Reader) (string, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return "", &DecodeError{Message: "truncated string length"}
	}
	if uint64(n) > uint64(r.Len()) {
		return "", &DecodeError{Message: "string length exceeds remaining payload"}
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", &DecodeError{Message: "truncated string body"}
	}
	return string(buf), nil
}

func readBool(r *bytes.Reader) (bool, error) {
	b, err := r.ReadByte()
	if err != nil {
		return false, &DecodeError{Message: "truncated bool"}
	}
	if b > 1 {
		return false, &DecodeError{Message: "invalid bool byte"}
	}
	return b == 1, nil
}

func readStringTable(r *bytes.Reader) ([]string, error) {
	// Read count and validate against cap before allocating the table.
	var count uint32
	if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
		return nil, &DecodeError{Message: "truncated string table count"}
	}
	if count > maxDecodedStrings || uint64(count)*minStringBytes > uint64(r.Len()) {
		return nil, &DecodeError{Message: "string table count exceeds limit"}
	}
	entries := make([]string, count)
	for i := range entries {
		s, err := readString(r)
		if err != nil {
			return nil, err
		}
		entries[i] = s
	}
	return entries, nil
}

func readProgram(r *bytes.Reader, code string) (*Program, error) {
	// Decode entry index, global atoms, and function prototypes with bounds checks.
	var entry uint32
	if err := binary.Read(r, binary.LittleEndian, &entry); err != nil {
		return nil, &DecodeError{Message: "truncated entry index"}
	}
	var globCount uint32
	if err := binary.Read(r, binary.LittleEndian, &globCount); err != nil {
		return nil, &DecodeError{Message: "truncated global count"}
	}
	if globCount > maxDecodedStrings || uint64(globCount)*globalAtomBytes > uint64(r.Len()) {
		return nil, &DecodeError{Message: "global count exceeds limit"}
	}
	globals := make([]Atom, globCount)
	for i := range globals {
		var a uint32
		if err := binary.Read(r, binary.LittleEndian, &a); err != nil {
			return nil, &DecodeError{Message: "truncated global atom"}
		}
		globals[i] = Atom(a)
	}

	var protoCount uint32
	if err := binary.Read(r, binary.LittleEndian, &protoCount); err != nil {
		return nil, &DecodeError{Message: "truncated proto count"}
	}
	if protoCount > maxDecodedProtos || uint64(protoCount)*protoHeaderBytes > uint64(r.Len()) {
		return nil, &DecodeError{Message: "proto count exceeds limit"}
	}
	protos := make([]*FuncProto, protoCount)
	for i := range protos {
		pr, err := readProto(r)
		if err != nil {
			return nil, err
		}
		protos[i] = pr
	}
	if protoCount > 0 && entry >= protoCount {
		return nil, &DecodeError{Message: "entry index out of range"}
	}
	return &Program{
		Protos:  protos,
		Globals: globals,
		Entry:   int(entry),
		Source:  code,
	}, nil
}

func readProto(r *bytes.Reader) (*FuncProto, error) {
	// Read fixed header fields followed by the opcode byte stream.
	var name, sourceTag, opCount uint32
	var nparams, length, nlocals, flags uint16
	var classFlag uint8
	if err := binary.Read(r, binary.LittleEndian, &name); err != nil {
		return nil, &DecodeError{Message: "truncated proto name"}
	}
	if err := binary.Read(r, binary.LittleEndian, &nparams); err != nil {
		return nil, &DecodeError{Message: "truncated proto nparams"}
	}
	if err := binary.Read(r, binary.LittleEndian, &length); err != nil {
		return nil, &DecodeError{Message: "truncated proto length"}
	}
	if err := binary.Read(r, binary.LittleEndian, &nlocals); err != nil {
		return nil, &DecodeError{Message: "truncated proto nlocals"}
	}

	if err := binary.Read(r, binary.LittleEndian, &sourceTag); err != nil {
		return nil, &DecodeError{Message: "truncated proto sourceTag"}
	}
	if err := binary.Read(r, binary.LittleEndian, &classFlag); err != nil {
		return nil, &DecodeError{Message: "truncated proto class"}
	}
	if err := binary.Read(r, binary.LittleEndian, &flags); err != nil {
		return nil, &DecodeError{Message: "truncated proto flags"}
	}
	if err := binary.Read(r, binary.LittleEndian, &opCount); err != nil {
		return nil, &DecodeError{Message: "truncated proto opCount"}
	}
	if opCount > maxDecodedOps || uint64(opCount) > uint64(r.Len()) {
		return nil, &DecodeError{Message: "proto opcode count exceeds bounds"}
	}

	rawOps := make([]byte, opCount)
	if _, err := io.ReadFull(r, rawOps); err != nil {
		return nil, &DecodeError{Message: "truncated proto opcodes"}
	}
	ops := make([]Op, opCount)
	for i, b := range rawOps {
		ops[i] = Op(b)
	}
	return &FuncProto{
		Code:          ops,
		Meta:          EmptyProtoMeta(),
		Name:          Atom(name),
		NParams:       nparams,
		Length:        length,
		NLocals:       nlocals,
		SourceTag:     sourceTag,
		Class:         classFlag,
		IsAsync:       flags&(1<<0) != 0,
		IsGenerator:   flags&(1<<1) != 0,
		IsArrow:       flags&(1<<2) != 0,
		IsProgram:     flags&(1<<3) != 0,
		IsModuleEntry: flags&(1<<4) != 0,
		Home:          flags&(1<<5) != 0,
		NeedsExtra:    flags&(1<<6) != 0,
		Implicit:      flags&(1<<7) != 0,
	}, nil
}

// CompileProgram parses and compiles a program, returning a Diagnostic on failure.
func CompileProgram(
	code string,
	typescript bool,
	lineOffset uint32,
	maxSourceBytes int,
	stackBudget int,
) (*Compiled, *Diagnostic) {
	// Compile using a fresh string table and wrap any CompileError with source location.
	atoms := FreshStrings()
	prog, cerr := compileWithBudget(code, typescript, atoms, maxSourceBytes, stackBudget, false, nil)
	if cerr != nil {
		d := compileDiagnostic(code, "", lineOffset, cerr)
		return nil, &d
	}
	return &Compiled{
		code:       code,
		program:    prog,
		atoms:      atoms,
		typescript: typescript,
		lineOffset: lineOffset,
	}, nil
}

// CompileModule parses and compiles a synchronous named module once.
func CompileModule(
	code string,
	name string,
	typescript bool,
	lineOffset uint32,
	maxSourceBytes int,
) (*CompiledModule, *Diagnostic) {
	return compileModuleIn(code, name, typescript, lineOffset, maxSourceBytes, RunStackBudget)
}

func compileModuleIn(
	code string,
	name string,
	typescript bool,
	lineOffset uint32,
	maxSourceBytes int,
	stackBudget int,
) (*CompiledModule, *Diagnostic) {
	// Compile with syncModule enabled and tag diagnostics with the module name.
	atoms := FreshStrings()
	prog, cerr := compileWithBudget(code, typescript, atoms, maxSourceBytes, stackBudget, true, nil)
	if cerr != nil {
		d := compileDiagnostic(code, name, lineOffset, cerr)
		return nil, &d
	}
	return &CompiledModule{
		source: &ModuleSource{
			Name:       name,
			Code:       code,
			TypeScript: typescript,
			LineOffset: lineOffset,
		},
		program: prog,
		atoms:   ModuleStringsFromStrings(atoms),
	}, nil
}

// Compile parses and compiles code using the default run stack budget.
func Compile(
	code string,
	typescript bool,
	atoms *Strings,
	maxSourceBytes int,
) (*Program, *CompileError) {
	return compileWithBudget(code, typescript, atoms, maxSourceBytes, RunStackBudget, false, nil)
}

func compileWithBudget(
	code string,
	typescript bool,
	atoms *Strings,
	maxSourceBytes int,
	budget int,
	syncModule bool,
	hook func(code string, typescript bool, atoms *Strings, syncModule bool) (*Program, *CompileError),
) (*Program, *CompileError) {
	// Enforce maximum source size before scanning or parsing.
	if len(code) > maxSourceBytes {
		return nil, &CompileError{
			Kind:    DiagParseError,
			Message: fmt.Sprintf("Program is larger than %d bytes.", maxSourceBytes),
		}
	}

	// Check syntactic nesting depth against inline and maximum compile limits.
	headroom := 0
	if budget < RunStackBudget {
		headroom = compileNestedBase
	}
	inlineBudget := 0
	if budget > headroom {
		inlineBudget = budget - headroom
	}
	// Compare in levels rather than bytes so large sources cannot overflow the products.
	if len(code) > inlineBudget/CompileStackPerLevel && NestingBound(code, typescript) > MaxCompileLevels {
		return nil, &CompileError{
			Kind:    DiagParseError,
			Message: "SyntaxError: Program is nested too deeply to compile.",
		}
	}

	if hook != nil {
		return hook(code, typescript, atoms, syncModule)
	}
	return DefaultCompiler(code, typescript, atoms, syncModule)
}

func compileDiagnostic(code string, name string, lineOffset uint32, e *CompileError) Diagnostic {
	// Map byte offset to 1-based line/column and append the synthetic stack frame line.
	var loc *Location
	if e.Offset != nil {
		l := LineColWithOffset(code, *e.Offset, lineOffset)
		loc = &l
	}
	file := "<program>"
	if name != "" {
		file = name
	}
	msg := e.Message + frameLineFor(file, loc)
	return Diagnostic{
		Kind:     e.Kind,
		Message:  HostStringFromRunText(msg),
		Location: loc,
	}
}

// Execute compiles and runs code in rt, recovering any internal panic as an ExecutionFailure.
func Execute(rt *Runtime, code Code, options *ProgramOptions) (out Outcome) {
	defer func() {
		if r := recover(); r != nil {
			out = internalError()
		}
	}()
	running, failOut := Start(rt, code, options)
	if failOut != nil {
		return *failOut
	}
	res, err := running.Run()
	if err != nil {
		return failed(makeDiagnostic(DiagExecutionFailure, err.Error()))
	}
	return res
}

func internalDiagnostic() Diagnostic {
	return Diagnostic{
		Kind:    DiagExecutionFailure,
		Message: HostString("Internal interpreter error."),
	}
}

func internalError() Outcome {
	return failed(internalDiagnostic())
}

func failed(err Diagnostic) Outcome {
	return Outcome{
		Err:      &err,
		Metadata: NullData(),
	}
}

func makeDiagnostic(kind DiagnosticKind, msg string) Diagnostic {
	return Diagnostic{
		Kind:    kind,
		Message: HostStringFromRunText(msg),
	}
}

func initBootVM(
	host *RunHost,
	limits Limits,
	boot *BootImage,
	program *Program,
	programAtoms *Strings,
) (*VM, int) {
	// Start from a clone of the boot image's string table and prototypes.
	atoms := FreshStrings()
	if boot.Atoms != nil {
		atoms = boot.Atoms.Clone()
	}
	vm := NewVM(host, limits, atoms)
	vm.Protos = append([]*FuncProto(nil), boot.Protos...)

	// Define each host global referenced by the boot image or program exactly once.
	seen := make(map[string]struct{}, len(boot.GlobalNames)+len(program.Globals))
	for _, a := range boot.GlobalNames {
		name := vm.Atoms.Text(a)
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			vm.DefineHostGlobalByName(name)
		}
	}
	for _, a := range program.Globals {
		name := programAtoms.AtomText(a)
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			vm.DefineHostGlobalByName(name)
		}
	}

	entryProto, _ := vm.AppendProgramAfterBoot(program, programAtoms)
	return vm, entryProto
}

// Start compiles code (if not already compiled) and constructs a Running VM instance,
// or returns a failed Outcome when compilation or boot setup fails.
func Start(rt *Runtime, code Code, options *ProgramOptions) (*Running, *Outcome) {
	if options == nil {
		options = &ProgramOptions{}
	}
	setup := rt.Setup()

	// Resolve source, bytecode, atoms, and metadata from either Compiled or raw source.
	var src string
	var prog *Program
	var atoms *Strings
	var ts bool
	var lineOffset uint32
	if code.Kind == CodeKindCompiled && code.Compiled != nil {
		src = code.Compiled.code
		prog = code.Compiled.program.Clone()
		atoms = code.Compiled.atoms.Clone()
		ts = code.Compiled.typescript
		lineOffset = code.Compiled.lineOffset
	} else {
		src = code.Source
		atoms = FreshStrings()
		ts = options.TypeScript
		var cerr *CompileError
		prog, cerr = compileWithBudget(
			src,
			ts,
			atoms,
			setup.Limits.SourceLimit(),
			setup.CompileStackBytes,
			false,
			setup.Compiler,
		)
		if cerr != nil {
			out := failed(compileDiagnostic(src, "", 0, cerr))
			return nil, &out
		}
	}

	// Build host context and initialize either from a boot image or a fresh VM.
	run := NewRun(options.RunID, NullData())
	globals := setup.GlobalsFor(run)
	if setup.BootErr != nil {
		out := failed(*setup.BootErr)
		return nil, &out
	}
	if setup.Boot != nil {
		host := newSetupHost(setup, globals, run, setup.Boot)
		vm, entryProto := initBootVM(host, setup.Limits, setup.Boot, prog, atoms)
		configureVMRun(vm, setup, options, src, lineOffset)
		r := NewRunningWithEntry(vm, src, entryProto, ts)
		r.runHook = setup.RunHook
		return r, nil
	}

	host := newSetupHost(setup, globals, run, nil)
	vm := NewVM(host, setup.Limits, atoms)
	vm.InstallHostGlobals(prog.Globals)
	configureVMRun(vm, setup, options, src, lineOffset)
	vm.Load(prog)
	r := NewRunning(vm, src, ts)
	r.runHook = setup.RunHook
	return r, nil
}

// newSetupHost builds the host side of run from setup: its modules, providers, scope ids, and boot image.
func newSetupHost(setup *RuntimeSetup, globals map[string]Value, run *Run, boot *BootImage) *RunHost {
	host := NewRunHost(globals, setup.Modules, setup.Translate, run)
	host.SetProviders(setup.Clock, setup.Random)
	host.SetExtra(setup.ScopeIDs, boot)
	return host
}

func configureVMRun(vm *VM, setup *RuntimeSetup, options *ProgramOptions, src string, lineOffset uint32) {
	// Record snapshot baseline and apply bindings (host globals take precedence over bindings).
	vm.SnapshotBase = SnapshotBase{HeapLen: len(vm.Heap), AtomLen: vm.Atoms.Len()}
	for _, b := range options.Bindings {
		name := b.Name.ToRunText()
		if vm.HasHostGlobal(name) {
			continue
		}
		val := vm.FromData(b.Value)
		a := vm.Atoms.Intern(name)
		vm.GlobalMap[a] = val
	}
	vm.LineOffset = lineOffset
	vm.Code = src
	if setup.ProgramLines != nil {
		rng := programRange(src, *setup.ProgramLines)
		vm.ProgramRange = &rng
	}
	vm.Locale = setup.Locale
}

// Resumed bundles a newly initialized Running instance with its verified bytecode hash.
type Resumed struct {
	Running  *Running
	Bytecode string
}

// StartForResume recompiles saved source and prepares a VM to restore a suspended snapshot.
func StartForResume(rt *Runtime, restored Restored) (*Resumed, error) {
	setup := rt.Setup()
	atoms := FreshStrings()
	prog, cerr := compileWithBudget(
		restored.Code,
		restored.TypeScript,
		atoms,
		len(restored.Code),
		setup.CompileStackBytes,
		false,
		setup.Compiler,
	)
	if cerr != nil {
		return nil, NewSnapshotError("Source main does not compile in this build, so it can't resume.")
	}

	// Verify boot state and ensure host globals match the runtime that created the snapshot.
	bytecode := BytecodeHash(prog)
	if setup.BootErr != nil {
		return nil, NewSnapshotError(fmt.Sprintf("Boot module failed: %s", setup.BootErr.Message))
	}
	run := NewRun(restored.RunID, restored.Metadata)
	globals := setup.GlobalsFor(run)
	var bootDigest *string
	if setup.Boot != nil {
		bootDigest = &setup.Boot.Digest
	}
	if HostsIDWith(globals, setup.ScopeIDs, bootDigest) != restored.Hosts {
		return nil, NewSnapshotError("This state was saved by a runtime with other host globals; resume it with the same ones.")
	}

	// Construct the VM with restored step budget and limits.
	if setup.Boot != nil {
		host := newSetupHost(setup, globals, run, setup.Boot)
		vm, entryProto := initBootVM(host, restored.Limits, setup.Boot, prog, atoms)
		vm.Host.Meter.Steps = restored.Steps
		configureVMRun(vm, setup, &ProgramOptions{}, restored.Code, restored.LineOffset)
		r := NewRunningWithEntry(vm, restored.Code, entryProto, restored.TypeScript)
		r.runHook = setup.RunHook
		return &Resumed{Running: r, Bytecode: bytecode}, nil
	}

	host := newSetupHost(setup, globals, run, nil)
	vm := NewVM(host, restored.Limits, atoms)
	vm.Host.Meter.Steps = restored.Steps
	vm.InstallHostGlobals(prog.Globals)
	configureVMRun(vm, setup, &ProgramOptions{}, restored.Code, restored.LineOffset)
	vm.Load(prog)
	r := NewRunning(vm, restored.Code, restored.TypeScript)
	r.runHook = setup.RunHook
	return &Resumed{Running: r, Bytecode: bytecode}, nil
}

// FailedInterrupted returns the Outcome reported when a run is interrupted by the host.
func FailedInterrupted() Outcome {
	return failed(makeDiagnostic(DiagExecutionFailure, ErrInterrupted.Error()))
}

// FailedSuspended returns the Outcome reported when a non-resumable run hits a suspension.
func FailedSuspended() Outcome {
	return failed(makeDiagnostic(
		DiagExecutionFailure,
		"The run was suspended; run it with run_resumable to get its state.",
	))
}

// CallMain invokes the program's entry prototype closure on vm.
func CallMain(vm *VM, entry int) {
	// Wrap the entry FuncProto in a Closure and invoke it in resumable mode.
	var proto *FuncProto
	if entry >= 0 && entry < len(vm.Protos) {
		proto = vm.Protos[entry]
	}
	fp := vm.Realm.FunctionProto
	mainID := vm.Alloc(&Obj{
		Proto: &fp,
		Kind:  KindClosure,
		Closure: &Closure{
			Proto:  proto,
			This:   UndefValue(),
			Home:   UndefValue(),
			Fields: UndefValue(),
		},
	})
	vm.ResumableRun = true
	val, err := vm.Call(ObjValue(mainID), UndefValue(), nil)
	vm.ResumableRun = false
	if err != nil {
		if vm.OutcomeVal == nil && vm.OutcomeErr == nil {
			if ev, ok := UnwrapVMError(err); ok {
				vm.OutcomeErr = &ev
			} else {
				e := vm.TypeError(err.Error())
				vm.OutcomeErr = &e
			}
		}
		return
	}
	if vm.OutcomeVal == nil && vm.OutcomeErr == nil {
		vm.OutcomeVal = &val
	}
}

// Finish clears any leftover host tasks and extracts the final Outcome of r.
func Finish(r *Running) Outcome {
	r.VM.Host.Tasks = nil
	return RunOutcome(r.VM, r.Code)
}

// RunOutcome extracts the final result, warnings, logs, and metadata from vm,
// enforcing any configured output byte budget.
func RunOutcome(vm *VM, code string) Outcome {
	// Resolve fatal errors, completion value conversion, or uncaught exceptions.
	var result *Data
	var errDiag *Diagnostic
	switch {
	case vm.Fatal != nil:
		d := makeDiagnostic(vm.Fatal.Kind, vm.Fatal.Message)
		errDiag = &d
	case vm.OutcomeVal != nil:
		val := *vm.OutcomeVal
		vm.OutcomeVal = nil
		if vm.ResultData != nil {
			d := *vm.ResultData
			vm.ResultData = nil
			result = &d
		} else {
			d, err := vm.ToData(val)
			if err != nil {
				ev, _ := UnwrapVMError(err)
				diag := diagnose(vm, ev, code)
				errDiag = &diag
			} else {
				result = &d
			}
		}
	case vm.OutcomeErr != nil:
		ev := *vm.OutcomeErr
		vm.OutcomeErr = nil
		diag := diagnose(vm, ev, code)
		errDiag = &diag
	default:
		d := makeDiagnostic(DiagExecutionFailure, "The program did not finish.")
		errDiag = &d
	}

	// Re-check fatal error after value conversion, then collect warnings and logs.
	if vm.Fatal != nil && errDiag == nil {
		d := makeDiagnostic(vm.Fatal.Kind, vm.Fatal.Message)
		errDiag = &d
		result = nil
	}
	var warns []Diagnostic
	if errDiag == nil {
		warns = collectWarnings(vm, code)
	}
	rawLogs, dropped := vm.TakeLogs()
	logs := make([]HostString, len(rawLogs))
	for i, l := range rawLogs {
		logs[i] = HostStringFromRunText(l)
	}
	out := Outcome{
		Result:   result,
		Err:      errDiag,
		Warnings: warns,
		Logs:     logs,
		Metadata: vm.Host.Run.Metadata(),
	}
	return boundOutput(out, vm.Limits.MaxOutputBytes, dropped)
}

func collectWarnings(vm *VM, code string) []Diagnostic {
	// Settle any pending non-interrupted inbox items before gathering unhandled rejections.
	for len(vm.Inbox) > 0 {
		item := vm.Inbox[0]
		vm.Inbox = vm.Inbox[1:]
		if item.Settlement.Kind != SettleInterrupted {
			vm.SettlePromise(item.Promise, item.Settlement)
		}
	}
	unhandled := vm.Host.Unhandled
	vm.Host.Unhandled = nil
	sort.Slice(unhandled, func(i, j int) bool {
		return unhandled[i].Promise < unhandled[j].Promise
	})

	warns := make([]Diagnostic, 0, len(unhandled))
	for _, u := range unhandled {
		vm.ThrownVal = nil
		vm.ThrownInfo = nil
		if int(u.Promise) < len(vm.Heap) && vm.Heap[u.Promise].Promise != nil && vm.Heap[u.Promise].Promise.Thrown != nil {
			r := u.Reason
			t := *vm.Heap[u.Promise].Promise.Thrown
			vm.ThrownVal = &r
			vm.ThrownInfo = &t
		}
		warns = append(warns, diagnoseWith(
			vm,
			u.Reason,
			code,
			"Unhandled rejection from an un-awaited promise: ",
		))
	}
	return warns
}

func diagnosticJSON(d Diagnostic) string {
	// Serialize diagnostic fields in canonical wire order for output budget accounting.
	fields := []DataField{
		{Key: HostString("kind"), Value: StringData(HostString(d.Kind.Name()))},
		{Key: HostString("message"), Value: StringData(d.Message)},
	}
	if d.Location != nil {
		fields = append(fields, DataField{
			Key: HostString("location"),
			Value: ObjectData([]DataField{
				{Key: HostString("line"), Value: NumberData(float64(d.Location.Line))},
				{Key: HostString("column"), Value: NumberData(float64(d.Location.Column))},
			}),
		})
	}
	if len(d.Suggestions) > 0 {
		items := make([]Data, len(d.Suggestions))
		for i, s := range d.Suggestions {
			items[i] = StringData(s)
		}
		fields = append(fields, DataField{
			Key:   HostString("suggestions"),
			Value: ArrayData(items),
		})
	}
	return ObjectData(fields).ToJSONString()
}

func diagnose(vm *VM, e Value, code string) Diagnostic {
	return diagnoseWith(vm, e, code, "")
}

func diagnoseWith(vm *VM, e Value, code string, prefix string) Diagnostic {
	kind, msg, loc, suggestions := diagnoseText(vm, e, code)
	return Diagnostic{
		Kind:        kind,
		Message:     HostStringFromRunText(prefix + msg),
		Location:    loc,
		Suggestions: suggestions,
	}
}

func diagnoseText(vm *VM, e Value, code string) (DiagnosticKind, string, *Location, []HostString) {
	// Match the last recorded throw site when it corresponds to this thrown value.
	var thrown Thrown
	if vm.ThrownVal != nil && vm.ThrownInfo != nil && SameValue(*vm.ThrownVal, e) {
		thrown = *vm.ThrownInfo
	}

	if id, ok := e.AsObj(); ok && int(id) < len(vm.Heap) && vm.Heap[id].Kind == KindError {
		if vm.Heap[id].ErrFailure != nil {
			return diagnoseStructuredError(vm, id, vm.Heap[id].ErrFailure, code)
		}
		return diagnoseErrorObj(vm, id, thrown, code)
	}

	// Format non-Error thrown values without leaking runtime references or exceeding string limits.
	var text string
	if vm.HoldsRuntimeReference(e) {
		text = "a non-data value"
	} else {
		text = vm.FormatValue(e)
		if textTooLong(text) {
			return DiagExecutionFailure, "RangeError: Invalid string length", nil, nil
		}
	}
	file, srcCode, lineOffset := resolveSource(vm, thrown.Source, code)
	var loc *Location
	if thrown.Offset != nil {
		l := LineColWithOffset(srcCode, *thrown.Offset, lineOffset)
		loc = &l
	}
	trace := frameLineFor(file, loc)
	if thrown.Trace != nil {
		trace = *thrown.Trace
	}
	return DiagExecutionFailure, "Uncaught " + text + trace, loc, nil
}

func diagnoseStructuredError(vm *VM, id ID, f *ErrorFailure, code string) (DiagnosticKind, string, *Location, []HostString) {
	// Format a structured VM or host ErrorFailure with its location, trace, and suggestions.
	file, srcCode, lineOffset := resolveSource(vm, f.Source, code)
	var loc *Location
	if f.Offset != nil {
		l := LineColWithOffset(srcCode, *f.Offset, lineOffset)
		loc = &l
	}
	trace := frameLineFor(file, loc)
	if f.Trace != nil {
		trace = *f.Trace
	}

	var msg string
	switch {
	case f.Host && f.Message == "":
		msg = "Error" + trace
	case f.Host:
		msg = fmt.Sprintf("Error: %s%s", f.Message, trace)
	case f.Kind == DiagExecutionFailure || f.Kind == DiagInvalidDataValue || f.Kind == DiagUnsupportedSyntax:
		name, _ := vm.ErrorParts(id)
		msg = fmt.Sprintf("%s: %s%s", name, f.Message, trace)
	default:
		msg = f.Message
	}
	suggestions := append([]HostString(nil), vm.Host.Suggestions[id]...)
	return f.Kind, msg, loc, suggestions
}

func diagnoseErrorObj(vm *VM, id ID, thrown Thrown, code string) (DiagnosticKind, string, *Location, []HostString) {
	// Resolve pending stack without running program getters, falling back to ErrorToString.
	sk := vm.Names.Stack
	pending := false
	if p := vm.Heap[id].Props.Prop(sk); p != nil && p.Flags&PropPendingStack != 0 {
		pending = true
	}
	var stack Value
	if pending {
		stack = vm.FixStack(id, sk)
	} else {
		stack = vm.Peek(id, sk)
	}

	text := vm.ErrorToString(id)
	if stack.Kind == ValStr && vm.Text(stack.Str) != "" {
		text = vm.Text(stack.Str)
	}
	if loc, found := firstFrame(text, vm.ModuleSources); found {
		return DiagExecutionFailure, text, loc, nil
	}

	file, srcCode, lineOffset := resolveSource(vm, thrown.Source, code)
	var loc *Location
	if thrown.Offset != nil {
		l := LineColWithOffset(srcCode, *thrown.Offset, lineOffset)
		loc = &l
	}
	return DiagExecutionFailure, text + frameLineFor(file, loc), loc, nil
}

func resolveSource(vm *VM, source uint32, code string) (string, string, uint32) {
	if source == 0 {
		return "<program>", code, vm.LineOffset
	}
	return vm.SourceInfo(source)
}

func frameLineFor(file string, loc *Location) string {
	if loc == nil {
		return ""
	}
	return fmt.Sprintf("\n    at %s:%d:%d", file, loc.Line, loc.Column)
}

// firstFrame scans stack text for the first frame naming "<program>" or a loaded module.
// Returns (loc, true) when a matching frame line is found (loc may be nil if coordinates are invalid).
func firstFrame(text string, modules []*ModuleSource) (*Location, bool) {
	// Split on ECMAScript line terminators (\n, \r, U+2028, U+2029).
	lines := splitJSLineTerminators(text)
	for _, line := range lines {
		rest, ok := strings.CutPrefix(line, "    at ")
		if !ok {
			continue
		}
		rest = strings.TrimSuffix(rest, ")")
		lStr, cStr, matched := matchFrameFile(rest, "<program>")
		if !matched {
			for _, m := range modules {
				if m != nil {
					if lStr, cStr, matched = matchFrameFile(rest, m.Name); matched {
						break
					}
				}
			}
		}
		if !matched || !isASCIIDigits(lStr) || !isASCIIDigits(cStr) {
			continue
		}
		l, errL := strconv.ParseUint(lStr, 10, 32)
		c, errC := strconv.ParseUint(cStr, 10, 32)
		if errL == nil && errC == nil && l >= 1 && c >= 1 {
			loc := Location{Line: uint32(l), Column: uint32(c)}
			return &loc, true
		}
		return nil, true
	}
	return nil, false
}

func matchFrameFile(rest, file string) (string, string, bool) {
	// Match either "<file>:line:col" or "... (<file>:line:col".
	var after string
	if cut, ok := strings.CutPrefix(rest, file); ok {
		after = cut
	} else {
		at := strings.LastIndex(rest, file)
		if at <= 0 || !strings.HasSuffix(rest[:at], " (") {
			return "", "", false
		}
		after = rest[at+len(file):]
	}
	after, ok := strings.CutPrefix(after, ":")
	if !ok {
		return "", "", false
	}
	lStr, cStr, ok := strings.Cut(after, ":")
	return lStr, cStr, ok
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func splitJSLineTerminators(s string) []string {
	// Split on \n, \r, U+2028 (LINE SEPARATOR), and U+2029 (PARAGRAPH SEPARATOR).
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029' {
			out = append(out, s[start:i])
			i += size
			start = i
		} else {
			i += size
		}
	}
	out = append(out, s[start:])
	return out
}

// programRange returns the byte offset range [start, end) of 1-based lines [first, last] inclusive.
func programRange(code string, lines [2]uint32) [2]uint32 {
	startOf := func(line uint32) uint32 {
		if line <= 1 {
			return 0
		}
		need := int(line) - 1
		pos := 0
		for need > 0 {
			idx := strings.IndexByte(code[pos:], '\n')
			if idx < 0 {
				return uint32(len(code))
			}
			pos += idx + 1
			need--
		}
		return uint32(pos)
	}
	endLine := lines[1] + 1
	if lines[1] == ^uint32(0) {
		endLine = lines[1]
	}
	return [2]uint32{startOf(lines[0]), startOf(endLine)}
}

// boundOutput enforces max_output_bytes independently on result, warnings, and logs.
func boundOutput(outcome Outcome, maxBytes *int, dropped int) Outcome {
	if maxBytes == nil {
		return outcome
	}
	max := *maxBytes
	if max < 0 {
		max = 0
	}

	// Truncate JSON-serialized result on a valid UTF-8 boundary if it exceeds max.
	valueBytes := 0
	if outcome.Result != nil {
		text := outcome.Result.ToJSONString()
		valueBytes = len(text)
		if valueBytes > max {
			cut := max
			for cut > 0 && !utf8.RuneStart(text[cut]) {
				cut--
			}
			trunc := StringData(HostString(fmt.Sprintf(
				"%s [result truncated: %d bytes exceeds the %d-byte output limit; return a smaller value]",
				text[:cut],
				valueBytes,
				max,
			)))
			outcome.Result = &trunc
			outcome.Truncated = true
		}
	}

	// Warnings have their own output budget so large results cannot starve them.
	usedWarns := 0
	fitWarns := 0
	for _, w := range outcome.Warnings {
		usedWarns += len(diagnosticJSON(w)) + 1
		if usedWarns > max {
			break
		}
		fitWarns++
	}
	if fitWarns < len(outcome.Warnings) {
		omitted := len(outcome.Warnings) - fitWarns
		outcome.Warnings = append(outcome.Warnings[:fitWarns], makeDiagnostic(
			DiagTruncated,
			fmt.Sprintf("%d additional warnings omitted by the output limit.", omitted),
		))
		outcome.Truncated = true
	}

	// Logs share the remaining budget after the result bytes.
	cappedVal := valueBytes
	if cappedVal > max {
		cappedVal = max
	}
	logBudget := max - cappedVal
	usedLogs := 0
	kept := 0
	for _, line := range outcome.Logs {
		usedLogs += len(line.ToStringLossy()) + 1
		if usedLogs > logBudget {
			break
		}
		kept++
	}
	totalLogs := len(outcome.Logs) + dropped
	if kept < totalLogs {
		outcome.Logs = append(outcome.Logs[:kept], HostString(fmt.Sprintf(
			"[logs truncated: showing %d of %d lines]",
			kept,
			totalLogs,
		)))
		outcome.Truncated = true
	}
	return outcome
}

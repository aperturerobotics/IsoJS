package run

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// Identifiers, atoms, and values
// ---------------------------------------------------------------------------

// ID indexes an object in the VM heap.
type ID uint32

// Atom identifies an interned property key; atoms up to SymLast are well-known symbols.
type Atom uint32

// StrID indexes a string in the VM's string table.
type StrID uint32

// Well-known symbols occupy the lowest atoms.
const (
	SymIterator Atom = iota
	SymAsyncIterator
	SymHasInstance
	SymToPrimitive
	SymToStringTag
	// SymLast is the highest atom reserved for a well-known symbol.
	SymLast = SymToStringTag
)

// symbolDescriptions holds the description of each well-known symbol, indexed by atom.
var symbolDescriptions = [SymLast + 1]string{
	"Symbol.iterator",
	"Symbol.asyncIterator",
	"Symbol.hasInstance",
	"Symbol.toPrimitive",
	"Symbol.toStringTag",
}

// SymbolShown returns a well-known symbol as a function name shows it, e.g. "[Symbol.iterator]".
func SymbolShown(key Atom) string {
	if key > SymLast {
		return ""
	}
	return "[" + symbolDescriptions[key] + "]"
}

// ValKind discriminates the variants of Value.
type ValKind uint8

const (
	ValUndef ValKind = iota
	ValNull
	ValBool
	ValNum
	ValStr
	ValSym
	ValObj
	// ValUninit marks an uninitialized binding, an array hole, or a built-in accessor slot.
	ValUninit
)

// Value is a JavaScript value as the VM stores it.
type Value struct {
	Kind ValKind
	Bool bool
	Num  float64
	Str  StrID
	Sym  Atom
	Obj  ID
}

// UndefValue returns undefined.
func UndefValue() Value { return Value{Kind: ValUndef} }

// NullValue returns null.
func NullValue() Value { return Value{Kind: ValNull} }

// UninitValue returns the uninitialized marker.
func UninitValue() Value { return Value{Kind: ValUninit} }

// BoolValue wraps a boolean.
func BoolValue(b bool) Value { return Value{Kind: ValBool, Bool: b} }

// NumValue wraps a number.
func NumValue(n float64) Value { return Value{Kind: ValNum, Num: n} }

// ObjValue wraps an object reference.
func ObjValue(id ID) Value { return Value{Kind: ValObj, Obj: id} }

// SymValue wraps a symbol atom.
func SymValue(a Atom) Value { return Value{Kind: ValSym, Sym: a} }

// AsObj returns the object id when v is an object.
func (v Value) AsObj() (ID, bool) {
	if v.Kind == ValObj {
		return v.Obj, true
	}
	return 0, false
}

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool { return v.Kind == ValUndef || v.Kind == ValNull }

// Slot is a packed stack slot.
type Slot struct{ val Value }

// PackSlot packs a value into a stack slot.
func PackSlot(v Value) Slot { return Slot{val: v} }

// IndexSlot packs a non-negative index or count into a stack slot.
func IndexSlot(i int) Slot { return Slot{val: NumValue(float64(i))} }

// Get unpacks the slot's value.
func (s Slot) Get() Value { return s.val }

// Float returns the slot's numeric payload.
func (s Slot) Float() float64 { return s.val.Num }

// Obj returns the object id when the slot holds an object.
func (s Slot) Obj() (ID, bool) { return s.val.AsObj() }

// SameValue reports whether a and b are the same value (NaN equals NaN, +0 differs from -0).
func SameValue(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValBool:
		return a.Bool == b.Bool
	case ValNum:
		if math.IsNaN(a.Num) && math.IsNaN(b.Num) {
			return true
		}
		return a.Num == b.Num && math.Signbit(a.Num) == math.Signbit(b.Num)
	case ValStr:
		return a.Str == b.Str
	case ValSym:
		return a.Sym == b.Sym
	case ValObj:
		return a.Obj == b.Obj
	default:
		return true
	}
}

// WithoutHoles returns items with array holes read as undefined.
func WithoutHoles(items []Value) []Value {
	out := make([]Value, len(items))
	for i, v := range items {
		if v.Kind == ValUninit {
			v = UndefValue()
		}
		out[i] = v
	}
	return out
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// ThrowError carries a thrown JavaScript value through Go error returns.
type ThrowError struct {
	Value Value
}

// Error implements the error interface.
func (e *ThrowError) Error() string { return "uncaught JavaScript exception" }

// ThrowValue wraps a thrown value as an error.
func ThrowValue(v Value) error { return &ThrowError{Value: v} }

// UnwrapVMError returns the thrown value carried by err, if any.
func UnwrapVMError(err error) (Value, bool) {
	var te *ThrowError
	if errors.As(err, &te) {
		return te.Value, true
	}
	return UndefValue(), false
}

// ErrInterrupted is reported when the host interrupts a run.
var ErrInterrupted = errors.New("The run was interrupted.")

// errNoInterpreter is returned when program code must run but no interpreter is attached.
var errNoInterpreter = errors.New("no interpreter is attached to run program code")

// ---------------------------------------------------------------------------
// Strings (atom table)
// ---------------------------------------------------------------------------

// Strings interns property keys as atoms; the lowest atoms are the well-known symbols.
type Strings struct {
	texts []string
	index map[string]Atom
}

// FreshStrings returns an atom table holding only the well-known symbols.
func FreshStrings() *Strings {
	return &Strings{index: make(map[string]Atom)}
}

// Intern returns the atom for s, adding it when new.
func (s *Strings) Intern(text string) Atom {
	if a, ok := s.index[text]; ok {
		return a
	}
	a := Atom(len(s.texts)) + SymLast + 1
	s.texts = append(s.texts, text)
	s.index[text] = a
	return a
}

// InternStatic interns a constant key.
func (s *Strings) InternStatic(text string) Atom { return s.Intern(text) }

// Text returns an atom's text; a symbol reads as its description.
func (s *Strings) Text(a Atom) string {
	if a <= SymLast {
		return symbolDescriptions[a]
	}
	i := int(a - SymLast - 1)
	if i >= len(s.texts) {
		return ""
	}
	return s.texts[i]
}

// AtomText returns an atom's text.
func (s *Strings) AtomText(a Atom) string { return s.Text(a) }

// Len returns the number of atoms, symbols included.
func (s *Strings) Len() int { return len(s.texts) + int(SymLast) + 1 }

// Clone returns an independent copy of the table.
func (s *Strings) Clone() *Strings {
	c := &Strings{texts: append([]string(nil), s.texts...), index: make(map[string]Atom, len(s.index))}
	for k, v := range s.index {
		c.index[k] = v
	}
	return c
}

// ModuleStrings is the immutable atom list a compiled module carries.
type ModuleStrings struct {
	Entries []string
}

// ModuleStringsFromStrings snapshots the interned (non-symbol) atoms of s.
func ModuleStringsFromStrings(s *Strings) ModuleStrings {
	return ModuleStrings{Entries: append([]string(nil), s.texts...)}
}

// ---------------------------------------------------------------------------
// Bytecode program
// ---------------------------------------------------------------------------

// Op is a bytecode instruction.
type Op uint8

// Instructions referenced outside the interpreter.
const (
	OpNop Op = iota
	OpReturn
)

// Class flags of a FuncProto.
const (
	ClassNone    uint8 = 0
	ClassBase    uint8 = 1
	ClassDerived uint8 = 2
)

// ProgramSourceTag tags code that belongs to the main program rather than a module.
const ProgramSourceTag uint32 = 0

// IterForOf is the iteration kind of a for...of loop.
const IterForOf uint8 = 0

// ProtoMeta holds per-function metadata the interpreter consults (source positions).
type ProtoMeta struct {
	Offsets []uint32
}

// EmptyProtoMeta returns metadata with no recorded positions.
func EmptyProtoMeta() ProtoMeta { return ProtoMeta{} }

// FuncProto is a compiled function body.
type FuncProto struct {
	Code          []Op
	Meta          ProtoMeta
	Name          Atom
	NParams       uint16
	Length        uint16
	NLocals       uint16
	SourceTag     uint32
	IsAsync       bool
	IsGenerator   bool
	IsArrow       bool
	IsProgram     bool
	IsModuleEntry bool
	Class         uint8
	Home          bool
	NeedsExtra    bool
	Implicit      bool
}

// Program is a compiled program: its functions, the globals it names, and its entry function.
type Program struct {
	Protos  []*FuncProto
	Globals []Atom
	Entry   int
	Source  string
	BigInts []string
}

// Clone returns a copy of the program whose tables may be changed independently.
func (p *Program) Clone() *Program {
	c := *p
	c.Protos = make([]*FuncProto, len(p.Protos))
	for i, pr := range p.Protos {
		cp := *pr
		cp.Code = append([]Op(nil), pr.Code...)
		c.Protos[i] = &cp
	}
	c.Globals = append([]Atom(nil), p.Globals...)
	c.BigInts = append([]string(nil), p.BigInts...)
	return &c
}

// ModuleSource names a module's source for stack traces.
type ModuleSource struct {
	Name       string
	Code       string
	TypeScript bool
	LineOffset uint32
}

// CompileError is a failure to parse or compile.
type CompileError struct {
	Kind    DiagnosticKind
	Message string
	Offset  *uint32
}

// Error implements the error interface.
func (e *CompileError) Error() string { return e.Message }

// CompilerFunc parses and compiles code into atoms; module selects synchronous-module mode.
type CompilerFunc func(code string, typescript bool, atoms *Strings, module bool) (*Program, *CompileError)

// DefaultCompiler is the compiler used when a runtime installs none. It validates the program's
// delimiters and produces an entry function that returns undefined.
var DefaultCompiler CompilerFunc = delimiterCompile

// delimiterCompile checks bracket structure, strings, and comments, reporting the first error.
func delimiterCompile(code string, _ bool, _ *Strings, module bool) (*Program, *CompileError) {
	if off, msg, bad := scanDelimiters(code, nil); bad {
		o := uint32(off)
		return nil, &CompileError{Kind: DiagParseError, Message: "SyntaxError: " + msg, Offset: &o}
	}
	entry := &FuncProto{Code: []Op{OpReturn}, Meta: EmptyProtoMeta(), IsProgram: true, IsModuleEntry: module}
	return &Program{Protos: []*FuncProto{entry}, Source: code}, nil
}

// NestingBound bounds the syntactic nesting depth of code by its deepest delimiter nesting.
func NestingBound(code string, _ bool) int {
	deepest := 0
	scanDelimiters(code, func(depth int) {
		if depth > deepest {
			deepest = depth
		}
	})
	return deepest + 1
}

// scanDelimiters walks code tracking bracket depth, skipping strings and comments. It returns the
// byte offset and message of the first structural error.
func scanDelimiters(code string, onDepth func(int)) (int, string, bool) {
	var open []byte
	closes := map[byte]byte{')': '(', ']': '[', '}': '{'}
	lastSignificant := byte(0)
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c == '/' && i+1 < len(code) && code[i+1] == '/':
			for i < len(code) && code[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(code) && code[i+1] == '*':
			end := strings.Index(code[i+2:], "*/")
			if end < 0 {
				return i, "Unterminated comment", true
			}
			i += end + 3
			continue
		case c == '"' || c == '\'' || c == '`':
			j := i + 1
			for j < len(code) && code[j] != c {
				if code[j] == '\\' {
					j++
				} else if code[j] == '\n' && c != '`' {
					break
				}
				j++
			}
			if j >= len(code) || code[j] != c {
				return i, "Invalid or unexpected token", true
			}
			i = j
		case c == '(' || c == '[' || c == '{':
			open = append(open, c)
			if onDepth != nil {
				onDepth(len(open))
			}
		case c == ')' || c == ']' || c == '}':
			if len(open) == 0 || open[len(open)-1] != closes[c] || (c == ')' && lastSignificant == '=') {
				return i, fmt.Sprintf("Unexpected token '%c'", c), true
			}
			open = open[:len(open)-1]
		}
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			lastSignificant = c
		}
	}
	if len(open) > 0 {
		return len(code), "Unexpected end of input", true
	}
	return 0, "", false
}

// ---------------------------------------------------------------------------
// Diagnostics, host strings, and data
// ---------------------------------------------------------------------------

// DiagnosticKind classifies a failure or warning.
type DiagnosticKind uint8

const (
	DiagParseError DiagnosticKind = iota
	DiagUnsupportedSyntax
	DiagExecutionFailure
	DiagInvalidDataValue
	DiagTimeout
	DiagMemoryLimit
	DiagTruncated
)

// Name returns the kind's wire name.
func (k DiagnosticKind) Name() string {
	switch k {
	case DiagParseError:
		return "ParseError"
	case DiagUnsupportedSyntax:
		return "UnsupportedSyntax"
	case DiagExecutionFailure:
		return "ExecutionFailure"
	case DiagInvalidDataValue:
		return "InvalidDataValue"
	case DiagTimeout:
		return "Timeout"
	case DiagMemoryLimit:
		return "MemoryLimit"
	default:
		return "Truncated"
	}
}

// HostString is text crossing the host boundary; it may carry unpaired surrogates from a run.
type HostString string

// HostStringFromRunText converts a run's text into a host string, keeping unpaired surrogates.
func HostStringFromRunText(s string) HostString { return HostString(s) }

// ToRunText returns the string as a run's text.
func (h HostString) ToRunText() string { return string(h) }

// ToStringLossy returns valid UTF-8, each unpaired surrogate or invalid byte becoming U+FFFD.
func (h HostString) ToStringLossy() string {
	s := string(h)
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size <= 1 {
			// An encoded surrogate is three bytes: ED A0..BF xx.
			if s[i] == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
				size = 3
			} else {
				size = 1
			}
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// Location is a 1-based line and UTF-16 column.
type Location struct {
	Line   uint32
	Column uint32
}

// Diagnostic describes a failure or warning reported to the host.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     HostString
	Location    *Location
	Suggestions []HostString
}

// DataKind discriminates the variants of Data.
type DataKind uint8

const (
	DataNull DataKind = iota
	DataBool
	DataNumber
	DataString
	DataArray
	DataObject
)

// DataField is one key/value pair of an object Data.
type DataField struct {
	Key   HostString
	Value Data
}

// Data is a JSON-like value exchanged with the host.
type Data struct {
	Kind   DataKind
	Bool   bool
	Number float64
	Str    HostString
	Items  []Data
	Fields []DataField
}

// NullData returns null data.
func NullData() Data { return Data{Kind: DataNull} }

// BoolData wraps a boolean.
func BoolData(b bool) Data { return Data{Kind: DataBool, Bool: b} }

// NumberData wraps a number.
func NumberData(n float64) Data { return Data{Kind: DataNumber, Number: n} }

// StringData wraps a string.
func StringData(s HostString) Data { return Data{Kind: DataString, Str: s} }

// ArrayData wraps a list of items.
func ArrayData(items []Data) Data { return Data{Kind: DataArray, Items: items} }

// ObjectData wraps an ordered list of fields.
func ObjectData(fields []DataField) Data { return Data{Kind: DataObject, Fields: fields} }

// ToJSONString encodes the data as compact JSON.
func (d Data) ToJSONString() string {
	var b strings.Builder
	d.writeJSON(&b)
	return b.String()
}

func (d Data) writeJSON(b *strings.Builder) {
	switch d.Kind {
	case DataBool:
		b.WriteString(strconv.FormatBool(d.Bool))
	case DataNumber:
		if math.IsNaN(d.Number) || math.IsInf(d.Number, 0) {
			b.WriteString("null")
		} else {
			b.WriteString(NumberToString(d.Number))
		}
	case DataString:
		writeJSONString(b, d.Str.ToStringLossy())
	case DataArray:
		b.WriteByte('[')
		for i, it := range d.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			it.writeJSON(b)
		}
		b.WriteByte(']')
	case DataObject:
		b.WriteByte('{')
		for i, f := range d.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, f.Key.ToStringLossy())
			b.WriteByte(':')
			f.Value.writeJSON(b)
		}
		b.WriteByte('}')
	default:
		b.WriteString("null")
	}
}

// writeJSONString writes s as a JSON string literal.
func writeJSONString(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString("\\n")
		case r == '\r':
			b.WriteString("\\r")
		case r == '\t':
			b.WriteString("\\t")
		case r < 0x20:
			b.WriteString("\\u00")
			b.WriteByte(hex[r>>4])
			b.WriteByte(hex[r&0xF])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// NumberToString formats a number as JavaScript's Number.prototype.toString does.
func NumberToString(n float64) string {
	switch {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	const exponentThreshold = 1e21
	const smallThreshold = 1e-6
	abs := math.Abs(n)
	if abs >= exponentThreshold || abs < smallThreshold {
		s := strconv.FormatFloat(n, 'e', -1, 64)
		mantissa, exp, _ := strings.Cut(s, "e")
		sign := exp[0]
		digits := strings.TrimLeft(exp[1:], "0")
		return mantissa + "e" + string(sign) + digits
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// utf16Len returns the length of s in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}

// maxStringUnits is the longest string a run may build, in UTF-16 code units.
const maxStringUnits = (1 << 29) - 24

// textTooLong reports whether text exceeds the longest string a run may build.
func textTooLong(text string) bool {
	return len(text) > maxStringUnits && utf16Len(text) > maxStringUnits
}

// ---------------------------------------------------------------------------
// Outcome, limits, runtime configuration
// ---------------------------------------------------------------------------

// Outcome is what a run reports: its result or error, warnings, logs, and metadata.
type Outcome struct {
	Result    *Data
	Err       *Diagnostic
	Warnings  []Diagnostic
	Logs      []HostString
	Truncated bool
	Metadata  Data
}

// IsOK reports whether the run produced a result.
func (o Outcome) IsOK() bool { return o.Err == nil }

// DefaultMaxSourceBytes is the source size limit when Limits sets none.
const DefaultMaxSourceBytes = 10 << 20

// Limits bounds what a run may use.
type Limits struct {
	MaxSourceBytes *int
	MaxOutputBytes *int
	MaxSteps       *uint64
	TimeoutMs      *uint64
	MaxHeapBytes   *uint64
}

// SourceLimit returns the largest source a run accepts.
func (l Limits) SourceLimit() int {
	if l.MaxSourceBytes != nil {
		return *l.MaxSourceBytes
	}
	return DefaultMaxSourceBytes
}

// Binding is a named value made global before a program runs.
type Binding struct {
	Name  HostString
	Value Data
}

// ProgramOptions configures one run.
type ProgramOptions struct {
	TypeScript bool
	RunID      string
	Bindings   []Binding
}

// RunHook replaces the default driver of a started run.
type RunHook func(r *Running) (Outcome, error)

// BootImage is the state boot modules leave, which each run starts from.
type BootImage struct {
	Digest      string
	Atoms       *Strings
	Protos      []*FuncProto
	GlobalNames []Atom
	Globals     []Value
}

// RuntimeSetup is a runtime's fixed configuration.
type RuntimeSetup struct {
	Limits            Limits
	CompileStackBytes int
	Compiler          CompilerFunc
	Boot              *BootImage
	BootErr           *Diagnostic
	HostGlobals       map[string]Value
	ScopeIDs          []string
	Modules           map[string]*CompiledModule
	Translate         bool
	Clock             func() float64
	Random            func() float64
	ProgramLines      *[2]uint32
	Locale            string
	MeasureHeap       bool
	RunHook           RunHook
}

// BootImage returns the boot image or the diagnostic its boot failed with; ok is false without one.
func (s *RuntimeSetup) BootImage() (*BootImage, *Diagnostic, bool) {
	if s.BootErr != nil {
		return nil, s.BootErr, true
	}
	if s.Boot != nil {
		return s.Boot, nil, true
	}
	return nil, nil, false
}

// GlobalsFor returns the host globals a run sees.
func (s *RuntimeSetup) GlobalsFor(_ *Run) map[string]Value {
	out := make(map[string]Value, len(s.HostGlobals))
	for k, v := range s.HostGlobals {
		out[k] = v
	}
	return out
}

// compiler returns the configured compiler, or DefaultCompiler.
func (s *RuntimeSetup) compiler() CompilerFunc {
	if s.Compiler != nil {
		return s.Compiler
	}
	return DefaultCompiler
}

// Runtime runs programs with one configuration.
type Runtime struct {
	setup RuntimeSetup
}

// NewRuntime returns a runtime for setup, defaulting its compile stack to RunStackBudget.
func NewRuntime(setup RuntimeSetup) *Runtime {
	if setup.CompileStackBytes == 0 {
		setup.CompileStackBytes = RunStackBudget
	}
	return &Runtime{setup: setup}
}

// Setup returns the runtime's configuration.
func (rt *Runtime) Setup() *RuntimeSetup { return &rt.setup }

// ---------------------------------------------------------------------------
// Host context
// ---------------------------------------------------------------------------

// Run identifies one run and holds the metadata it reports.
type Run struct {
	ID       string
	metadata Data
}

// NewRun returns a run record.
func NewRun(id string, metadata Data) *Run { return &Run{ID: id, metadata: metadata} }

// Metadata returns the run's metadata.
func (r *Run) Metadata() Data { return r.metadata }

// SetMetadata replaces the run's metadata.
func (r *Run) SetMetadata(d Data) { r.metadata = d }

// Meter counts the work a run has done.
type Meter struct {
	Steps       uint64
	Remaining   *uint64
	CPUStart    time.Time
	HeapBytes   uint64
	MeasureHeap bool
	Resumed     bool
}

// HostTask is host work a run started and has not collected.
type HostTask struct {
	Promise ID
}

// Unhandled is a rejected promise nothing handled.
type Unhandled struct {
	Promise ID
	Reason  Value
}

// RunHost is the host side of a run: its globals, providers, and bookkeeping.
type RunHost struct {
	Globals     map[string]Value
	Modules     map[string]*CompiledModule
	Translate   bool
	Run         *Run
	Clock       func() float64
	Random      func() float64
	ScopeIDs    []string
	Boot        *BootImage
	Meter       Meter
	Tasks       []HostTask
	Unhandled   []Unhandled
	Suggestions map[ID][]HostString
	// BlockStep parks a cooperative host call on the driving thread (NativeEntryPause with sub != 0).
	BlockStep func(vm *VM, sub uint16) (Step, error)
}

// NewRunHost returns the host side of run.
func NewRunHost(globals map[string]Value, modules map[string]*CompiledModule, translate bool, run *Run) *RunHost {
	if globals == nil {
		globals = map[string]Value{}
	}
	return &RunHost{Globals: globals, Modules: modules, Translate: translate, Run: run, Suggestions: map[ID][]HostString{}}
}

// SetProviders installs the clock and random providers.
func (h *RunHost) SetProviders(clock, random func() float64) {
	h.Clock = clock
	h.Random = random
}

// SetExtra installs the scope ids and the boot image.
func (h *RunHost) SetExtra(scopeIDs []string, boot *BootImage) {
	h.ScopeIDs = append([]string(nil), scopeIDs...)
	h.Boot = boot
}

// ---------------------------------------------------------------------------
// Snapshots
// ---------------------------------------------------------------------------

// SnapshotError reports a state that cannot resume.
type SnapshotError struct {
	Message string
}

// Error implements the error interface.
func (e *SnapshotError) Error() string { return e.Message }

// NewSnapshotError returns a snapshot error with message.
func NewSnapshotError(message string) *SnapshotError { return &SnapshotError{Message: message} }

// Restored is what a saved state says about the run it came from.
type Restored struct {
	Code       string
	TypeScript bool
	LineOffset uint32
	RunID      string
	Metadata   Data
	Hosts      string
	Limits     Limits
	Steps      uint64
}

// SnapshotBase is the VM state a snapshot is taken relative to.
type SnapshotBase struct {
	HeapLen int
	AtomLen int
}

// BytecodeHash fingerprints a program's bytecode so a resume can tell it is the same program.
func BytecodeHash(p *Program) string {
	h := fnv.New64a()
	for _, pr := range p.Protos {
		code := make([]byte, len(pr.Code))
		for i, op := range pr.Code {
			code[i] = byte(op)
		}
		_, _ = h.Write(code)
		_, _ = fmt.Fprintf(h, "|%d,%d,%d,%d,%d|", pr.Name, pr.NParams, pr.NLocals, pr.Class, pr.SourceTag)
	}
	_, _ = fmt.Fprintf(h, "entry=%d", p.Entry)
	return fmt.Sprintf("%016x", h.Sum64())
}

// HostsIDWith fingerprints the host globals, scope ids, and boot image a run was set up with.
func HostsIDWith(globals map[string]Value, scopeIDs []string, bootDigest *string) string {
	names := make([]string, 0, len(globals))
	for k := range globals {
		names = append(names, k)
	}
	sort.Strings(names)
	h := fnv.New64a()
	for _, n := range names {
		_, _ = fmt.Fprintf(h, "g:%s\x00", n)
	}
	for _, s := range scopeIDs {
		_, _ = fmt.Fprintf(h, "s:%s\x00", s)
	}
	if bootDigest != nil {
		_, _ = fmt.Fprintf(h, "b:%s\x00", *bootDigest)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// ---------------------------------------------------------------------------
// Heap objects
// ---------------------------------------------------------------------------

// Property attribute flags.
const (
	// PropHidden marks a non-enumerable property.
	PropHidden uint8 = 1 << 0
	// PropReadOnly marks a non-writable data property.
	PropReadOnly uint8 = 1 << 1
	// PropSealed marks a non-configurable property.
	PropSealed uint8 = 1 << 2
	// PropAccessor marks a property whose value is an accessor pair object.
	PropAccessor uint8 = 1 << 3
	// PropPendingStack marks an error's stack whose header is not formatted yet.
	PropPendingStack uint8 = 1 << 4
	// PropFixed is non-enumerable, non-writable, and non-configurable.
	PropFixed = PropHidden | PropReadOnly | PropSealed
)

// Prop is one own property.
type Prop struct {
	Key   Atom
	Val   Value
	Flags uint8
}

// Props is an object's ordered own properties.
type Props struct {
	Items []Prop
}

// Find returns the index of key, or -1.
func (p *Props) Find(key Atom) int {
	for i := range p.Items {
		if p.Items[i].Key == key {
			return i
		}
	}
	return -1
}

// Prop returns the property for key, or nil.
func (p *Props) Prop(key Atom) *Prop {
	if i := p.Find(key); i >= 0 {
		return &p.Items[i]
	}
	return nil
}

// SetOrPush replaces key's value and flags, or appends a new property.
func (p *Props) SetOrPush(key Atom, val Value, flags uint8) {
	if i := p.Find(key); i >= 0 {
		p.Items[i].Val = val
		p.Items[i].Flags = flags
		return
	}
	p.Items = append(p.Items, Prop{Key: key, Val: val, Flags: flags})
}

// ObjKind discriminates heap objects.
type ObjKind uint8

const (
	KindOrdinary ObjKind = iota
	KindArray
	KindClosure
	KindNative
	KindAccessorPair
	KindError
	KindPromise
	KindGenerator
	KindArrayIter
	KindMapIter
	KindStrIter
	KindListIter
	KindIterHelper
	KindExoticIter
	KindArguments
)

// GenState is a generator's state.
type GenState uint8

const (
	GenSuspendedStart GenState = iota
	GenSuspendedYield
	GenRunning
	GenCompleted
)

// Closure is a function made from bytecode.
type Closure struct {
	Proto  *FuncProto
	Upvals []Value
	This   Value
	Home   Value
	Fields Value
}

// NativeArgs is what a native function is called with.
type NativeArgs struct {
	This      Value
	Args      []Value
	NewTarget *ID
}

// NativeFunc implements a native function.
type NativeFunc func(vm *VM, call NativeArgs) (Value, error)

// NativeData describes a native function object.
type NativeData struct {
	Name string
	Ctor bool
	// Companion marks a built-in accessor half that serves receivers of its own kind.
	Companion bool
	Fn        NativeFunc
}

// AccessorPair holds an accessor property's getter and setter.
type AccessorPair struct {
	Get Value
	Set Value
}

// ThrowSite records where a value was thrown.
type ThrowSite struct {
	Source uint32
	Offset *uint32
	Trace  *string
}

// ErrorFailure is a structured failure an Error object carries from the VM or a host.
type ErrorFailure struct {
	Kind    DiagnosticKind
	Message string
	Source  uint32
	Offset  *uint32
	Trace   *string
	Host    bool
}

// PromiseState is a promise's settlement state.
type PromiseState uint8

const (
	PromisePending PromiseState = iota
	PromiseFulfilled
	PromiseRejected
)

// PromiseData is a promise's state.
type PromiseData struct {
	State   PromiseState
	Value   Value
	Handled bool
	Thrown  *ThrowSite
}

// Obj is a heap object.
type Obj struct {
	Proto         *ID
	Kind          ObjKind
	Props         Props
	NotExtensible bool
	Closure       *Closure
	Native        *NativeData
	Pair          *AccessorPair
	ArrayItems    []Value
	GenState      GenState
	GenItems      []Value
	IterItems     []Value
	IterText      string
	IterIndex     int
	Promise       *PromiseData
	ErrFailure    *ErrorFailure
	// Contained marks an object another object's property refers to.
	Contained bool
}

// NewObj returns an object of kind with prototype proto.
func NewObj(proto *ID, kind ObjKind) *Obj {
	var p *ID
	if proto != nil {
		cp := *proto
		p = &cp
	}
	return &Obj{Proto: p, Kind: kind}
}

// IsCallable reports whether the object is a function.
func (o *Obj) IsCallable() bool { return o.Kind == KindClosure || o.Kind == KindNative }

// SlotKind discriminates an own slot's content.
type SlotKind uint8

const (
	SlotData SlotKind = iota
	SlotAccessor
)

// OwnSlot is an own property as a descriptor read sees it.
type OwnSlot struct {
	Kind  SlotKind
	Value Value
	Flags uint8
}

// Descriptor is a property descriptor; nil fields are absent.
type Descriptor struct {
	Value        *Value
	Get          *Value
	Set          *Value
	Writable     *bool
	Enumerable   *bool
	Configurable *bool
}

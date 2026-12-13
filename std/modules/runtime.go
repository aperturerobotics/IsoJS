package modules

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// DiagnosticKind classifies a compiler or runtime diagnostic.
type DiagnosticKind string

const (
	DiagnosticParse            DiagnosticKind = "Parse"
	DiagnosticCompile          DiagnosticKind = "Compile"
	DiagnosticExecutionFailure DiagnosticKind = "ExecutionFailure"
)

// Location marks a 1-based line and column in source code.
type Location struct {
	Line   uint32
	Column uint32
}

// Diagnostic describes a parse, compile, or execution failure.
type Diagnostic struct {
	Kind        DiagnosticKind
	Message     string
	Location    *Location
	Suggestions []string
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message
}

// MessageLossy returns the diagnostic message text.
func (d Diagnostic) MessageLossy() string {
	return d.Message
}

// DecodeError reports a corrupt or invalid precompiled module payload.
type DecodeError struct {
	Message string
}

// Error implements the error interface.
func (e DecodeError) Error() string {
	return e.Message
}

// DefaultMaxSourceBytes is the source size limit a runtime enforces when its limits do not set one.
const DefaultMaxSourceBytes = 8 * 1024 * 1024

// Limits configures resource ceilings enforced while compiling and running modules.
type Limits struct {
	// MaxSourceBytes caps a program's source size; zero means DefaultMaxSourceBytes.
	MaxSourceBytes int
	MaxHeapBytes   uint64
}

// sourceLimit returns the source size limit l enforces.
func (l Limits) sourceLimit() int {
	if l.MaxSourceBytes > 0 {
		return l.MaxSourceBytes
	}
	return DefaultMaxSourceBytes
}

// Validate checks that limits are non-negative.
func (l Limits) Validate() error {
	if l.MaxSourceBytes < 0 {
		return errors.New("max source bytes must be non-negative")
	}
	return nil
}

// CompileOptions configures a single compilation.
type CompileOptions struct {
	TypeScript bool
	LineOffset uint32
}

// ProgramOptions configures an entry program execution.
type ProgramOptions struct {
	TypeScript bool
}

// CompiledModule holds a compiled module's bytecode and metadata.
type CompiledModule struct {
	Name       string
	Code       string
	TypeScript bool
	LineOffset uint32
	Bytes      []byte
}

const precompiledMagic = "PSBC"

// ToBytes serializes the compiled module into a portable .psbc byte slice.
func (m CompiledModule) ToBytes() []byte {
	if len(m.Bytes) > 0 {
		cp := make([]byte, len(m.Bytes))
		copy(cp, m.Bytes)
		return cp
	}
	return encodeCompiledModule(m)
}

func encodeCompiledModule(m CompiledModule) []byte {
	nameBytes := []byte(m.Name)
	codeBytes := []byte(m.Code)
	// Header: 4-byte magic + 1-byte flags + 4-byte lineOffset + 4-byte nameLen + 4-byte codeLen.
	out := make([]byte, 0, 17+len(nameBytes)+len(codeBytes))
	out = append(out, precompiledMagic...)
	var flags byte
	if m.TypeScript {
		flags |= 1
	}
	out = append(out, flags)
	out = binary.LittleEndian.AppendUint32(out, m.LineOffset)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(nameBytes)))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(codeBytes)))
	out = append(out, nameBytes...)
	out = append(out, codeBytes...)
	return out
}

// DecodeCompiledModule decodes .psbc bytes back into a CompiledModule.
func DecodeCompiledModule(data []byte) (CompiledModule, error) {
	if len(data) < 17 || string(data[:4]) != precompiledMagic {
		return CompiledModule{}, DecodeError{Message: "invalid module header"}
	}
	ts := (data[4] & 1) != 0
	lineOffset := binary.LittleEndian.Uint32(data[5:9])
	nameLen := int(binary.LittleEndian.Uint32(data[9:13]))
	codeLen := int(binary.LittleEndian.Uint32(data[13:17]))
	if 17+nameLen+codeLen != len(data) {
		return CompiledModule{}, DecodeError{Message: "truncated module payload"}
	}
	name := string(data[17 : 17+nameLen])
	code := string(data[17+nameLen:])
	cp := make([]byte, len(data))
	copy(cp, data)
	return CompiledModule{
		Name:       name,
		Code:       code,
		TypeScript: ts,
		LineOffset: lineOffset,
		Bytes:      cp,
	}, nil
}

// Compiled represents a compiled entry program ready for execution.
type Compiled struct {
	Code       string
	TypeScript bool
	LineOffset uint32
	Hash       string
}

// Outcome captures the result of running a program.
type Outcome struct {
	Value      any
	Diagnostic *Diagnostic
	Warnings   []string
	Logs       []string
	Truncated  bool
	Metadata   map[string]any
}

// HostValue is a host-provided value exposed to JavaScript modules.
type HostValue struct {
	Kind   HostValueKind
	Str    string
	Num    float64
	Bool   bool
	Object map[string]HostValue
	Fn     HostFunc
	Raw    any
}

// HostValueKind identifies the variant stored in a HostValue.
type HostValueKind int

const (
	HostUndefined HostValueKind = iota
	HostNull
	HostBool
	HostNumber
	HostString
	HostObject
	HostFunction
	HostRaw
)

// HostFunc is a host callback invoked by the module runtime.
type HostFunc func(ctx *EvalContext, args []HostValue) (HostValue, error)

// EvalContext provides host function helpers and compiled module evaluation.
type EvalContext struct {
	EvalCompiledFn func(mod CompiledModule) (HostValue, error)
}

// EvalCompiled evaluates a compiled module within the current host context.
func (c *EvalContext) EvalCompiled(mod CompiledModule) (HostValue, error) {
	if c != nil && c.EvalCompiledFn != nil {
		return c.EvalCompiledFn(mod)
	}
	return HostValue{Kind: HostString, Str: mod.Code}, nil
}

// Runtime compiles and executes lowered JavaScript/TypeScript programs.
type Runtime struct {
	limits            Limits
	compileStackBytes int
	hasStackBytes     bool
	executor          func(compiled Compiled, opts ProgramOptions) Outcome
	compiler          func(code string, name string, opts CompileOptions) error
}

// NewRuntime creates a default Runtime instance.
func NewRuntime() *Runtime {
	return &Runtime{}
}

// WithLimits sets compilation and execution limits on the runtime, panicking on invalid limits.
func (r *Runtime) WithLimits(limits Limits) *Runtime {
	if err := limits.Validate(); err != nil {
		panic(err.Error())
	}
	cp := *r
	cp.limits = limits
	return &cp
}

// WithCompileStackBytes sets the native compile stack budget in bytes.
func (r *Runtime) WithCompileStackBytes(bytes int) *Runtime {
	cp := *r
	cp.compileStackBytes = bytes
	cp.hasStackBytes = true
	return &cp
}

// WithExecutor installs a custom execution hook for compiled entry programs.
func (r *Runtime) WithExecutor(fn func(compiled Compiled, opts ProgramOptions) Outcome) *Runtime {
	cp := *r
	cp.executor = fn
	return &cp
}

// WithCompiler installs a custom syntax/compile validator hook.
func (r *Runtime) WithCompiler(fn func(code string, name string, opts CompileOptions) error) *Runtime {
	cp := *r
	cp.compiler = fn
	return &cp
}

// CompileWith compiles an entry program with explicit CompileOptions.
func (r *Runtime) CompileWith(code string, opts CompileOptions) (Compiled, *Diagnostic) {
	if limit := r.limits.sourceLimit(); len(code) > limit {
		return Compiled{}, &Diagnostic{
			Kind:    DiagnosticCompile,
			Message: fmt.Sprintf("source exceeds max_source_bytes (%d > %d)", len(code), limit),
		}
	}
	if r.compiler != nil {
		if err := r.compiler(code, "<entry>", opts); err != nil {
			return Compiled{}, &Diagnostic{
				Kind:    DiagnosticCompile,
				Message: err.Error(),
			}
		}
	}
	sum := sha256.Sum256([]byte(code))
	return Compiled{
		Code:       code,
		TypeScript: opts.TypeScript,
		LineOffset: opts.LineOffset,
		Hash:       hex.EncodeToString(sum[:8]),
	}, nil
}

// CompileModule compiles a named module with default options.
func (r *Runtime) CompileModule(code string, name string) (CompiledModule, *Diagnostic) {
	return r.CompileModuleWith(code, name, CompileOptions{})
}

// CompileModuleWith compiles a named module with explicit CompileOptions.
func (r *Runtime) CompileModuleWith(code string, name string, opts CompileOptions) (CompiledModule, *Diagnostic) {
	if limit := r.limits.sourceLimit(); len(code) > limit {
		return CompiledModule{}, &Diagnostic{
			Kind:    DiagnosticCompile,
			Message: fmt.Sprintf("module %q exceeds max_source_bytes (%d > %d)", name, len(code), limit),
		}
	}
	if r.compiler != nil {
		if err := r.compiler(code, name, opts); err != nil {
			return CompiledModule{}, &Diagnostic{
				Kind:    DiagnosticCompile,
				Message: err.Error(),
			}
		}
	}
	mod := CompiledModule{
		Name:       name,
		Code:       code,
		TypeScript: opts.TypeScript,
		LineOffset: opts.LineOffset,
	}
	mod.Bytes = encodeCompiledModule(mod)
	return mod, nil
}

// ExecuteWith executes a compiled entry program.
func (r *Runtime) ExecuteWith(compiled Compiled, opts ProgramOptions) Outcome {
	if r.executor != nil {
		return r.executor(compiled, opts)
	}
	return Outcome{
		Value:    strings.TrimSpace(compiled.Code),
		Metadata: map[string]any{"typescript": opts.TypeScript},
	}
}

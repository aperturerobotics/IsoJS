package modules

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
)

// DiagnosticKind classifies a compiler or runtime diagnostic.
type DiagnosticKind string

const (
	// DiagnosticParse marks a failure to parse the source.
	DiagnosticParse DiagnosticKind = "Parse"
	// DiagnosticCompile marks a failure to compile the source.
	DiagnosticCompile DiagnosticKind = "Compile"
	// DiagnosticExecutionFailure marks a failure while running the program.
	DiagnosticExecutionFailure DiagnosticKind = "ExecutionFailure"
)

// DefaultMaxSourceBytes is the source size limit a runtime enforces when its limits do not set one.
const DefaultMaxSourceBytes = 8 * 1024 * 1024

const precompiledMagic = "PSBC"

func encodeCompiledModule(m CompiledModule) []byte {
	// Take the bytes of the name and the code.
	nameBytes := []byte(m.Name)
	codeBytes := []byte(m.Code)

	// Header: 4-byte magic + 1-byte flags + 4-byte lineOffset + 4-byte nameLen + 4-byte codeLen.
	out := make([]byte, 0, 17+len(nameBytes)+len(codeBytes))
	out = append(out, precompiledMagic...)

	// Set bit 0 of the flags byte for a TypeScript module.
	var flags byte
	if m.TypeScript {
		flags |= 1
	}
	out = append(out, flags)

	// Write the line offset and the lengths of the name and code.
	out = binary.LittleEndian.AppendUint32(out, m.LineOffset)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(nameBytes)))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(codeBytes)))

	// Append the name and then the code.
	out = append(out, nameBytes...)
	out = append(out, codeBytes...)
	return out
}

// DecodeCompiledModule decodes .psbc bytes back into a CompiledModule.
func DecodeCompiledModule(data []byte) (CompiledModule, error) {
	// Reject data too short to hold a header or lacking the magic.
	if len(data) < 17 || string(data[:4]) != precompiledMagic {
		return CompiledModule{}, DecodeError{Message: "invalid module header"}
	}

	// Read the flags, line offset and lengths from the header, and check that the
	// payload is exactly as long as they say.
	ts := (data[4] & 1) != 0
	lineOffset := binary.LittleEndian.Uint32(data[5:9])
	nameLen := int(binary.LittleEndian.Uint32(data[9:13]))
	codeLen := int(binary.LittleEndian.Uint32(data[13:17]))
	if 17+nameLen+codeLen != len(data) {
		return CompiledModule{}, DecodeError{Message: "truncated module payload"}
	}

	// Copy the name, the code and the raw bytes out of data.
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

// HostValueKind identifies the variant stored in a HostValue.
type HostValueKind int

const (
	// HostUndefined is an undefined value.
	HostUndefined HostValueKind = iota
	// HostNull is null.
	HostNull
	// HostBool is a boolean.
	HostBool
	// HostNumber is a number.
	HostNumber
	// HostString is a string.
	HostString
	// HostObject is an object.
	HostObject
	// HostFunction is a function.
	HostFunction
	// HostRaw is an opaque host value.
	HostRaw
)

// HostFunc is a host callback invoked by the module runtime.
type HostFunc func(ctx *EvalContext, args []HostValue) (HostValue, error)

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
	// Refuse source over the size limit, then give the host's compile check, if
	// there is one, a chance to reject it.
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

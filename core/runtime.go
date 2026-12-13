package core

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// DiagnosticKind categorizes compiler and runtime diagnostics.
type DiagnosticKind uint8

const (
	DiagnosticSyntax DiagnosticKind = iota
	DiagnosticRuntime
	DiagnosticTimeout
	DiagnosticMemoryLimit
	// DiagnosticResourceLimit reports a static resource cap such as Limits.MaxSourceBytes.
	DiagnosticResourceLimit
)

// Diagnostic describes a compile-time or runtime error produced by the VM.
type Diagnostic struct {
	Kind        DiagnosticKind
	RuntimeKind string
	Message     string
	Line        *uint32
	Column      *uint32
	Location    *Location
	Suggestions []string
}

// Error implements the error interface.
func (d *Diagnostic) Error() string {
	if d == nil {
		return ""
	}
	return d.Message
}

// MessageLossy returns the diagnostic message as a UTF-8 string.
func (d *Diagnostic) MessageLossy() string {
	if d == nil {
		return ""
	}
	return d.Message
}

// TranslateFunctions controls how script functions are translated across the host boundary.
type TranslateFunctions uint8

const (
	// TranslateError rejects script functions crossing to the host.
	TranslateError TranslateFunctions = iota
	// TranslateMark replaces script functions crossing to the host with opaque markers.
	TranslateMark
)

// Translate configures value translation between the VM and host functions.
type Translate struct {
	Functions TranslateFunctions
}

// Limits configures compile-time and per-run resource limits. Nil fields use defaults.
type Limits struct {
	TimeoutMs     *uint64
	MaxHeapBytes  *uint64
	MaxValueDepth *uint32
	// MaxSourceBytes caps source size accepted by Compile; defaults to DefaultMaxSourceBytes.
	MaxSourceBytes *int
}

// checkSource reports a DiagnosticResourceLimit when source exceeds the configured size cap.
func (l Limits) checkSource(source, name string) *Diagnostic {
	limit := DefaultMaxSourceBytes
	if l.MaxSourceBytes != nil {
		limit = *l.MaxSourceBytes
	}
	if len(source) <= limit {
		return nil
	}
	return &Diagnostic{
		Kind:    DiagnosticResourceLimit,
		Message: fmt.Sprintf("source %q exceeds max source bytes (%d > %d)", name, len(source), limit),
	}
}

// ProgramLineRange maps errors outside [First, Last] (1-based, inclusive) to the nearest program line.
type ProgramLineRange struct {
	First uint32
	Last  uint32
}

// Compiled is an immutable compiled program ready to run concurrently on separate VMs.
type Compiled struct {
	Source string
	Engine Engine
}

// CompiledModule is an immutable compiled boot or library module.
type CompiledModule struct {
	Name   string
	Source string
	Engine Engine
}

// NamedGlobal pairs a global identifier with its HostValue.
type NamedGlobal struct {
	Name  string
	Value HostValue
}

// ModuleAlias maps a module specifier (such as "std:fs") to a global name (such as "fs").
type ModuleAlias struct {
	Specifier string
	Global    string
}

// Run represents a single execution instance handed to extensions.
type Run struct {
	ID uint64
}

// Extension contributes globals, module aliases, cached boot modules, and a scope identifier to a Runtime.
type Extension interface {
	ExtensionGlobals(run *Run) []NamedGlobal
	Modules() []ModuleAlias
	BootModules() []CompiledModule
	ScopeID() string
}

// Outcome is the result of executing a compiled program.
type Outcome struct {
	Data       Data
	Diagnostic *Diagnostic
}

// ExecuteConfig carries all per-run configuration to an Engine.
type ExecuteConfig struct {
	Translate    Translate
	Limits       Limits
	ProgramLines *ProgramLineRange
	Globals      []NamedGlobal
	Extensions   []Extension
}

// Engine is the pluggable compiler and VM backend used by Runtime.
type Engine interface {
	Compile(source string) (Compiled, *Diagnostic)
	CompileModule(source string, name string) (CompiledModule, *Diagnostic)
	Execute(compiled Compiled, cfg ExecuteConfig) Outcome
}

var (
	defaultEngineMu sync.RWMutex
	defaultEngine   Engine = defaultScriptEngine{}
)

// SetDefaultEngine replaces the process-wide default Engine and returns the previous one.
func SetDefaultEngine(engine Engine) Engine {
	// Swap the process-wide default engine under write lock.
	defaultEngineMu.Lock()
	defer defaultEngineMu.Unlock()
	prev := defaultEngine
	if engine == nil {
		defaultEngine = defaultScriptEngine{}
	} else {
		defaultEngine = engine
	}
	return prev
}

// DefaultEngine returns the currently registered default Engine.
func DefaultEngine() Engine {
	defaultEngineMu.RLock()
	defer defaultEngineMu.RUnlock()
	return defaultEngine
}

// RuntimeBuilder constructs and configures a Runtime for compiling or executing scripts.
type RuntimeBuilder struct {
	engine       Engine
	translate    Translate
	limits       Limits
	programLines *ProgramLineRange
	globalFuncs  []func(*Run) []NamedGlobal
	extensions   []Extension
}

// NewRuntime starts a new RuntimeBuilder using the default Engine.
func NewRuntime() *RuntimeBuilder {
	return &RuntimeBuilder{
		engine: DefaultEngine(),
	}
}

// WithEngine sets a custom Engine on the RuntimeBuilder.
func (r *RuntimeBuilder) WithEngine(engine Engine) *RuntimeBuilder {
	if engine != nil {
		r.engine = engine
	}
	return r
}

// WithTranslate configures host-boundary value translation.
func (r *RuntimeBuilder) WithTranslate(t Translate) *RuntimeBuilder {
	r.translate = t
	return r
}

// WithLimits sets per-run execution limits.
func (r *RuntimeBuilder) WithLimits(l Limits) *RuntimeBuilder {
	r.limits = l
	return r
}

// WithProgramLines restricts reported error lines to [first, last] (1-based, inclusive).
func (r *RuntimeBuilder) WithProgramLines(first, last uint32) *RuntimeBuilder {
	r.programLines = &ProgramLineRange{First: first, Last: last}
	return r
}

// WithGlobals registers a factory producing globals for each run.
func (r *RuntimeBuilder) WithGlobals(fn func(*Run) []NamedGlobal) *RuntimeBuilder {
	if fn != nil {
		r.globalFuncs = append(r.globalFuncs, fn)
	}
	return r
}

// WithExtension attaches an Extension to the runtime.
func (r *RuntimeBuilder) WithExtension(ext Extension) *RuntimeBuilder {
	if ext != nil {
		r.extensions = append(r.extensions, ext)
	}
	return r
}

// Compile compiles a program source string.
func (r *RuntimeBuilder) Compile(source string) (Compiled, *Diagnostic) {
	// Enforce the source size cap, then compile and attach the owning engine.
	if diag := r.limits.checkSource(source, "<program>"); diag != nil {
		return Compiled{}, diag
	}
	compiled, diag := r.engine.Compile(source)
	if diag != nil {
		return Compiled{}, diag
	}
	compiled.Engine = r.engine
	return compiled, nil
}

// CompileModule compiles a named module source string.
func (r *RuntimeBuilder) CompileModule(source string, name string) (CompiledModule, *Diagnostic) {
	// Enforce the source size cap, then compile and attach the owning engine.
	if diag := r.limits.checkSource(source, name); diag != nil {
		return CompiledModule{}, diag
	}
	mod, diag := r.engine.CompileModule(source, name)
	if diag != nil {
		return CompiledModule{}, diag
	}
	mod.Engine = r.engine
	return mod, nil
}

// Execute runs a compiled program with the configured globals, limits, and extensions.
func (r *RuntimeBuilder) Execute(compiled Compiled) Outcome {
	engine := compiled.Engine
	if engine == nil {
		engine = r.engine
	}
	run := &Run{}
	var globals []NamedGlobal
	for _, ext := range r.extensions {
		globals = append(globals, ext.ExtensionGlobals(run)...)
	}
	for _, fn := range r.globalFuncs {
		globals = append(globals, fn(run)...)
	}
	return engine.Execute(compiled, ExecuteConfig{
		Translate:    r.translate,
		Limits:       r.limits,
		ProgramLines: r.programLines,
		Globals:      globals,
		Extensions:   r.extensions,
	})
}

// defaultScriptEngine is a lightweight built-in engine that validates basic syntax
// and evaluates simple expressions and host global calls.
type defaultScriptEngine struct{}

func (defaultScriptEngine) Compile(source string) (Compiled, *Diagnostic) {
	if err := validateBalancedSyntax(source); err != nil {
		line := uint32(1)
		col := uint32(1)
		return Compiled{}, &Diagnostic{
			Kind:    DiagnosticSyntax,
			Message: err.Error(),
			Line:    &line,
			Column:  &col,
		}
	}
	return Compiled{Source: source}, nil
}

func (defaultScriptEngine) CompileModule(source string, name string) (CompiledModule, *Diagnostic) {
	if err := validateBalancedSyntax(source); err != nil {
		line := uint32(1)
		col := uint32(1)
		return CompiledModule{}, &Diagnostic{
			Kind:    DiagnosticSyntax,
			Message: fmt.Sprintf("%s: %s", name, err.Error()),
			Line:    &line,
			Column:  &col,
		}
	}
	return CompiledModule{Name: name, Source: source}, nil
}

func (defaultScriptEngine) Execute(compiled Compiled, cfg ExecuteConfig) Outcome {
	globals := make(map[string]HostValue, len(cfg.Globals))
	for _, g := range cfg.Globals {
		globals[g.Name] = g.Value
	}

	expr := strings.TrimSpace(compiled.Source)
	expr = strings.TrimSuffix(expr, ";")
	expr = strings.TrimSpace(expr)

	// Support calling a zero-argument global function such as "__input()" or "return __input()".
	expr = strings.TrimPrefix(expr, "return ")
	expr = strings.TrimSpace(expr)

	if strings.HasSuffix(expr, "()") {
		fnName := strings.TrimSpace(strings.TrimSuffix(expr, "()"))
		if gv, ok := globals[fnName]; ok && gv.Kind == KindFunction {
			res, err := gv.Call(nil, &CallContext{})
			if err != nil {
				return Outcome{Diagnostic: errorToDiagnostic(err)}
			}
			return Outcome{Data: Data{Value: res}}
		}
	}

	if expr == "" || expr == "undefined" {
		return Outcome{Data: Data{Value: Undefined()}}
	}
	if expr == "null" {
		return Outcome{Data: Data{Value: Null()}}
	}
	if expr == "true" {
		return Outcome{Data: Data{Value: BoolValue(true)}}
	}
	if expr == "false" {
		return Outcome{Data: Data{Value: BoolValue(false)}}
	}
	if len(expr) >= 2 && ((expr[0] == '"' && expr[len(expr)-1] == '"') || (expr[0] == '\'' && expr[len(expr)-1] == '\'')) {
		return Outcome{Data: Data{Value: StringValue(expr[1 : len(expr)-1])}}
	}

	return Outcome{Data: Data{Value: Undefined()}}
}

func errorToDiagnostic(err error) *Diagnostic {
	var diag *Diagnostic
	if errors.As(err, &diag) {
		return diag
	}
	var fail Failure
	if errors.As(err, &fail) {
		kind := fail.Kind
		if kind == "" {
			kind = "Error"
		}
		return &Diagnostic{
			Kind:        DiagnosticRuntime,
			RuntimeKind: kind,
			Message:     fail.Message,
		}
	}
	return &Diagnostic{
		Kind:        DiagnosticRuntime,
		RuntimeKind: "Error",
		Message:     err.Error(),
	}
}

func validateBalancedSyntax(src string) error {
	var stack []byte
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if escaped {
			escaped = false
			continue
		}
		if inSingle {
			if ch == '\\' {
				escaped = true
			} else if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '(', '[', '{':
			stack = append(stack, ch)
		case ')', ']', '}':
			if len(stack) == 0 {
				return fmt.Errorf("unexpected token '%c'", ch)
			}
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if (open == '(' && ch != ')') || (open == '[' && ch != ']') || (open == '{' && ch != '}') {
				return fmt.Errorf("mismatched token '%c'", ch)
			}
		}
	}
	if inSingle || inDouble {
		return errors.New("unterminated string literal")
	}
	if len(stack) > 0 {
		return fmt.Errorf("unclosed '%c'", stack[len(stack)-1])
	}
	return nil
}

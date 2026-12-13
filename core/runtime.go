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

// Extension contributes globals, module aliases, cached boot modules, and a scope identifier to a Runtime.
type Extension interface {
	ExtensionGlobals(run *Run) []NamedGlobal
	Modules() []ModuleAlias
	BootModules() []CompiledModule
	ScopeID() string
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

// NewRuntime starts a new RuntimeBuilder using the default Engine.
func NewRuntime() *RuntimeBuilder {
	return &RuntimeBuilder{
		engine: DefaultEngine(),
	}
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

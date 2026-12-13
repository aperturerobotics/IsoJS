package engine

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/vm"
)

func init() {
	core.SetDefaultEngine(New())
}

// Engine implements core.Engine using the compiler + vm pipeline.
type Engine struct {
	// Stdout receives console.log output (defaults to os.Stdout).
	Stdout io.Writer
}

// New returns a new Engine backed by the IsoJS compiler and VM.
func New() *Engine {
	return &Engine{Stdout: os.Stdout}
}

// Compile validates and parses source into an immutable core.Compiled handle.
func (e *Engine) Compile(source string) (core.Compiled, *core.Diagnostic) {
	if strings.TrimSpace(source) == "" {
		return core.Compiled{}, &core.Diagnostic{
			Kind:    core.DiagnosticSyntax,
			Message: "Code cannot be empty.",
		}
	}
	atoms := compiler.NewStrings()
	if _, err := compiler.Compile(source, false, atoms); err != nil {
		return core.Compiled{}, compileDiagnostic(source, err)
	}
	return core.Compiled{Source: source, Engine: e}, nil
}

// compileDiagnostic locates a compile error in source and, for a parse error, appends the program frame line and
// the source lines around it with a caret under the column.
func compileDiagnostic(source string, err *compiler.CompileError) *core.Diagnostic {
	// Errors without an offset (such as empty code) carry no location.
	d := &core.Diagnostic{Kind: core.DiagnosticSyntax, Message: err.Message}
	if err.Offset == nil {
		return d
	}

	// Locate the offset and append the frame line and, for a parse error, the code frame.
	line, col := compiler.LineCol(source, *err.Offset)
	d.Line, d.Column = &line, &col
	d.Location = &core.Location{Line: line, Column: col}
	d.Message += fmt.Sprintf("\n    at <program>:%d:%d", line, col)
	if err.Kind == compiler.DiagnosticParseError {
		d.Message += compiler.CodeFrame(source, *err.Offset)
	}
	return d
}

// CompileModule validates and parses a named JS module.
func (e *Engine) CompileModule(source, name string) (core.CompiledModule, *core.Diagnostic) {
	if strings.TrimSpace(source) == "" {
		return core.CompiledModule{}, &core.Diagnostic{
			Kind:    core.DiagnosticSyntax,
			Message: "Code cannot be empty.",
		}
	}
	atoms := compiler.NewStrings()
	if _, err := compiler.CompileModule(source, false, atoms); err != nil {
		return core.CompiledModule{}, &core.Diagnostic{
			Kind:    core.DiagnosticSyntax,
			Message: err.Message,
		}
	}
	return core.CompiledModule{Name: name, Source: source, Engine: e}, nil
}

// Execute compiles and executes compiled on a fresh VM with builtins and host globals.
func (e *Engine) Execute(compiled core.Compiled, cfg core.ExecuteConfig) core.Outcome {
	sess := NewSession(e.Stdout)
	for _, g := range cfg.Globals {
		sess.SetGlobal(g.Name, hostToVM(sess.vm, g.Value))
	}
	val, err := sess.Eval(compiled.Source)
	if err != nil {
		runtimeKind := "Error"
		msg := err.Error()
		if je, ok := err.(*JSError); ok {
			if je.Name != "" {
				runtimeKind = je.Name
			}
			if je.Message != "" {
				msg = je.Message
			}
		}
		if k, rest, ok := strings.Cut(msg, ": "); ok && strings.HasSuffix(k, "Error") {
			runtimeKind = k
			msg = rest
		}
		return core.Outcome{
			Diagnostic: &core.Diagnostic{
				Kind:        core.DiagnosticRuntime,
				RuntimeKind: runtimeKind,
				Message:     msg,
			},
		}
	}
	return core.Outcome{
		Data: core.Data{Value: vmToHost(sess.vm, val, 0)},
	}
}

// Session holds a persistent VM whose globals and top-level bindings survive
// across Eval calls (used for interactive REPLs and multi-turn evaluation).
type Session struct {
	vm           *vm.Vm
	stdout       io.Writer
	stderr       io.Writer
	// vars tracks top-level REPL variable names that persist across Eval calls.
	vars         map[string]vm.Value
	activeCtx    context.Context
	settleCh     chan asyncSettlement
	pendingAsync int
	natives      map[string]vm.NativeFn
}

// NewSession creates a fresh persistent JS execution session.
func NewSession(stdout io.Writer) *Session {
	return NewSessionWithConfig(SessionConfig{Stdout: stdout})
}

// VM returns the underlying *vm.Vm for inspection or host binding.
func (s *Session) VM() *vm.Vm { return s.vm }

// SetGlobal defines a named global on the session.
func (s *Session) SetGlobal(name string, val vm.Value) {
	a := s.vm.Atoms.Intern(name)
	s.vm.GlobalMap[a] = val
	s.vars[name] = val
}

// VarNames returns the names of user-defined bindings in the session.
func (s *Session) VarNames() []string {
	out := make([]string, 0, len(s.vars))
	for k := range s.vars {
		out = append(out, k)
	}
	return out
}

// Eval compiles and executes source in the persistent session, returning the
// result value (expressions automatically yield their value).
func (s *Session) Eval(source string) (vm.Value, error) {
	return s.EvalContext(context.Background(), source)
}

// Format formats a VM value for REPL display.
func (s *Session) Format(val vm.Value) string {
	return FormatValue(s.vm, val)
}

func wrapREPLSource(trimmed string, declared []string) (string, bool) {
	if len(declared) > 0 || strings.Contains(trimmed, "\n") ||
		strings.HasPrefix(trimmed, "if ") || strings.HasPrefix(trimmed, "if(") ||
		strings.HasPrefix(trimmed, "for ") || strings.HasPrefix(trimmed, "for(") ||
		strings.HasPrefix(trimmed, "while ") || strings.HasPrefix(trimmed, "while(") ||
		strings.HasPrefix(trimmed, "try ") || strings.HasPrefix(trimmed, "try{") ||
		strings.HasPrefix(trimmed, "throw ") || strings.HasPrefix(trimmed, "return ") ||
		strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "switch ") {
		return wrapREPLStatements(trimmed, declared), false
	}
	// Try compiling as a single expression returning its value.
	expr := strings.TrimSuffix(trimmed, ";")
	return "return (" + expr + ");", true
}

func wrapREPLStatements(trimmed string, declared []string) string {
	body := trimmed
	hasResult := false
	// If the final top-level semicolon-separated segment is an expression,
	// capture its value into __repl_result so multi-statement REPL lines print it.
	if head, tail, ok := splitTrailingExpr(trimmed); ok {
		body = head + "\nconst __repl_result = (" + tail + ");"
		hasResult = true
	}
	if len(declared) == 0 {
		if hasResult {
			return body + "\nreturn __repl_result;\n"
		}
		return trimmed
	}
	var b strings.Builder
	b.WriteString(body)
	b.WriteString("\nreturn { ")
	for i, name := range declared {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(name)
		b.WriteString(": ")
		b.WriteString(name)
	}
	if hasResult {
		b.WriteString(", __repl_result: __repl_result")
	}
	b.WriteString(" };\n")
	return b.String()
}

// splitTrailingExpr splits src into (prefix, lastExpr, true) when src ends with
// a trailing expression statement after a top-level ';' or '}'.
func splitTrailingExpr(src string) (string, string, bool) {
	s := strings.TrimSpace(src)
	s = strings.TrimSuffix(s, ";")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	// Find the last top-level ';' or '}' outside strings/nesting.
	depth := 0
	var quote byte
	escaped := false
	splitAt := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']':
			if depth > 0 {
				depth--
			}
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && i < len(s)-1 {
					splitAt = i + 1
				}
			}
		case ';':
			if depth == 0 && i < len(s)-1 {
				splitAt = i + 1
			}
		}
	}
	if splitAt <= 0 {
		return "", "", false
	}
	head := strings.TrimSpace(s[:splitAt])
	tail := strings.TrimSpace(s[splitAt:])
	if tail == "" {
		return "", "", false
	}
	for _, kw := range []string{"const ", "let ", "var ", "function ", "async function ", "class ", "if ", "if(", "for ", "for(", "while ", "while(", "try ", "try{", "throw ", "return ", "switch "} {
		if strings.HasPrefix(tail, kw) {
			return "", "", false
		}
	}
	return head, tail, true
}

// extractTopLevelNames extracts simple top-level let/const/var/function/class
// identifiers so REPL turns persist them across evaluations.
func extractTopLevelNames(src string) []string {
	var names []string
	seen := make(map[string]bool)
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	for _, line := range strings.Split(src, "\n") {
		l := strings.TrimSpace(line)
		for _, kw := range []string{"const ", "let ", "var ", "function ", "async function ", "class "} {
			if rest, ok := strings.CutPrefix(l, kw); ok {
				rest = strings.TrimSpace(rest)
				end := 0
				for end < len(rest) && (isIdentChar(rest[end])) {
					end++
				}
				if end > 0 {
					add(rest[:end])
				}
				break
			}
		}
	}
	return names
}

func isIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '$'
}

func hostToVM(v *vm.Vm, hv core.HostValue) vm.Value {
	switch hv.Kind {
	case core.KindUndefined:
		return vm.UndefValue()
	case core.KindNull:
		return vm.NullValue()
	case core.KindBool:
		return vm.BoolValue(hv.Bool)
	case core.KindNumber:
		return vm.NumValue(hv.Number)
	case core.KindString:
		return v.StrVal(hv.Str)
	case core.KindArray:
		items := make([]vm.Value, len(hv.Array))
		for i, el := range hv.Array {
			items[i] = hostToVM(v, el)
		}
		return v.NewArray(items)
	case core.KindObject:
		id := v.NewObject()
		for _, f := range hv.Object {
			v.Define(id, v.Atoms.Intern(f.Key), hostToVM(v, f.Value))
		}
		return vm.ObjValue(id)
	case core.KindFunction:
		return v.NewNativeFunc("host", func(vmInst *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			hArgs := make([]core.HostValue, len(args))
			for i, a := range args {
				hArgs[i] = vmToHost(vmInst, a, 0)
			}
			out, err := hv.Call(hArgs, &core.CallContext{})
			if err != nil {
				if f, ok := err.(core.Failure); ok && f.Kind != "" {
					return vm.ErrRes(vmInst.Failure(vmInst.Realm.TypeErrorProto, f.Kind+": "+f.Message, vm.DiagnosticExecutionFailure))
				}
				return vm.ErrRes(vmInst.TypeError(err.Error()))
			}
			return vm.Ok(hostToVM(vmInst, out))
		})
	default:
		return vm.UndefValue()
	}
}

// ToHost copies a VM value out to the host as the program result would cross.
func ToHost(v *vm.Vm, val vm.Value) core.HostValue { return vmToHost(v, val, 0) }

func vmToHost(v *vm.Vm, val vm.Value, depth int) core.HostValue {
	if depth > 32 {
		return core.Undefined()
	}
	switch val.Kind {
	case vm.KindUndef, vm.KindUninit:
		return core.Undefined()
	case vm.KindNull:
		return core.NullValue()
	case vm.KindBool:
		return core.BoolValue(val.Bool)
	case vm.KindNum:
		return core.NumberValue(val.Num)
	case vm.KindStr:
		return core.StringValue(v.Text(val.Str))
	case vm.KindObj:
		obj := v.Heap.Get(val.Obj)
		if obj.Kind == vm.ObjArray {
			items := make([]core.HostValue, len(obj.Items))
			for i, el := range obj.Items {
				items[i] = vmToHost(v, el, depth+1)
			}
			return core.ArrayValue(items)
		}
		var fields []core.ObjectField
		for _, p := range obj.Props.List {
			if p.Flags&vm.PropDefault != 0 {
				fields = append(fields, core.ObjectField{
					Key:   v.Atoms.Text(p.Key),
					Value: vmToHost(v, p.Value, depth+1),
				})
			}
		}
		return core.ObjectValue(fields...)
	default:
		return core.Undefined()
	}
}

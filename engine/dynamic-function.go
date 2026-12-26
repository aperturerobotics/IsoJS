package engine

import (
	"strings"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// defineDynamicFunction installs what SessionConfig.AllowDynamicFunction adds:
// a global Function that compiles its arguments, and AsyncFunction, which a
// program reaches as an async function's constructor.
func (s *Session) defineDynamicFunction() {
	v := s.vm
	s.SetGlobal("Function", s.dynamicFunction("Function", "function", v.Realm.FunctionProto))
	s.dynamicFunction("AsyncFunction", "async function", v.Realm.AsyncFunctionProto)
}

// dynamicFunction creates the constructor name of functions written with
// keyword, whose instances inherit from proto.
func (s *Session) dynamicFunction(name, keyword string, proto vm.Id) vm.Value {
	// The last argument is the body and those before it the parameters.
	ctor := s.RegisterNative(name, func(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
		var sb strings.Builder
		sb.Grow(len(keyword) + 20)
		sb.WriteString("return (")
		sb.WriteString(keyword)
		sb.WriteByte('(')
		var body string
		if len(args) > 0 {
			last := len(args) - 1
			for i := range last {
				text, err := v.ToString(args[i])
				if err != nil {
					return vm.ErrRes(v.ErrorValue(err))
				}
				if i > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(text)
			}
			text, err := v.ToString(args[last])
			if err != nil {
				return vm.ErrRes(v.ErrorValue(err))
			}
			body = text
		}
		sb.WriteString(") {\n")
		sb.WriteString(body)
		sb.WriteString("\n});")
		return s.runSource(v, sb.String())
	})
	v := s.vm
	v.Heap.Get(ctor.Obj()).Flags |= vm.FlagConstructor

	// Link the constructor and its prototype.
	v.Define(ctor.Obj(), v.Names.Prototype, vm.ObjValue(proto))
	v.Define(proto, v.Atoms.Intern("constructor"), ctor)
	return ctor
}

// runSource compiles src as a module body and returns what it returns.
func (s *Session) runSource(v *vm.Vm, src string) vm.Res {
	entry, cerr, err := loadSource(s.runContext(), v, src, compiler.Options{SyncModule: true})
	if cerr != nil {
		return vm.ErrRes(v.SyntaxError(cerr.Message))
	}
	if err != nil {
		return vm.ErrRes(v.Error(err.Error()))
	}
	return v.Call(entry, vm.UndefValue(), nil)
}

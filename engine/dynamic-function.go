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
		parts := make([]string, len(args), len(args)+1)
		for i, arg := range args {
			text, err := v.ToString(arg)
			if err != nil {
				return vm.ErrRes(v.ErrorValue(err))
			}
			parts[i] = text
		}
		if len(parts) == 0 {
			parts = append(parts, "")
		}
		last := len(parts) - 1
		return s.runSource(v, "return ("+keyword+"("+strings.Join(parts[:last], ", ")+") {\n"+parts[last]+"\n});")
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

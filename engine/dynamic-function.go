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
		return runSource(v, "return ("+keyword+"("+strings.Join(parts[:last], ", ")+") {\n"+parts[last]+"\n});")
	})
	v := s.vm
	v.Heap.Get(ctor.Obj()).Flags |= vm.FlagConstructor

	// Link the constructor and its prototype.
	v.Define(ctor.Obj(), v.Names.Prototype, vm.ObjValue(proto))
	v.Define(proto, v.Atoms.Intern("constructor"), ctor)
	return ctor
}

// runSource compiles src as a module body and returns what it returns.
func runSource(v *vm.Vm, src string) vm.Res {
	// Compile the source and load it into the VM.
	atoms := compiler.NewStrings()
	prog, cerr := compiler.CompileModule(src, false, atoms)
	if cerr != nil {
		return vm.ErrRes(v.SyntaxError(cerr.Message))
	}
	entry, err := AppendProgram(v, prog, atoms)
	if err != nil {
		return vm.ErrRes(v.Error(err.Error()))
	}

	// Run its entry closure.
	obj := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
	obj.SetClosure(&vm.ClosureData{Proto: entry, Home: vm.NoID})
	return v.Call(vm.ObjValue(v.Alloc(obj)), vm.UndefValue(), nil)
}

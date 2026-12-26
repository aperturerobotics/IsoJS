package engine

import (
	"context"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// loadSource compiles source and appends it to v, returning the closure of
// its entry. A session that defines globalThis runs standard JavaScript, so
// there the compiler accepts what psychoscript refuses. A syntax error comes
// back as the first error and any other as the second, such as ctx's own when
// it ends before the compile does.
func loadSource(ctx context.Context, v *vm.Vm, source string, opt compiler.Options) (vm.Value, *compiler.CompileError, error) {
	// Compile for the kind of session v is.
	opt.Standard, opt.Session = v.GlobalObj != vm.NoID, true
	atoms := compiler.NewStrings()
	prog, cerr := compiler.CompileContext(ctx, source, atoms, opt)
	if cerr != nil && cerr.Err != nil {
		return vm.UndefValue(), nil, cerr.Err
	}
	if cerr != nil {
		return vm.UndefValue(), cerr, nil
	}
	entry, err := loadEntry(v, prog, atoms)
	return entry, nil, err
}

// loadEntry appends prog to v and returns the closure of its entry.
func loadEntry(v *vm.Vm, prog *compiler.Program, atoms *compiler.Strings) (vm.Value, error) {
	// Append the program, then close its entry over nothing.
	entry, err := AppendProgram(v, prog, atoms)
	if err != nil {
		return vm.UndefValue(), err
	}
	obj := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
	obj.SetClosure(&vm.ClosureData{Proto: entry, Home: vm.NoID})
	return vm.ObjValue(v.Alloc(obj)), nil
}

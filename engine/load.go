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
// maxSessionCompileAtoms caps the cross-module atom table retained during a
// multi-module ImportModule pass before resetting.
const maxSessionCompileAtoms = 8192

// loadSource compiles source and appends it to s.vm using a reusable compiler
// string table and atom map when no compile is already in flight.
func (s *Session) loadSource(ctx context.Context, source string, opt compiler.Options) (vm.Value, *compiler.CompileError, error) {
	// Borrow the session's reusable string table unless a compile is active.
	if s.compiling {
		return loadSourceWithAtoms(ctx, s.vm, source, compiler.NewStrings(), nil, opt)
	}
	s.compiling = true
	defer func() {
		if s.esmImportDepth == 0 || s.compileAtoms.Len() > maxSessionCompileAtoms {
			s.compileAtoms.Reset()
			s.compileAtomMap = nil
		}
		s.compiling = false
	}()

	// Compile and lower with the persistent compiler-to-VM atom mapping.
	opt.Standard, opt.Session = s.vm.GlobalObj != vm.NoID, true
	prog, cerr := compiler.CompileContext(ctx, source, &s.compileAtoms, opt)
	if cerr != nil && cerr.Err != nil {
		return vm.UndefValue(), nil, cerr.Err
	}
	if cerr != nil {
		return vm.UndefValue(), cerr, nil
	}
	if need := s.compileAtoms.Len(); need > len(s.compileAtomMap) {
		grown := make([]vm.Atom, max(need, len(s.compileAtomMap)*2, 64))
		copy(grown, s.compileAtomMap)
		s.compileAtomMap = grown
	}
	entry, err := loadEntryWithAtomCache(s.vm, prog, &s.compileAtoms, s.compileAtomMap)
	return entry, nil, err
}

func loadSource(ctx context.Context, v *vm.Vm, source string, opt compiler.Options) (vm.Value, *compiler.CompileError, error) {
	return loadSourceWithAtoms(ctx, v, source, compiler.NewStrings(), nil, opt)
}

// loadSourceWithAtoms compiles source with atoms and appends it to v.
func loadSourceWithAtoms(
	ctx context.Context,
	v *vm.Vm,
	source string,
	atoms *compiler.Strings,
	atomCache []vm.Atom,
	opt compiler.Options,
) (vm.Value, *compiler.CompileError, error) {
	// Compile for the kind of session v is.
	opt.Standard, opt.Session = v.GlobalObj != vm.NoID, true
	prog, cerr := compiler.CompileContext(ctx, source, atoms, opt)
	if cerr != nil && cerr.Err != nil {
		return vm.UndefValue(), nil, cerr.Err
	}
	if cerr != nil {
		return vm.UndefValue(), cerr, nil
	}
	entry, err := loadEntryWithAtomCache(v, prog, atoms, atomCache)
	return entry, nil, err
}

// loadEntry appends prog to v and returns the closure of its entry.
func loadEntry(v *vm.Vm, prog *compiler.Program, atoms *compiler.Strings) (vm.Value, error) {
	return loadEntryWithAtomCache(v, prog, atoms, nil)
}

// loadEntryWithAtomCache lowers prog with an optional reusable atom cache and
// appends it to v, returning the entry closure.
func loadEntryWithAtomCache(v *vm.Vm, prog *compiler.Program, atoms *compiler.Strings, atomCache []vm.Atom) (vm.Value, error) {
	// Lower and append the program, then close its entry over nothing.
	vp, err := translateProgramWithAtomCache(v, prog, atoms, atomCache)
	if err != nil {
		return vm.UndefValue(), err
	}
	entry := v.AppendProgram(vp)
	obj := vm.NewObj(v.Realm.FunctionProto, vm.ObjClosure)
	obj.SetClosure(&vm.ClosureData{Proto: entry, Home: vm.NoID})
	return vm.ObjValue(v.Alloc(obj)), nil
}

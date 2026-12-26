package engine

import (
	"context"
	"io"

	"github.com/aperturerobotics/isojs/vm"
)

// Session holds a persistent VM whose globals and top-level bindings survive
// across Eval calls (used for interactive REPLs and multi-turn evaluation).
type Session struct {
	vm     *vm.Vm
	stdout io.Writer
	stderr io.Writer
	// vars tracks top-level REPL variable names that persist across Eval calls.
	vars      map[string]vm.Value
	activeCtx context.Context
	settleCh  chan asyncSettlement
	// pendingAsync is each promise an async native returned that its
	// goroutine has not settled yet; the set keeps each a root.
	pendingAsync   map[vm.Id]struct{}
	natives        map[string]vm.NativeFn
	moduleResolver ModuleResolver
	esmModules     map[string]*esmRecord
	// loader caches the modules that require and import returned.
	loader *moduleLoader
	// restores counts the snapshots the session was restored from.
	restores uint64
}

// NewSession creates a fresh persistent JS execution session.
func NewSession(stdout io.Writer) *Session {
	return NewSessionWithConfig(SessionConfig{Stdout: stdout})
}

// VM returns the underlying *vm.Vm for inspection or host binding.
func (s *Session) VM() *vm.Vm { return s.vm }

// runContext returns the context of the run in progress, under which it compiles
// what it loads, or a background context outside a run.
func (s *Session) runContext() context.Context {
	if s.activeCtx == nil {
		return context.Background()
	}
	return s.activeCtx
}

// SetGlobal defines a named global on the session.
func (s *Session) SetGlobal(name string, val vm.Value) {
	a := s.vm.Atoms.Intern(name)
	s.vm.GlobalMap[a] = val
	s.vars[name] = val
	if s.vm.GlobalObj != vm.NoID {
		s.vm.Define(s.vm.GlobalObj, a, val)
	}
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

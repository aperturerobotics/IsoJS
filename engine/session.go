package engine

import (
	"context"
	"io"
	"maps"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// Session holds a persistent VM whose globals and top-level bindings survive
// across Eval calls. A session can collect between runs. Before another run,
// retain any result still needed by the host with SetGlobal, Vm.Hold or
// Vm.AddRoots.
type Session struct {
	vm     *vm.Vm
	stdout io.Writer
	stderr io.Writer
	// vars is the names that SetGlobal and Eval turns bound. The VM holds
	// their values, which closures may change between turns.
	vars      map[string]struct{}
	activeCtx context.Context
	settleCh  chan asyncSettlement
	// pendingAsync is each promise an async native returned that its
	// goroutine has not settled yet; the set keeps each a root.
	pendingAsync   map[vm.Id]struct{}
	natives        map[string]vm.NativeFn
	moduleResolver ModuleResolver
	esmModules     map[string]*esmRecord
	// esmAliases maps resolved path candidates to canonical module IDs when a
	// resolver rewrites a path specifier (e.g. adding a file extension).
	esmAliases map[string]string
	// esmResolved maps exact (referrer, specifier) pairs to canonical module IDs
	// for non-path specifiers so repeated bare imports skip resolver reads.
	esmResolved map[esmSpecKey]string
	// esmLoads counts the modules compiled for esmModules.
	esmLoads uint64
	// esmImportFn is the shared native handler for per-module %import hooks.
	esmImportFn vm.NativeFn
	// esmImportDepth counts active top-level ImportModule calls so compileAtoms
	// and compileAtomMap stay warm across a multi-module graph and release on exit.
	esmImportDepth int
	// compileAtoms is a reusable compiler string table for loadSource.
	compileAtoms compiler.Strings
	// compileAtomMap maps compiler.Atom indices in compileAtoms to vm.Atom+1.
	compileAtomMap []vm.Atom
	// compiling guards compileAtoms against accidental reentrant use.
	compiling bool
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

// runError returns the error of a run under ctx that failed with err, where
// loads is esmLoads as the run started. The program sees a canceled import or
// compile as an exception of its own, which loses the context's error, so a run
// that fails once ctx has ended fails with ctx's error, unless a limit stopped
// it. It must run before the interrupt is cleared.
//
// A run stopped from outside also leaves none of the modules it compiled in the
// cache. An importer does not wait for a module that awaits, so even one that
// finished may hold the namespace of one that never will.
func (s *Session) runError(ctx context.Context, loads uint64, err error) error {
	// A run that ended by itself keeps its modules and its error.
	if err == nil || ctx.Err() == nil && !s.vm.IsInterrupted() && s.vm.Fatal == nil {
		return err
	}

	// Forget the run's modules and prune cached aliases that pointed to them.
	maps.DeleteFunc(s.esmModules, func(_ string, rec *esmRecord) bool { return rec.load > loads })
	maps.DeleteFunc(s.esmAliases, func(_ string, id string) bool { _, ok := s.esmModules[id]; return !ok })
	maps.DeleteFunc(s.esmResolved, func(_ esmSpecKey, id string) bool { _, ok := s.esmModules[id]; return !ok })
	if ctx.Err() != nil && s.vm.Fatal == nil {
		return ctx.Err()
	}
	return err
}

// recordVar tracks name as a session global, allocating the map on first write.
func (s *Session) recordVar(name string) {
	if s.vars == nil {
		s.vars = make(map[string]struct{})
	}
	s.vars[name] = struct{}{}
}

// recordNative registers fn under name for snapshot rebinding, allocating the
// map on first write.
func (s *Session) recordNative(name string, fn vm.NativeFn) {
	if s.natives == nil {
		s.natives = make(map[string]vm.NativeFn)
	}
	s.natives[name] = fn
}

// SetGlobal defines a named global on the session.
func (s *Session) SetGlobal(name string, val vm.Value) {
	s.vm.Global(name, val)
	s.recordVar(name)
	if s.vm.GlobalObj != vm.NoID {
		s.vm.Define(s.vm.GlobalObj, s.vm.Atoms.Intern(name), val)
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

// startRun reclaims garbage from previous runs before allocating the next
// entry closure. A reentrant evaluation is not a session boundary.
func (s *Session) collectBetweenRuns() {
	if s.activeCtx == nil {
		s.vm.HostSafe(s.vm.CollectBetweenRuns)
	}
}

func (s *Session) startRun() {
	s.collectBetweenRuns()
	s.vm.StartRun()
}

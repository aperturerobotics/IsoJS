package sessions

import (
	"context"
	"io"

	"github.com/aperturerobotics/isojs/collector"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// Session is a durable multi-call JavaScript session backed by engine.Session
// and vm.Vm.
type Session struct {
	// sess is the underlying persistent engine session.
	sess *engine.Session
}

// NewSession constructs a fresh durable Session configured by cfg.
func NewSession(cfg engine.SessionConfig) *Session {
	if cfg.Stdout == nil {
		cfg.Stdout = io.Discard
	}
	return &Session{sess: engine.NewSessionWithConfig(cfg)}
}

// StartSession creates a new durable Session and evaluates code.
func StartSession(code string, cfg engine.SessionConfig) (*Session, Val, error) {
	s := NewSession(cfg)
	val, err := s.Eval(code)
	return s, val, err
}

// RestoreSession rebuilds a durable Session from snapshot bytes produced by
// Save.
func RestoreSession(snapshot []byte, cfg engine.SessionConfig) (*Session, error) {
	s := NewSession(cfg)
	if err := s.sess.RestoreSnapshot(snapshot); err != nil {
		return nil, err
	}
	return s, nil
}

// EngineSession returns the underlying *engine.Session.
func (s *Session) EngineSession() *engine.Session { return s.sess }

// VM returns the underlying *vm.Vm.
func (s *Session) VM() *vm.Vm { return s.sess.VM() }

// Eval compiles and evaluates source in the persistent session.
func (s *Session) Eval(source string) (Val, error) {
	val, err := s.sess.Eval(source)
	if err != nil {
		return Undefined(), err
	}
	return ValOf(val), nil
}

// EvalContext compiles and evaluates source under ctx.
func (s *Session) EvalContext(ctx context.Context, source string) (Val, error) {
	val, err := s.sess.EvalContext(ctx, source)
	if err != nil {
		return Undefined(), err
	}
	return ValOf(val), nil
}

// EvalModule compiles and evaluates source as a module in the session.
func (s *Session) EvalModule(source string) (Val, error) {
	val, err := s.sess.EvalModule(source)
	if err != nil {
		return Undefined(), err
	}
	return ValOf(val), nil
}

// Call invokes the global function named name with args.
func (s *Session) Call(name string, args ...Val) (Val, error) {
	// Reject calls on a session whose VM is already fatal.
	v := s.sess.VM()
	if v.Fatal != nil {
		return Undefined(), &ThrownError{Val: Undefined(), Message: v.Fatal.Message}
	}

	// Look up the global callee and convert positional arguments.
	target, ok := v.LookupGlobal(v.Atoms.Intern(name))
	if !ok || !v.IsCallable(target) {
		ev := v.TypeError("The session has no function " + name + ".")
		return Undefined(), &ThrownError{Val: ValOf(ev), Message: engine.FormatValue(v, ev)}
	}
	rawArgs := make([]vm.Value, len(args))
	for i, a := range args {
		rawArgs[i] = a.v
	}

	// Reset per-turn budgets and reclaim idle garbage when no caller Val args are unrooted.
	v.StartRun()
	if len(args) == 0 {
		v.HostSafe(v.CollectBetweenRuns)
	}

	// Invoke under HostSafe and keep out rooted while draining queued microtasks.
	var out vm.Value
	var callErr error
	v.HostSafe(func() {
		// Invoke the resolved global function and translate any thrown error.
		res := v.Call(target, vm.UndefValue(), rawArgs)
		if res.IsErr {
			callErr = &ThrownError{Val: ValOf(res.Err), Message: engine.FormatValue(v, res.Err)}
			return
		}

		// Hold out across RunJobs so GC cannot collect or ruin the return value.
		out = res.Value
		mark := v.Hold(out)
		err := v.RunJobs()
		v.Release(mark)
		if err != nil {
			ev := v.ErrorValue(err)
			callErr = &ThrownError{Val: ValOf(ev), Message: err.Error()}
		}
	})
	if callErr != nil {
		return Undefined(), callErr
	}
	return ValOf(out), nil
}

// Save serializes the session VM state into a binary snapshot.
func (s *Session) Save() ([]byte, error) {
	return s.sess.SaveSnapshot()
}

// IsFatal reports whether the session VM terminated with a fatal error.
func (s *Session) IsFatal() bool {
	return s.sess == nil || s.sess.VM().Fatal != nil
}

// HeapStats returns live heap accounting for the session VM.
func (s *Session) HeapStats() collector.HeapStats {
	var stats collector.HeapStats
	if s.sess != nil {
		stats.PublishFrom(s.sess.VM())
	}
	return stats
}

// Close interrupts the session VM if still active.
func (s *Session) Close() {
	if s.sess != nil {
		s.sess.Interrupt()
	}
}

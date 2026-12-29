package sessions

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/collector"
	"github.com/aperturerobotics/isojs/engine"
	"github.com/aperturerobotics/isojs/vm"
)

// lineBuffer captures console output lines for LiveSession.TakeLogs.
type lineBuffer struct {
	mtx sync.Mutex
	buf bytes.Buffer
	dst io.Writer
}

// Write appends p to the line buffer and forwards it to dst when set.
func (b *lineBuffer) Write(p []byte) (int, error) {
	// Buffer the written bytes under the lock before forwarding.
	b.mtx.Lock()
	b.buf.Write(p)
	dst := b.dst
	b.mtx.Unlock()
	if dst != nil {
		_, _ = dst.Write(p)
	}
	return len(p), nil
}

func (b *lineBuffer) takeLines() []string {
	// Drain accumulated output under the lock.
	b.mtx.Lock()
	text := b.buf.String()
	b.buf.Reset()
	b.mtx.Unlock()
	if text == "" {
		return nil
	}

	// Split the drained text into lines.
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// LiveSession is a single-thread live VM session backed by engine.Session and
// vm.Vm, supporting pinned Root handles, direct HostCtx calls, and typed host
// data.
type LiveSession struct {
	// sess is the backing persistent engine session.
	sess *engine.Session
	// roots holds pinned GC roots registered with the VM.
	roots *LiveRoots
	// logs captures console output written during session calls.
	logs *lineBuffer
	// data stores typed host values keyed by reflect.Type.
	data map[reflect.Type]any
}

// NewLiveSession constructs a LiveSession with GC root registration wired to
// its underlying vm.Vm.
func NewLiveSession(cfg engine.SessionConfig) *LiveSession {
	// Tee console output into a line buffer while preserving any caller writer.
	logs := &lineBuffer{dst: cfg.Stdout}
	cfg.Stdout = logs
	if cfg.Stderr == nil {
		cfg.Stderr = logs
	}
	sess := engine.NewSessionWithConfig(cfg)
	roots := NewLiveRoots()
	sess.VM().AddRoots(roots.Visit)
	return &LiveSession{
		sess:  sess,
		roots: roots,
		logs:  logs,
	}
}

// StartLiveSession creates a LiveSession and evaluates code.
func StartLiveSession(code string, cfg engine.SessionConfig) (*LiveSession, error) {
	ls := NewLiveSession(cfg)
	if _, err := ls.Eval(code); err != nil {
		return ls, err
	}
	return ls, nil
}

// EngineSession returns the underlying *engine.Session.
func (s *LiveSession) EngineSession() *engine.Session { return s.sess }

// VM returns the underlying *vm.Vm.
func (s *LiveSession) VM() *vm.Vm { return s.sess.VM() }

// Enter runs f directly inside the live VM under the session limits.
func (s *LiveSession) Enter(f func(*HostCtx)) error {
	return s.EnterWith(s.sess.VM().Limits, f)
}

// EnterWith runs f inside the live VM under temporary limits, restoring the
// session limits afterward even on panic.
func (s *LiveSession) EnterWith(limits vm.Limits, f func(*HostCtx)) error {
	// Abort immediately when the VM is already fatal.
	v := s.sess.VM()
	if v.Fatal != nil {
		return errors.New(v.Fatal.Message)
	}

	// Swap limits for the call and restore them regardless of outcome.
	prevLimits := v.Limits
	v.Limits = limits
	defer func() {
		v.Limits = prevLimits
	}()

	// Run f under HostUnsafe so unrooted Val locals stay safe across VM calls,
	// converting any panic into a sticky fatal error.
	panicked := false
	v.StartRun()
	v.HostUnsafe(func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		ctx := NewHostCtx(s.sess, s.roots)
		f(ctx)
	})

	// Drain microtasks under HostSafe after f returns and surviving values are rooted.
	if !panicked && v.Fatal == nil {
		v.HostSafe(func() {
			_ = v.RunJobs()
		})
	}

	// Record a sticky fatal error when the host callback panicked.
	if panicked && v.Fatal == nil {
		v.Fatal = &vm.FatalError{
			Kind:    vm.DiagnosticExecutionFailure,
			Message: "The host panicked during a live session call.",
		}
	}
	if v.Fatal != nil {
		return errors.New(v.Fatal.Message)
	}
	return nil
}

// Eval compiles and evaluates source in the live session.
func (s *LiveSession) Eval(source string) (Val, error) {
	val, err := s.sess.Eval(source)
	if err != nil {
		return Undefined(), err
	}
	return ValOf(val), nil
}

// EvalModule compiles and evaluates source as a module in the live session.
func (s *LiveSession) EvalModule(source string) (Val, error) {
	val, err := s.sess.EvalModule(source)
	if err != nil {
		return Undefined(), err
	}
	return ValOf(val), nil
}

// Root pins v so garbage collection retains it across calls.
func (s *LiveSession) Root(v Val) (Root, bool) {
	return s.roots.Insert(v.v)
}

// Unroot unpins a slice of Root handles in O(1) per root.
func (s *LiveSession) Unroot(roots []Root) {
	for _, r := range roots {
		s.roots.Remove(r)
	}
}

// SetData stores a typed host value on this LiveSession, replacing any
// previous value of the same reflect.Type.
func (s *LiveSession) SetData(val any) {
	// Ignore nil values.
	if val == nil {
		return
	}

	// Store the value indexed by its concrete reflect.Type.
	if s.data == nil {
		s.data = make(map[reflect.Type]any)
	}
	s.data[reflect.TypeOf(val)] = val
}

// WithData passes the stored host value of type typ to f, returning false when
// absent.
func (s *LiveSession) WithData(typ reflect.Type, f func(any)) bool {
	val, ok := s.data[typ]
	if !ok {
		return false
	}
	f(val)
	return true
}

// WithDataMut passes a pointer to the stored host value of type typ to f for
// in-place updates.
func (s *LiveSession) WithDataMut(typ reflect.Type, f func(*any)) bool {
	// Look up the stored entry before mutating it in place.
	val, ok := s.data[typ]
	if !ok {
		return false
	}
	f(&val)
	s.data[typ] = val
	return true
}

// TakeLogs drains and returns all lines logged via console.* since the last
// call.
func (s *LiveSession) TakeLogs() []string {
	if s.logs == nil {
		return nil
	}
	return s.logs.takeLines()
}

// HeapBytes measures and returns the live reachable heap bytes of this
// session.
func (s *LiveSession) HeapBytes() uint64 {
	return s.sess.VM().MeasureLiveBytes()
}

// HeapStats returns live heap accounting for the session VM.
func (s *LiveSession) HeapStats() collector.HeapStats {
	var stats collector.HeapStats
	stats.PublishFrom(s.sess.VM())
	return stats
}

// CollectGarbage runs a full mark-and-sweep cycle on the session VM.
func (s *LiveSession) CollectGarbage() {
	v := s.sess.VM()
	v.HostSafe(v.CollectNow)
}

// IsFatal reports whether the live session terminated with a fatal error.
func (s *LiveSession) IsFatal() bool {
	return s.sess == nil || s.sess.VM().Fatal != nil
}

// Close releases pinned roots and typed host data on this LiveSession.
func (s *LiveSession) Close() {
	if s.roots != nil {
		s.roots.Clear()
	}
	clear(s.data)
	s.data = nil
	if s.sess != nil {
		s.sess.Interrupt()
	}
}

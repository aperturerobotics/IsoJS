package mobile

import (
	"fmt"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/core"
)

// DefaultInputName is the default global function name through which a Program reads its JSON input.
const DefaultInputName = "__input"

// RunOptions configures resource limits and line mapping for a single run. All limits are off by default.
type RunOptions struct {
	// TimeoutMs is the active time the run may take in milliseconds (at least 1).
	TimeoutMs *uint64
	// MaxOutputBytes caps the JSON or encoded byte length of the result.
	MaxOutputBytes *uint64
	// MaxHeapBytes caps the reachable heap size of the run.
	MaxHeapBytes *uint64
	// ProgramLines identifies the 1-based inclusive line range belonging to the user's program.
	ProgramLines *ProgramLines
}

// ProgramLines specifies the 1-based inclusive line range [First, Last] of a program within its source.
type ProgramLines struct {
	First uint32
	Last  uint32
}

// Program is a script compiled once and safe to run concurrently from multiple goroutines.
// Each run executes in its own VM, reads JSON input via inputName, and returns its completion value.
type Program struct {
	compiled  core.Compiled
	inputName string
	firstLine string
}

// NewProgram compiles source and returns a reusable Program.
// If inputName is empty, DefaultInputName ("__input") is used.
func NewProgram(source string, inputName string) (*Program, error) {
	// Compile the source and capture its first line for encoder pre-flight checks.
	if inputName == "" {
		inputName = DefaultInputName
	}
	compiled, diag := core.NewRuntime().Compile(source)
	if diag != nil {
		return nil, FromDiagnostic(diag, nil, nil)
	}
	firstLine, _, _ := strings.Cut(source, "\n")
	return &Program{
		compiled:  compiled,
		inputName: inputName,
		firstLine: firstLine,
	}, nil
}

// Run executes the program with inputJSON behind its input function and returns the completion value as JSON.
func (p *Program) Run(inputJSON string, options RunOptions) (string, error) {
	s, err := newTextSlot(inputJSON, &options)
	if err != nil {
		return "", err
	}
	return p.runJSON(s, options)
}

// RunBytes executes the program with encoder's emit global beside the input function and returns encoded bytes.
func (p *Program) RunBytes(inputJSON string, encoder *ValueEncoder, options RunOptions) ([]byte, error) {
	s, err := newTextSlot(inputJSON, &options)
	if err != nil {
		return nil, err
	}
	return p.runBytes(s, options, encoder)
}

// Session creates a RunSession whose runs share fieldsJSON (a JSON object parsed once) ahead of each run's input.
func (p *Program) Session(fieldsJSON string) (*RunSession, error) {
	fields, err := parseObject(fieldsJSON, "the session's fields")
	if err != nil {
		return nil, err
	}
	return &RunSession{
		program: p,
		fields:  fields,
	}, nil
}

// StartLive launches the program as a background LiveRun with optional transport and encoder.
func (p *Program) StartLive(
	inputJSON string,
	handler LiveHandler,
	options LiveOptions,
	transport FetchTransport,
	encoder *ValueEncoder,
) (*LiveRun, error) {
	// Validate the program with the encoder before starting the background run.
	if encoder != nil {
		if err := p.checkEncoder(encoder); err != nil {
			return nil, err
		}
	}
	run, err := StartLiveRun(
		p.compiled,
		p.inputName,
		inputJSON,
		handler,
		options,
		transport,
		encoder,
	)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// RunSession executes a Program repeatedly while reusing shared JSON object fields parsed once.
// It is safe for concurrent use across goroutines.
type RunSession struct {
	program *Program
	fields  []core.HostField
}

// Run executes the program with the session's shared fields followed by inputJSON's fields.
func (s *RunSession) Run(inputJSON string, options RunOptions) (string, error) {
	sl, err := s.newSlot(inputJSON, &options)
	if err != nil {
		return "", err
	}
	return s.program.runJSON(sl, options)
}

// RunBytes executes RunBytes with the session's shared fields followed by inputJSON's fields.
func (s *RunSession) RunBytes(inputJSON string, encoder *ValueEncoder, options RunOptions) ([]byte, error) {
	sl, err := s.newSlot(inputJSON, &options)
	if err != nil {
		return nil, err
	}
	return s.program.runBytes(sl, options, encoder)
}

func (s *RunSession) newSlot(inputJSON string, options *RunOptions) (*slot, *IsoJSError) {
	// Validate run options and merge shared fields ahead of the per-run object fields.
	if err := checkOptions(options); err != nil {
		return nil, err
	}
	own, err := parseObject(inputJSON, "the input")
	if err != nil {
		return nil, err
	}
	combined := mergeFields(s.fields, own)
	return &slot{
		sharedFields: s.fields,
		text:         inputJSON,
		isParts:      true,
		first:        &combined,
	}, nil
}

func checkOptions(options *RunOptions) *IsoJSError {
	if options.TimeoutMs != nil && *options.TimeoutMs == 0 {
		return &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: "timeout_ms must be at least 1",
		}
	}
	return nil
}

func checkOutputLimit(length int, what string, options *RunOptions) *IsoJSError {
	if options.MaxOutputBytes != nil && uint64(length) > *options.MaxOutputBytes {
		return &IsoJSError{
			Kind:           ErrorOutputTooLarge,
			ReasonText:     fmt.Sprintf("the result is %d bytes %s, over the limit of %d", length, what, *options.MaxOutputBytes),
			MaxOutputBytes: *options.MaxOutputBytes,
		}
	}
	return nil
}

func parseObject(text string, what string) ([]core.HostField, *IsoJSError) {
	// Parse the JSON text and require the root value to be an object.
	val, err := ParseInput(text)
	if err != nil {
		return nil, &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: fmt.Sprintf("%s isn't JSON: %v", what, err),
		}
	}
	if val.Kind != core.KindObject {
		return nil, &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: fmt.Sprintf("%s must be a JSON object", what),
		}
	}
	return val.Object, nil
}

func refused(f core.Failure) *IsoJSError {
	return &IsoJSError{
		Kind:        ErrorRuntime,
		RuntimeKind: f.Kind,
		ReasonText:  f.Message,
	}
}

// emittedState is what one RunBytes shares between its emit calls and its result.
type emittedState struct {
	mu     sync.Mutex
	step   EncodeStep
	thrown *Thrown
	// ended is the failure of an emit call's RejectEnd, which ends the run untouched.
	ended *core.Failure
}

func (p *Program) checkEncoder(encoder *ValueEncoder) *IsoJSError {
	if f := encoder.Check(p.firstLine); f != nil {
		return refused(*f)
	}
	return nil
}

func (p *Program) runJSON(s *slot, options RunOptions) (string, error) {
	// Execute the program, serialize the result as JSON, and enforce max_output_bytes.
	data, err := p.execute(s, &options, nil, nil)
	if err != nil {
		return "", err
	}
	out := data.ToJSONString()
	if limitErr := checkOutputLimit(len(out), "of JSON", &options); limitErr != nil {
		return "", limitErr
	}
	return out, nil
}

func (p *Program) runBytes(s *slot, options RunOptions, encoder *ValueEncoder) ([]byte, error) {
	// Validate the encoder and pre-flight check the program before allocating an encoding step.
	if encoder == nil {
		return nil, &IsoJSError{Kind: ErrorInvalidInput, ReasonText: "encoder must not be nil"}
	}
	if err := p.checkEncoder(encoder); err != nil {
		return nil, err
	}

	input := core.Undefined()
	if s.first != nil {
		input = s.first.Clone()
	}
	state := &emittedState{
		step:   encoder.Step(input),
		thrown: &Thrown{},
	}

	data, runErr := p.execute(s, &options, encoder, state)

	// An emitted failure takes precedence over whatever the run itself returned.
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.ended != nil {
		return nil, refused(*state.ended)
	}
	if f := state.step.Failure(); f != nil {
		return nil, refused(*f)
	}
	if runErr != nil {
		state.thrown.Name(runErr)
		return nil, runErr
	}
	encoded, fail := state.step.Finish(data)
	if fail != nil {
		return nil, refused(*fail)
	}
	if limitErr := checkOutputLimit(len(encoded), "encoded", &options); limitErr != nil {
		return nil, limitErr
	}
	return encoded, nil
}

func (p *Program) execute(
	s *slot,
	options *RunOptions,
	encoder *ValueEncoder,
	emitted *emittedState,
) (core.Data, *IsoJSError) {
	// Configure function translation and optional depth limit based on whether an encoder is active.
	translate := core.Translate{Functions: core.TranslateError}
	var maxValueDepth *uint32
	var emitName string
	if encoder != nil && emitted != nil {
		translate.Functions = core.TranslateMark
		maxValueDepth = encoder.MaxValueDepth()
		emitName = encoder.EmitName()
	}

	var slotMu sync.Mutex
	inputName := p.inputName

	// Build the per-run runtime with the input global and optional emit global.
	rt := core.NewRuntime().
		WithTranslate(translate).
		WithGlobals(func(_ *core.Run) []core.NamedGlobal {
			// Register the input function and, when encoding, the emit global.
			inputFn := core.FunctionValue(func(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
				// Reject marked script functions passed to the input global before reading the slot.
				if emitted != nil {
					for idx, arg := range args {
						if marked(arg) {
							return core.Undefined(), core.Throw(emitted.thrown.Function(inputName, idx+1))
						}
					}
				}
				slotMu.Lock()
				val := s.read()
				slotMu.Unlock()
				return val, nil
			})

			globals := []core.NamedGlobal{{Name: inputName, Value: inputFn}}
			if emitted != nil {
				emitFn := core.FunctionValue(func(args []core.HostValue, _ *core.CallContext) (core.HostValue, error) {
					// Forward emitted arguments to the active EncodeStep under its lock.
					emitted.mu.Lock()
					rej := emitted.step.Emit(args)
					if rej != nil && rej.Kind == RejectEnd {
						emitted.ended = &rej.Failure
					}
					emitted.mu.Unlock()
					if rej == nil {
						return core.Undefined(), nil
					}
					if thrown, ok := emitted.thrown.Throw(*rej, emitName); ok {
						return core.Undefined(), core.Throw(thrown)
					}
					return core.Undefined(), rej.Failure
				})
				globals = append(globals, core.NamedGlobal{Name: emitName, Value: emitFn})
			}
			return globals
		}).
		WithLimits(core.Limits{
			TimeoutMs:     options.TimeoutMs,
			MaxHeapBytes:  options.MaxHeapBytes,
			MaxValueDepth: maxValueDepth,
		})

	if options.ProgramLines != nil {
		rt = rt.WithProgramLines(options.ProgramLines.First, options.ProgramLines.Last)
	}

	outcome := rt.Execute(p.compiled)
	if outcome.Diagnostic != nil {
		return core.Data{}, FromDiagnostic(outcome.Diagnostic, options.TimeoutMs, options.MaxHeapBytes)
	}
	return outcome.Data, nil
}

// slot holds the pre-parsed input value for the first read and the source needed to rebuild it on later reads.
type slot struct {
	sharedFields []core.HostField
	text         string
	isParts      bool
	first        *core.HostValue
}

func newTextSlot(inputJSON string, options *RunOptions) (*slot, *IsoJSError) {
	// Validate run options and eagerly parse inputJSON so syntax errors surface before execution.
	if err := checkOptions(options); err != nil {
		return nil, err
	}
	parsed, err := ParseInput(inputJSON)
	if err != nil {
		return nil, &IsoJSError{
			Kind:       ErrorInvalidInput,
			ReasonText: fmt.Sprintf("the input isn't JSON: %v", err),
		}
	}
	return &slot{
		text:  inputJSON,
		first: &parsed,
	}, nil
}

func (s *slot) read() core.HostValue {
	// Hand over the pre-parsed value on the first read, and rebuild from source on subsequent reads.
	if s.first != nil {
		val := *s.first
		s.first = nil
		return val
	}
	if !s.isParts {
		val, err := ParseInput(s.text)
		if err != nil {
			return core.Undefined()
		}
		return val
	}
	var own []core.HostField
	if val, err := ParseInput(s.text); err == nil && val.Kind == core.KindObject {
		own = val.Object
	}
	return mergeFields(s.sharedFields, own)
}

func mergeFields(shared []core.HostField, own []core.HostField) core.HostValue {
	// Clone shared fields so each run receives an independent copy ahead of its own fields.
	merged := make([]core.HostField, 0, len(shared)+len(own))
	for _, f := range shared {
		merged = append(merged, core.HostField{Key: f.Key, Value: f.Value.Clone()})
	}
	merged = append(merged, own...)
	return core.ObjectValue(merged...)
}

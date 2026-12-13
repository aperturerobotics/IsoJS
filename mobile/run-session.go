package mobile

import (
	"github.com/aperturerobotics/isojs/core"
)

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

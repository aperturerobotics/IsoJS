package mobile

import (
	"fmt"

	"github.com/aperturerobotics/isojs/core"
)

// ValueEncoder is an encoder for Program.RunBytes and live runs (see EncodeValues).
type ValueEncoder struct {
	values EncodeValues
}

// NewValueEncoder wraps values in a ValueEncoder.
func NewValueEncoder(values EncodeValues) *ValueEncoder {
	return &ValueEncoder{values: values}
}

// EmitName returns the host global RunBytes defines for the program's output.
func (e *ValueEncoder) EmitName() string {
	return e.values.EmitName()
}

// MaxValueDepth returns the encoder's value nesting limit, or nil for the default.
func (e *ValueEncoder) MaxValueDepth() *uint32 {
	return e.values.MaxValueDepth()
}

// Check checks a program's first line before it runs.
func (e *ValueEncoder) Check(firstLine string) *core.Failure {
	return e.values.Check(firstLine)
}

// Step starts one RunBytes for a run with input.
func (e *ValueEncoder) Step(input core.HostValue) EncodeStep {
	return e.values.Step(input)
}

// Live starts the posts of a live run.
func (e *ValueEncoder) Live(ctx LiveContext) EncodePosts {
	return e.values.Live(ctx)
}

// String names the encoder by its emit global.
func (e *ValueEncoder) String() string {
	return fmt.Sprintf("ValueEncoder(%s)", e.values.EmitName())
}

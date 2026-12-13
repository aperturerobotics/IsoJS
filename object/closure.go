package object

import (
	"github.com/aperturerobotics/isojs/value"
)

// Closure is a program function: its prototype, captured cells, and bindings.
type Closure struct {
	// Proto and Upvals are shared, not copied, by Clone.
	Proto *FuncProto
	// Upvals holds the captured cells.
	Upvals []uint32
	// This is the this an arrow function keeps from the frame that made it.
	This value.Value
	// Home is the object a method was defined on, which super reads from;
	// undefined for others.
	Home value.Value
	// Fields is a class constructor's instance field initializer, or for a
	// function of built-in code, the source offset of the program's call.
	Fields value.Value
}

// Clone returns a copy of c sharing its prototype and cells, or nil for nil.
func (c *Closure) Clone() *Closure {
	if c == nil {
		return nil
	}
	out := *c
	return &out
}

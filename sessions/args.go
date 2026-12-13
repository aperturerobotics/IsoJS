package sessions

// Args holds the receiver and positional arguments passed to a direct or local host function.
type Args struct {
	this Value
	args []Value
}

// NewArgs constructs an Args view over this and args.
func NewArgs(this Value, args []Value) Args {
	return Args{this: this, args: args}
}

// This returns the receiver value for the call.
func (a Args) This() Val { return ValOf(a.this) }

// Len returns the number of positional arguments passed.
func (a Args) Len() int { return len(a.args) }

// IsEmpty reports whether zero positional arguments were passed.
func (a Args) IsEmpty() bool { return len(a.args) == 0 }

// Get returns the argument at index, or Undefined() if out of bounds.
func (a Args) Get(index int) Val {
	if index < 0 || index >= len(a.args) {
		return Undefined()
	}
	return ValOf(a.args[index])
}

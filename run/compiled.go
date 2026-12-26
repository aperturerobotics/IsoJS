package run

import (
	"strconv"
)

// Compiled holds an immutable, reusable compiled program ready to run across goroutines.
type Compiled struct {
	code       string
	program    *Program
	atoms      *Strings
	typescript bool
	lineOffset uint32
}

// Code returns the program's source text.
func (c *Compiled) Code() string {
	return c.code
}

// IsTypeScript reports whether the program was compiled in erasable TypeScript mode.
func (c *Compiled) IsTypeScript() bool {
	return c.typescript
}

// LineOffset returns the number of prepended wrapper lines subtracted from reported locations.
func (c *Compiled) LineOffset() uint32 {
	return c.lineOffset
}

// String formats a compact debug representation of the compiled program.
func (c *Compiled) String() string {
	return "Compiled{bytes: " + strconv.Itoa(len(c.code)) + "}"
}

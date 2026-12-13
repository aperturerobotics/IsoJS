package modules

import (
	_ "embed"
)

// Specifier identifies a built-in standard library module specifier and its backing global.
type Specifier struct {
	// Name is the module specifier.
	Name string
	// Global is the global that backs the module.
	Global string
}

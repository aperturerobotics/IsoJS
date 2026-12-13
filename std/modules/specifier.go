package modules

import (
	_ "embed"
)

// Specifier identifies a built-in standard library module specifier and its backing global.
type Specifier struct {
	Name   string
	Global string
}

// Package convert implements host-boundary Data conversion, JSON.stringify,
// JSON.parse, and console value formatting.
package convert

import (
	pstr "github.com/aperturerobotics/isojs/strings"
)

// DefaultValueDepth is the default maximum nesting depth for host-boundary
// conversions and the fast JSON.stringify path.
const DefaultValueDepth = 32

// MaxValueDepthLimit is the upper bound for Limits.MaxValueDepth.
const MaxValueDepthLimit = 256

// KeyKind identifies how a property key is represented during serialization.
type KeyKind uint8

const (
	// KeyEmpty marks the empty key of the root value.
	KeyEmpty KeyKind = iota
	// KeyIndex marks an array index key.
	KeyIndex
	// KeyAtom marks a property atom key.
	KeyAtom
)

// Key represents the key a value is serialized under, materialized as a VM
// string only when a toJSON method or replacer needs it.
type Key struct {
	// Kind selects which of Index and Atom is meaningful.
	Kind KeyKind
	// Index is the array index when Kind is KeyIndex.
	Index int
	// Atom is the property name when Kind is KeyAtom.
	Atom pstr.Atom
}

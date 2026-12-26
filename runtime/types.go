// Package runtime configures host runtimes, run metadata, compile/program
// options, and execution outcomes.
package runtime

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// DefaultCompileStackBytes is the default native stack budget (512 KiB).
	DefaultCompileStackBytes = 512 * 1024

	// MaxValueDepthLimit is the maximum permitted value nesting depth.
	MaxValueDepthLimit = 1024
)

// HostString preserves raw UTF-16 code units, including unpaired surrogates.
type HostString struct {
	units []uint16
}

// NewHostString creates a HostString from a Go UTF-8 string.
func NewHostString(s string) HostString {
	// UTF-8 text never has more UTF-16 units than bytes.
	units := make([]uint16, 0, len(s))
	for _, r := range s {
		units = utf16.AppendRune(units, r)
	}
	return HostString{units: units}
}

// NewHostStringUTF16 creates a HostString from raw UTF-16 code units.
func NewHostStringUTF16(units []uint16) HostString {
	cp := make([]uint16, len(units))
	copy(cp, units)
	return HostString{units: cp}
}

// ToStringLossy decodes UTF-16 to UTF-8, replacing unpaired surrogates with U+FFFD.
func (h HostString) ToStringLossy() string {
	// Decode surrogate pairs and replace lone surrogates with U+FFFD.
	var b strings.Builder
	b.Grow(len(h.units))
	for i := 0; i < len(h.units); i++ {
		u := h.units[i]
		if u >= 0xD800 && u <= 0xDBFF && i+1 < len(h.units) {
			lo := h.units[i+1]
			if lo >= 0xDC00 && lo <= 0xDFFF {
				b.WriteRune(utf16.DecodeRune(rune(u), rune(lo)))
				i++
				continue
			}
		}
		if u >= 0xD800 && u <= 0xDFFF {
			b.WriteRune(utf8.RuneError)
			continue
		}
		b.WriteRune(rune(u))
	}
	return b.String()
}

// DataKind identifies the variant of a Data value.
type DataKind uint8

const (
	// DataNull is JSON null.
	DataNull DataKind = iota
	// DataBool is a boolean.
	DataBool
	// DataNumber is a number.
	DataNumber
	// DataString is a string.
	DataString
	// DataArray is an array.
	DataArray
	// DataObject is an object.
	DataObject
	// DataFunctionMarker is a marker standing for a function.
	DataFunctionMarker
)

// NullData returns a Data value representing JSON null.
func NullData() Data { return Data{Kind: DataNull} }

// BoolData returns a boolean Data value.
func BoolData(b bool) Data { return Data{Kind: DataBool, Bool: b} }

// NumberData returns a numeric Data value.
func NumberData(n float64) Data { return Data{Kind: DataNumber, Num: n} }

// StringData returns a string Data value.
func StringData(s string) Data { return Data{Kind: DataString, Str: NewHostString(s)} }

// DiagnosticKind classifies a runtime or compiler diagnostic.
type DiagnosticKind uint8

const (
	// DiagnosticSyntax is a syntax error in the source.
	DiagnosticSyntax DiagnosticKind = iota
	// DiagnosticRuntime is an error thrown while running.
	DiagnosticRuntime
	// DiagnosticExecutionFailure is a failure of execution itself.
	DiagnosticExecutionFailure
	// DiagnosticInternal is an internal error.
	DiagnosticInternal
)

// Extension contributes globals, module aliases, boot modules, and a capability scope.
type Extension interface {
	// Globals returns the globals the extension installs into a run.
	Globals(run *Run) []GlobalEntry
	// Modules returns the module specifiers the extension aliases to globals.
	Modules() []ModuleAlias
	// BootModules returns the modules compiled before the program runs.
	BootModules() []CompiledModule
	// ScopeID returns the capability scope identifier, and false when there is
	// none.
	ScopeID() (string, bool)
}

// LocaleProvider formats dates/numbers and compares strings for locale built-ins.
type LocaleProvider interface {
	// Locale returns the locale tag in use.
	Locale() string
}

// ClockProvider supplies wall-clock time and local time zone offset.
type ClockProvider interface {
	// NowUnixMillis returns the current time in Unix milliseconds.
	NowUnixMillis() int64
	// TimeZoneOffsetMinutes returns the local time zone offset from UTC at
	// unixMillis in minutes.
	TimeZoneOffsetMinutes(unixMillis int64) int
}

// RandomProvider supplies randomness for Math.random and crypto built-ins.
type RandomProvider interface {
	// Float64 returns a random float in [0, 1).
	Float64() float64
	// FillBytes fills dst with random bytes.
	FillBytes(dst []byte)
}

// ErrInterrupted indicates that an asynchronous execution was interrupted.
var ErrInterrupted = errors.New("run interrupted")

func randomRunID() string {
	// Generate a random RFC 4122 version-4 UUID string.
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

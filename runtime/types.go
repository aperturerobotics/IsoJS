// Package runtime configures host runtimes, run metadata, compile/program
// options, and execution outcomes.
package runtime

import (
	"crypto/rand"
	"encoding/json"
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
	return HostString{units: utf16.Encode([]rune(s))}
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
	DataNull DataKind = iota
	DataBool
	DataNumber
	DataString
	DataArray
	DataObject
	DataFunctionMarker
)

// DataEntry is a key-value pair inside a DataObject.
type DataEntry struct {
	Key   HostString
	Value Data
}

// Data is JSON-like host data that preserves unpaired surrogates and supports
// iterative deep cloning without stack overflow on deeply nested values.
type Data struct {
	Kind   DataKind
	Bool   bool
	Num    float64
	Str    HostString
	Array  []Data
	Object []DataEntry
}

// NullData returns a Data value representing JSON null.
func NullData() Data { return Data{Kind: DataNull} }

// BoolData returns a boolean Data value.
func BoolData(b bool) Data { return Data{Kind: DataBool, Bool: b} }

// NumberData returns a numeric Data value.
func NumberData(n float64) Data { return Data{Kind: DataNumber, Num: n} }

// StringData returns a string Data value.
func StringData(s string) Data { return Data{Kind: DataString, Str: NewHostString(s)} }

// Copy returns a deep copy of d using an explicit stack (no recursion).
func (d Data) Copy() Data {
	// Clone arbitrarily deep arrays/objects iteratively to avoid stack overflow.
	type frame struct {
		src Data
		dst *Data
	}
	var root Data
	stack := []frame{{src: d, dst: &root}}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch top.src.Kind {
		case DataArray:
			arr := make([]Data, len(top.src.Array))
			*top.dst = Data{Kind: DataArray, Array: arr}
			for i := len(top.src.Array) - 1; i >= 0; i-- {
				stack = append(stack, frame{src: top.src.Array[i], dst: &arr[i]})
			}
		case DataObject:
			entries := make([]DataEntry, len(top.src.Object))
			*top.dst = Data{Kind: DataObject, Object: entries}
			for i := len(top.src.Object) - 1; i >= 0; i-- {
				entries[i].Key = NewHostStringUTF16(top.src.Object[i].Key.units)
				stack = append(stack, frame{src: top.src.Object[i].Value, dst: &entries[i].Value})
			}
		case DataString:
			*top.dst = Data{Kind: DataString, Str: NewHostStringUTF16(top.src.Str.units)}
		default:
			*top.dst = top.src
		}
	}
	return root
}

// ToJSON converts Data into standard Go JSON-compatible values (nil, bool,
// float64, string, []any, map[string]any), replacing unpaired surrogates with U+FFFD.
func (d Data) ToJSON() any {
	switch d.Kind {
	case DataNull:
		return nil
	case DataBool:
		return d.Bool
	case DataNumber:
		return d.Num
	case DataString:
		return d.Str.ToStringLossy()
	case DataFunctionMarker:
		return "[Function]"
	case DataArray:
		out := make([]any, len(d.Array))
		for i, item := range d.Array {
			out[i] = item.ToJSON()
		}
		return out
	case DataObject:
		out := make(map[string]any, len(d.Object))
		for _, entry := range d.Object {
			out[entry.Key.ToStringLossy()] = entry.Value.ToJSON()
		}
		return out
	default:
		return nil
	}
}

// DiagnosticKind classifies a runtime or compiler diagnostic.
type DiagnosticKind uint8

const (
	DiagnosticSyntax DiagnosticKind = iota
	DiagnosticRuntime
	DiagnosticExecutionFailure
	DiagnosticInternal
)

// Diagnostic describes a compiler or runtime error/warning.
type Diagnostic struct {
	Kind    DiagnosticKind
	Message HostString
	Line    uint32
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message.ToStringLossy()
}

// MessageLossy returns the diagnostic message with unpaired surrogates replaced.
func (d Diagnostic) MessageLossy() string {
	return d.Message.ToStringLossy()
}

// HostValue represents a value exposed to a program as a host global.
type HostValue struct {
	Data Data
	Fn   func(args []Data) (Data, error)
}

// GlobalEntry pairs a global name with its HostValue.
type GlobalEntry struct {
	Name  string
	Value HostValue
}

// ModuleAlias maps an import specifier to a host global name.
type ModuleAlias struct {
	Specifier string
	Global    string
}

// Binding pairs a read-only binding name with its Data value.
type Binding struct {
	Name  HostString
	Value Data
}

// Compiled represents a pre-compiled program ready to execute in any Runtime.
type Compiled struct {
	Source     string
	TypeScript bool
	LineOffset uint32
}

// CompiledModule represents a pre-compiled synchronous named module.
type CompiledModule struct {
	Name       string
	Source     string
	TypeScript bool
	LineOffset uint32
}

// HeapStats records heap measurement telemetry for a run.
type HeapStats struct {
	ReachableBytes uint64
	Measurements   uint64
}

// Limits configures per-run execution budgets.
type Limits struct {
	TimeoutMS      *uint64
	MaxHeapBytes   *uint64
	MaxSourceBytes *uint64
	MaxSteps       *uint64
	MaxValueDepth  *uint32
	SliceMS        *uint64
}

// Validate checks that all configured limits are within valid ranges.
func (l Limits) Validate() error {
	// Reject zero budgets and out-of-range nesting depth limits.
	if l.TimeoutMS != nil && *l.TimeoutMS == 0 {
		return errors.New("timeout_ms must be greater than 0")
	}
	if l.MaxHeapBytes != nil && *l.MaxHeapBytes == 0 {
		return errors.New("max_heap_bytes must be greater than 0")
	}
	if l.MaxSourceBytes != nil && *l.MaxSourceBytes == 0 {
		return errors.New("max_source_bytes must be greater than 0")
	}
	if l.MaxSteps != nil && *l.MaxSteps == 0 {
		return errors.New("max_steps must be greater than 0")
	}
	if l.MaxValueDepth != nil && (*l.MaxValueDepth == 0 || *l.MaxValueDepth > MaxValueDepthLimit) {
		return fmt.Errorf("max_value_depth must be between 1 and %d", MaxValueDepthLimit)
	}
	return nil
}

// Extension contributes globals, module aliases, boot modules, and a capability scope.
type Extension interface {
	Globals(run *Run) []GlobalEntry
	Modules() []ModuleAlias
	BootModules() []CompiledModule
	ScopeID() (string, bool)
}

// LocaleProvider formats dates/numbers and compares strings for locale built-ins.
type LocaleProvider interface {
	Locale() string
}

// ClockProvider supplies wall-clock time and local time zone offset.
type ClockProvider interface {
	NowUnixMillis() int64
	TimeZoneOffsetMinutes(unixMillis int64) int
}

// RandomProvider supplies randomness for Math.random and crypto built-ins.
type RandomProvider interface {
	Float64() float64
	FillBytes(dst []byte)
}

// Snapshot holds serialized state of a suspended run or session.
type Snapshot struct {
	Version  uint32          `json:"version"`
	HostsID  string          `json:"hosts_id"`
	RunID    string          `json:"run_id"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
	Source   string          `json:"source"`
}

// SnapshotError describes why a Snapshot could not be restored or resumed.
type SnapshotError struct {
	Reason string
}

func (e SnapshotError) Error() string { return e.Reason }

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

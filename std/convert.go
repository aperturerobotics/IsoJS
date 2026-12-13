// Package std provides standard host capabilities for scripts: time, filesystem,
// process execution, streaming compression, cryptography, zip archives, and HTTP fetch.
package std

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"

	"github.com/aperturerobotics/isojs/core"
)

func argAt(args []core.HostValue, idx int) *core.HostValue {
	if idx < 0 || idx >= len(args) {
		return nil
	}
	return &args[idx]
}

func fieldOf(v *core.HostValue, name string) *core.HostValue {
	if v == nil {
		return nil
	}
	// An undefined or null field reads as absent.
	f, ok := v.Field(name)
	if !ok || f.Kind == core.KindUndefined || f.Kind == core.KindNull {
		return nil
	}
	return &f
}

func textFrom(v *core.HostValue) (string, bool) {
	if v == nil || v.Kind != core.KindString {
		return "", false
	}
	return v.Str, true
}

func bytesFrom(v *core.HostValue) ([]byte, bool) {
	if v == nil {
		return nil, false
	}
	switch v.Kind {
	case core.KindBytes:
		out := make([]byte, len(v.Bytes))
		copy(out, v.Bytes)
		return out, true
	case core.KindString:
		return []byte(v.Str), true
	default:
		return nil, false
	}
}

func numberFrom(v *core.HostValue) (float64, bool) {
	// Only finite numbers are numbers to a host function.
	if v == nil || v.Kind != core.KindNumber || math.IsNaN(v.Number) || math.IsInf(v.Number, 0) {
		return 0, false
	}
	return v.Number, true
}

func flagFrom(v *core.HostValue) bool {
	return v != nil && v.Kind == core.KindBool && v.Bool
}

func itemsOf(v *core.HostValue) []core.HostValue {
	// Return a copy so callers may take element addresses without aliasing v.
	if v == nil || v.Kind != core.KindArray {
		return nil
	}
	return slices.Clone(v.Array)
}

func entriesOf(v *core.HostValue) []core.ObjectField {
	if v == nil || v.Kind != core.KindObject {
		return nil
	}
	return v.Object
}

func objectOf(fields ...core.ObjectField) core.HostValue {
	return core.ObjectValue(fields...)
}

func fieldPair(key string, val core.HostValue) core.ObjectField {
	return core.ObjectField{Key: key, Value: val}
}

func thrownError(kind, message string) error {
	return core.Throw(core.HostValue{
		Kind:    core.KindError,
		ErrKind: kind,
		ErrMsg:  message,
	})
}

func typeError(message string) error {
	return thrownError("TypeError", message)
}

func ioError(err error, context string) error {
	// Map common OS error classes to stable host error kinds.
	kind := "Error"
	switch {
	case errors.Is(err, os.ErrPermission):
		kind = "PermissionDenied"
	case errors.Is(err, os.ErrNotExist):
		kind = "NotFound"
	}
	return thrownError(kind, fmt.Sprintf("%s: %v", context, err))
}

// zeroBytes overwrites b with zeros to limit secret retention in memory.
func zeroBytes(b []byte) {
	clear(b)
}

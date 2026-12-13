package runtime

import (
	"slices"
)

// Outcome describes how a run ended: its value or failure diagnostic, warnings,
// logged lines, truncation state, and final metadata.
type Outcome struct {
	// Result is the value the run produced.
	Result Data
	// Err is the failure diagnostic, or nil when the run succeeded.
	Err *Diagnostic
	// Warnings lists the non fatal diagnostics.
	Warnings []Diagnostic
	// Logs lists the logged lines.
	Logs []HostString
	// Truncated reports whether the logged output was cut short.
	Truncated bool
	// Metadata is the final metadata of the run.
	Metadata Data
}

// Clone returns an independent deep copy of Outcome without recursion.
func (o Outcome) Clone() Outcome {
	// Copy slices and iteratively clone Data fields.
	out := Outcome{
		Result:    o.Result.Copy(),
		Warnings:  slices.Clone(o.Warnings),
		Logs:      make([]HostString, len(o.Logs)),
		Truncated: o.Truncated,
		Metadata:  o.Metadata.Copy(),
	}
	if o.Err != nil {
		cp := *o.Err
		out.Err = &cp
	}
	for i, l := range o.Logs {
		out.Logs[i] = NewHostStringUTF16(l.units)
	}
	return out
}

// JSON returns the result converted to Go JSON values, or the failure diagnostic.
func (o Outcome) JSON() (any, error) {
	if o.Err != nil {
		return nil, *o.Err
	}
	return o.Result.ToJSON(), nil
}

// LogLines returns all logged lines decoded to UTF-8 strings (U+FFFD for lone surrogates).
func (o Outcome) LogLines() []string {
	out := make([]string, len(o.Logs))
	for i, l := range o.Logs {
		out[i] = l.ToStringLossy()
	}
	return out
}

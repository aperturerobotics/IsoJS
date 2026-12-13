package date

import (
	"math"
	"slices"
)

// NumberLocaleRequest holds the locale tags and option values read by a toLocaleString call.
// Options[i] is the value of NumberOptionsNames[i], or nil when the option was absent.
type NumberLocaleRequest struct {
	// Method names the calling built-in (e.g. "Number.prototype.toLocaleString") for error messages.
	Method string
	// Tags holds the locale tags, as text.
	Tags []string
	// Options holds the option values, indexed like NumberOptionsNames.
	Options []*Prim
}

// get returns the named option's value, or nil when it is absent.
func (r *NumberLocaleRequest) get(name string) *Prim {
	idx, ok := numberOptionIndex[name]
	if !ok || idx >= len(r.Options) {
		return nil
	}
	return r.Options[idx]
}

// getString implements GetOption for a string: one of allowed (if non-empty), or a RangeError with errMsg.
func (r *NumberLocaleRequest) getString(name string, allowed []string, errMsg string) (string, bool, *LocaleError) {
	// Return absent when the option is missing, then read it as text and require
	// one of the allowed values.
	val := r.get(name)
	if val == nil {
		return "", false, nil
	}
	text, err := val.Text()
	if err != nil {
		return "", false, err
	}
	if len(allowed) > 0 && !slices.Contains(allowed, text) {
		return "", false, NewRangeError(errMsg)
	}
	return text, true, nil
}

// getNumber implements GetNumberOption: an integer in [minVal, maxVal] (floored), or a RangeError.
func (r *NumberLocaleRequest) getNumber(name string, minVal, maxVal float64) (float64, bool, *LocaleError) {
	// Return absent when the option is missing, then read it as a number and
	// require it to be in range.
	val := r.get(name)
	if val == nil {
		return 0, false, nil
	}
	n, err := val.Number()
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(n) || n < minVal || n > maxVal {
		return 0, false, NewRangeError(name + " is out of range")
	}
	return math.Floor(n), true, nil
}

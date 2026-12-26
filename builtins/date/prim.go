package date

import (
	"math"
	"strconv"
)

var (
	errSymbolToString = NewTypeError("Cannot convert a symbol to a string")
	errBigIntToNumber = NewTypeError("Conversion from 'BigInt' to 'number' is not allowed.")
	errSymbolToNumber = NewTypeError("Cannot convert a symbol to a number")
)

// Prim holds an option value after object-to-primitive conversion.
type Prim struct {
	// Kind says which kind of primitive the value is.
	Kind PrimKind
	// Bool is the value when Kind is PrimBool.
	Bool bool
	// Num is the value when Kind is PrimNum.
	Num float64
	// Str is the text when Kind is PrimStr, PrimBig, or PrimObj.
	Str string
}

// Text implements ECMAScript ToString on a Prim.
func (p Prim) Text() (string, *LocaleError) {
	switch p.Kind {
	case PrimNull:
		return "null", nil
	case PrimBool:
		return strconv.FormatBool(p.Bool), nil
	case PrimNum:
		return NumToString(p.Num), nil
	case PrimStr, PrimBig, PrimObj:
		return p.Str, nil
	default:
		return "", errSymbolToString
	}
}

// Number implements ECMAScript ToNumber on a Prim.
func (p Prim) Number() (float64, *LocaleError) {
	switch p.Kind {
	case PrimNull:
		return 0, nil
	case PrimBool:
		if p.Bool {
			return 1, nil
		}
		return 0, nil
	case PrimNum:
		return p.Num, nil
	case PrimStr, PrimObj:
		return StrToNum(p.Str), nil
	case PrimBig:
		return 0, errBigIntToNumber
	default:
		return 0, errSymbolToNumber
	}
}

// Truthy implements ECMAScript ToBoolean on a Prim.
func (p Prim) Truthy() bool {
	switch p.Kind {
	case PrimNull:
		return false
	case PrimBool:
		return p.Bool
	case PrimNum:
		return p.Num != 0 && !math.IsNaN(p.Num)
	case PrimStr:
		return p.Str != ""
	case PrimBig:
		return p.Str != "0" && p.Str != "-0"
	default:
		return true
	}
}

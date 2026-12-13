package snapshot

import (
	"unicode/utf16"
	"unicode/utf8"
)

// HostString holds a JS string that may be either valid UTF-8 or unpaired UTF-16 code units.
type HostString struct {
	UTF8  string
	UTF16 []uint16
}

// NewHostString creates a well-formed UTF-8 HostString.
func NewHostString(s string) HostString {
	return HostString{UTF8: s}
}

// NewHostStringUTF16 creates a HostString from raw UTF-16 code units.
func NewHostStringUTF16(units []uint16) HostString {
	return HostString{UTF16: append([]uint16(nil), units...)}
}

// IsWellFormed reports whether the string contains valid UTF-8 without lone surrogates.
func (s HostString) IsWellFormed() bool {
	if len(s.UTF16) > 0 {
		return false
	}
	return utf8.ValidString(s.UTF8)
}

// String returns a lossy UTF-8 representation of the HostString.
func (s HostString) String() string {
	if len(s.UTF16) == 0 {
		return s.UTF8
	}
	return string(utf16.Decode(s.UTF16))
}

// HeapBytes returns the approximate heap allocation in bytes for the string payload.
func (s HostString) HeapBytes() uint64 {
	if len(s.UTF16) > 0 {
		return uint64(cap(s.UTF16)) * 2
	}
	return uint64(len(s.UTF8))
}

// Equal reports whether two HostStrings have identical content.
func (s HostString) Equal(other HostString) bool {
	// Compare UTF-16 code units first when either string carries raw UTF-16.
	if len(s.UTF16) != len(other.UTF16) {
		return false
	}
	for i := range s.UTF16 {
		if s.UTF16[i] != other.UTF16[i] {
			return false
		}
	}
	return s.UTF8 == other.UTF8
}

// TypedArrayKind identifies a JS TypedArray element type.
type TypedArrayKind uint8

const (
	TypedInt8 TypedArrayKind = iota
	TypedUint8
	TypedUint8Clamped
	TypedInt16
	TypedUint16
	TypedInt32
	TypedUint32
	TypedFloat32
	TypedFloat64
)

// Code returns the compact wire code for the TypedArrayKind.
func (k TypedArrayKind) Code() uint8 { return uint8(k) }

// LocatedHostError creates a HostValue representing a located error with class and message.
func LocatedHostError(name, message string) HostValue {
	return HostValue{
		Kind: HostValLocated,
		Err: &HostError{
			Name:    NewHostString(name),
			Message: NewHostString(message),
		},
	}
}

// HostValueKind discriminates the variants of HostValue.
type HostValueKind uint8

const (
	HostValUndefined HostValueKind = iota
	HostValNull
	HostValBool
	HostValNumber
	HostValString
	HostValArray
	HostValObject
	HostValMap
	HostValSet
	HostValError
	HostValLocated
	HostValFailure
	HostValDate
	HostValRegExp
	HostValURL
	HostValSearchParams
	HostValHeaders
	HostValBytes
	HostValBuffer
	HostValTypedArray
	HostValFunction
	HostValDurable
	HostValNamespace
	HostValResponse
	HostValFunctionMarker
	HostValInterrupt
)

// HostUndefined returns an undefined HostValue.
func HostUndefined() HostValue { return HostValue{Kind: HostValUndefined} }

// HostNull returns a null HostValue.
func HostNull() HostValue { return HostValue{Kind: HostValNull} }

// HostBool returns a boolean HostValue.
func HostBool(b bool) HostValue { return HostValue{Kind: HostValBool, Bool: b} }

// HostNumber returns a numeric HostValue.
func HostNumber(n float64) HostValue { return HostValue{Kind: HostValNumber, Num: n} }

// HostStringVal returns a string HostValue.
func HostStringVal(s string) HostValue {
	return HostValue{Kind: HostValString, Str: NewHostString(s)}
}

// DataKind discriminates the variants of plain structured Data (metadata, durable payloads).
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

// DataFromHost converts a scalar HostValue into Data.
func DataFromHost(v HostValue) Data {
	switch v.Kind {
	case HostValBool:
		return Data{Kind: DataBool, Bool: v.Bool}
	case HostValNumber:
		return Data{Kind: DataNumber, Num: v.Num}
	case HostValString:
		return Data{Kind: DataString, Str: v.Str}
	case HostValFunctionMarker:
		return Data{Kind: DataFunctionMarker}
	default:
		return Data{Kind: DataNull}
	}
}

// DataFromJSON converts a decoded JSON value into Data.
func DataFromJSON(j any) Data {
	switch v := j.(type) {
	case nil:
		return Data{Kind: DataNull}
	case bool:
		return Data{Kind: DataBool, Bool: v}
	case float64:
		return Data{Kind: DataNumber, Num: v}
	case string:
		return Data{Kind: DataString, Str: NewHostString(v)}
	case []any:
		items := make([]Data, len(v))
		for i, item := range v {
			items[i] = DataFromJSON(item)
		}
		return Data{Kind: DataArray, Array: items}
	case map[string]any:
		fields := make([]DataField, 0, len(v))
		for k, val := range v {
			fields = append(fields, DataField{Key: NewHostString(k), Val: DataFromJSON(val)})
		}
		return Data{Kind: DataObject, Object: fields}
	default:
		return Data{Kind: DataNull}
	}
}

// CallKind classifies an in-flight host call for suspend/resume semantics.
type CallKind uint8

const (
	// CallBlocking cannot be suspended while in flight.
	CallBlocking CallKind = iota
	// CallIdempotent can be suspended and restarted with the same key on resume.
	CallIdempotent
	// CallDurable can be suspended once its durable payload has been recorded.
	CallDurable
)

// SettlementKind discriminates host call settlement outcomes.
type SettlementKind uint8

const (
	SettlementUndefined SettlementKind = iota
	SettlementInterrupted
	SettlementFailure
	SettlementHost
	SettlementLost
)

// BareRunHost constructs a minimal RunHost with no host globals or extensions.
func BareRunHost() *RunHost {
	return &RunHost{
		Run:      &Run{},
		HostData: make(map[string]any),
	}
}

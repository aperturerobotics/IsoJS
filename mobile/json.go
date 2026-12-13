package mobile

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/aperturerobotics/isojs/core"
)

// ParseInput parses a JSON document into a HostValue while preserving object key order.
func ParseInput(text string) (core.HostValue, error) {
	// Decode the root JSON token and verify no trailing tokens remain.
	dec := json.NewDecoder(strings.NewReader(text))
	val, err := decodeJSONValue(dec)
	if err != nil {
		return core.Undefined(), err
	}
	if extra, err := dec.Token(); err != io.EOF {
		if err != nil {
			return core.Undefined(), err
		}
		return core.Undefined(), fmt.Errorf("unexpected trailing token %v", extra)
	}
	return val, nil
}

func decodeJSONValue(dec *json.Decoder) (core.HostValue, error) {
	// Read the next JSON token and dispatch to scalar or container decoding.
	tok, err := dec.Token()
	if err != nil {
		return core.Undefined(), err
	}
	return decodeJSONToken(dec, tok)
}

func decodeJSONToken(dec *json.Decoder, tok json.Token) (core.HostValue, error) {
	switch v := tok.(type) {
	case nil:
		return core.Null(), nil
	case bool:
		return core.BoolValue(v), nil
	case float64:
		return core.NumberValue(v), nil
	case string:
		return core.StringValue(v), nil
	case json.Delim:
		switch v {
		case '[':
			return decodeJSONArray(dec)
		case '{':
			return decodeJSONObject(dec)
		default:
			return core.Undefined(), fmt.Errorf("unexpected delimiter %q", v)
		}
	default:
		return core.Undefined(), fmt.Errorf("unexpected token %T", tok)
	}
}

func decodeJSONArray(dec *json.Decoder) (core.HostValue, error) {
	// Decode elements sequentially until the matching closing bracket.
	items := make([]core.HostValue, 0)
	for dec.More() {
		item, err := decodeJSONValue(dec)
		if err != nil {
			return core.Undefined(), err
		}
		items = append(items, item)
	}
	if _, err := dec.Token(); err != nil {
		return core.Undefined(), err
	}
	return core.ArrayValue(items), nil
}

func decodeJSONObject(dec *json.Decoder) (core.HostValue, error) {
	// Decode key/value pairs in source order until the matching closing brace.
	fields := make([]core.HostField, 0)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return core.Undefined(), err
		}
		key := keyTok.(string)
		val, err := decodeJSONValue(dec)
		if err != nil {
			return core.Undefined(), err
		}
		fields = append(fields, core.HostField{Key: key, Value: val})
	}
	if _, err := dec.Token(); err != nil {
		return core.Undefined(), err
	}
	return core.ObjectValue(fields...), nil
}

package web

import (
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

// boundary.go gives the host boundary (engine/host-boundary.go) the web
// objects as plain data and back, as psychoscript's new_url, new_params,
// new_headers, url_href and header_entries do.

// NewURL parses href and makes a URL object of it with its linked
// searchParams. ok is false when href does not parse.
func NewURL(m *vm.VM, href string) (vm.Value, bool) {
	u, err := ParseURL(href, "")
	if err != nil {
		return vm.Undef(), false
	}
	return newURL(m, &protos{url: m.Realm.URLProto, params: m.Realm.SearchParamsProto}, u), true
}

// NewParams makes a standalone URLSearchParams object over list.
func NewParams(m *vm.VM, list []Pair) vm.Value {
	return vm.ObjVal(m.NewHost(m.Realm.SearchParamsProto, &paramsData{list: list, url: vm.NoID}))
}

// NewHeaders makes a Headers object over list as new Headers(...) leaves it:
// each name lowercased and each value without surrounding HTTP whitespace.
func lowerASCIIName(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return strings.ToLower(s)
		}
		if c >= 'A' && c <= 'Z' {
			for j := i + 1; j < len(s); j++ {
				if s[j] >= 0x80 {
					return strings.ToLower(s)
				}
			}
			var stack [64]byte
			var buf []byte
			if len(s) <= len(stack) {
				buf = stack[:len(s)]
			} else {
				buf = make([]byte, len(s))
			}
			copy(buf, s[:i])
			for j := i; j < len(s); j++ {
				d := s[j]
				if d >= 'A' && d <= 'Z' {
					d += 'a' - 'A'
				}
				buf[j] = d
			}
			return string(buf)
		}
	}
	return s
}

func trimHTTPWhitespace(s string) string {
	lo, hi := 0, len(s)
	for lo < hi && (s[lo] == ' ' || s[lo] == '\t' || s[lo] == '\n' || s[lo] == '\r') {
		lo++
	}
	for hi > lo && (s[hi-1] == ' ' || s[hi-1] == '\t' || s[hi-1] == '\n' || s[hi-1] == '\r') {
		hi--
	}
	return s[lo:hi]
}

func NewHeaders(m *vm.VM, list []Pair) vm.Value {
	out := make([]Pair, len(list))
	for i, p := range list {
		out[i] = Pair{Name: lowerASCIIName(p.Name), Value: trimHTTPWhitespace(p.Value)}
	}
	return vm.ObjVal(m.NewHost(m.Realm.HeadersProto, &headersData{list: out}))
}

// URLHref is the href of URL object id; ok is false for any other object.
func URLHref(m *vm.VM, id vm.ID) (string, bool) {
	d, ok := m.Obj(id).Data().(*urlData)
	if !ok {
		return "", false
	}
	return d.url.Href(), true
}

// ParamsList is a copy of the list of URLSearchParams object id; ok is false
// for any other object.
func ParamsList(m *vm.VM, id vm.ID) ([]Pair, bool) {
	d, ok := m.Obj(id).Data().(*paramsData)
	if !ok {
		return nil, false
	}
	return append([]Pair(nil), d.list...), true
}

// HeadersEntries is the entries of Headers object id as iteration gives
// them (HeaderEntries); ok is false for any other object.
func HeadersEntries(m *vm.VM, id vm.ID) ([]Pair, bool) {
	d, ok := m.Obj(id).Data().(*headersData)
	if !ok {
		return nil, false
	}
	return HeaderEntries(d.list), true
}

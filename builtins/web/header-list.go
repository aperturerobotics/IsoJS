package web

import (
	"sort"
	"strings"
)

const headerTokenSymbols = "!#$%&'*+-.^_|~"

// isHeaderToken reports whether name is a non-empty RFC 7230 HTTP token.
func isHeaderToken(name string) bool {
	// Verify every byte is an ASCII alphanumeric or allowed HTTP token punctuation.
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		isAlphaNum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if isAlphaNum || b == 0x60 {
			continue
		}
		if strings.IndexByte(headerTokenSymbols, b) == -1 {
			return false
		}
	}
	return true
}

// HeaderEntries returns the canonical iteration view of a header list:
// non-set-cookie names sorted lexicographically with values joined by ", ",
// followed by each set-cookie entry individually in insertion order.
func HeaderEntries(list []Pair) []Pair {
	// Partition entries in a single O(n) pass into grouped headers and set-cookie entries.
	grouped := make(map[string][]string, len(list))
	var setCookies []string
	for _, p := range list {
		if p.Name == "set-cookie" {
			setCookies = append(setCookies, p.Value)
			continue
		}
		grouped[p.Name] = append(grouped[p.Name], p.Value)
	}

	// Sort unique non-set-cookie names in ascending byte order.
	names := make([]string, 0, len(grouped))
	for k := range grouped {
		names = append(names, k)
	}
	sort.Strings(names)

	// Emit combined header values followed by individual set-cookie entries.
	out := make([]Pair, 0, len(names)+len(setCookies))
	for _, n := range names {
		out = append(out, Pair{Name: n, Value: strings.Join(grouped[n], ", ")})
	}
	for _, sc := range setCookies {
		out = append(out, Pair{Name: "set-cookie", Value: sc})
	}
	return out
}

package web

import (
	"cmp"
	"slices"
	"strings"
)

const headerTokenSymbols = "!#$%&'*+-.^_|~"

var headerTokenTable = func() [256]bool {
	var tbl [256]bool
	for c := byte('a'); c <= 'z'; c++ {
		tbl[c] = true
	}
	for c := byte('A'); c <= 'Z'; c++ {
		tbl[c] = true
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = true
	}
	tbl[0x60] = true
	for i := 0; i < len(headerTokenSymbols); i++ {
		tbl[headerTokenSymbols[i]] = true
	}
	return tbl
}()

// isHeaderToken reports whether name is a non-empty RFC 7230 HTTP token.
func isHeaderToken(name string) bool {
	// Verify every byte is an ASCII alphanumeric or allowed HTTP token punctuation.
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); i++ {
		if !headerTokenTable[name[i]] {
			return false
		}
	}
	return true
}

// HeaderEntries returns the canonical iteration view of a header list:
// non-set-cookie names sorted lexicographically with values joined by ", ",
// followed by each set-cookie entry individually in insertion order.
func HeaderEntries(list []Pair) []Pair {
	if len(list) == 0 {
		return []Pair{}
	}
	// Partition non-set-cookie entries into out and keep set-cookie entries in order.
	out := make([]Pair, 0, len(list))
	var setCookies []Pair
	for _, p := range list {
		if p.Name == "set-cookie" {
			setCookies = append(setCookies, p)
			continue
		}
		out = append(out, p)
	}

	// Sort non-set-cookie entries stably by name, then combine adjacent duplicates.
	slices.SortStableFunc(out, func(a, b Pair) int {
		return cmp.Compare(a.Name, b.Name)
	})
	w := 0
	for i := 0; i < len(out); {
		j := i + 1
		for j < len(out) && out[j].Name == out[i].Name {
			j++
		}
		if j == i+1 {
			out[w] = out[i]
		} else {
			n := (j - i - 1) * 2
			for k := i; k < j; k++ {
				n += len(out[k].Value)
			}
			var b strings.Builder
			b.Grow(n)
			for k := i; k < j; k++ {
				if k > i {
					b.WriteString(", ")
				}
				b.WriteString(out[k].Value)
			}
			out[w] = Pair{Name: out[i].Name, Value: b.String()}
		}
		w++
		i = j
	}
	out = append(out[:w], setCookies...)
	return out
}

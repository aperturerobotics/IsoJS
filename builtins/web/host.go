package web

import (
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

// host.go ports the WHATWG host parser's domain branch as the url crate
// psychoscript uses (2.5 over idna 1.1) runs it: UTS #46 domain to ASCII,
// the forbidden domain code point check, then the IPv4 parser when the last
// label is a number.

// domainProfile is UTS #46 processing as the WHATWG URL standard sets it:
// nontransitional, Bidi and ContextJ checks on, hyphen, STD3 and DNS length
// checks off.
var domainProfile = idna.New(
	idna.MapForLookup(),
	idna.BidiRule(),
	idna.Transitional(false),
	idna.StrictDomainName(false),
	idna.CheckHyphens(false),
	idna.CheckJoiners(true),
	idna.VerifyDNSLength(false),
)

// parseDomain serializes a special scheme's percent-decoded domain: an IPv4
// address when its last label is a number, else its ASCII form. It fails on
// a domain UTS #46 refuses, a forbidden code point, or a bad IPv4 address.
func parseDomain(domain string) (string, bool) {
	// Map the domain to ASCII and refuse an empty result or a forbidden code
	// point.
	ascii, err := domainProfile.ToASCII(domain)
	if err != nil || ascii == "" {
		return "", false
	}
	for i := 0; i < len(ascii); i++ {
		if isForbiddenDomainByte(ascii[i]) {
			return "", false
		}
	}

	// Parse a domain ending in a number as an IPv4 address.
	if endsInNumber(ascii) {
		return parseIPv4(ascii)
	}
	return ascii, true
}

// endsInNumber reports whether the last label, ignoring one trailing empty
// label, is all decimal digits or parses as an IPv4 number.
func endsInNumber(s string) bool {
	// Find the last label, then test it.
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" && strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := parseIPv4Number(last)
	return ok
}

// parseIPv4 parses one to four dot-separated numbers, the last filling the
// remaining bytes, and serializes the address in dotted decimal.
func parseIPv4(s string) (string, bool) {
	// Split the parts, dropping one trailing empty label, and parse each.
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return "", false
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, ok := parseIPv4Number(p)
		if !ok {
			return "", false
		}
		nums[i] = n
	}

	// Every number but the last is one byte; the last fills the rest.
	var addr uint64
	for i, n := range nums[:len(nums)-1] {
		if n > 255 {
			return "", false
		}
		addr |= n << (8 * (3 - i))
	}
	last := nums[len(nums)-1]
	if last >= 1<<(8*(5-len(nums))) {
		return "", false
	}
	addr += last

	// Serialize the four bytes.
	var b strings.Builder
	for i := 3; i >= 0; i-- {
		b.WriteString(strconv.FormatUint(addr>>(8*i)&0xff, 10))
		if i > 0 {
			b.WriteByte('.')
		}
	}
	return b.String(), true
}

// parseIPv4Number parses one IPv4 part: hexadecimal after "0x" or "0X",
// octal after a leading zero, else decimal; "0x" alone is zero. Values past
// 2^32 saturate, since any of them fails the caller's range check.
func parseIPv4Number(s string) (uint64, bool) {
	// Pick the radix from the prefix, then read the digits.
	if s == "" {
		return 0, false
	}
	radix := uint64(10)
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		radix, s = 16, s[2:]
	case len(s) >= 2 && s[0] == '0':
		radix, s = 8, s[1:]
	}
	var n uint64
	for i := 0; i < len(s); i++ {
		d, ok := digitValue(s[i])
		if !ok || d >= radix {
			return 0, false
		}
		n = min(n*radix+d, 1<<33)
	}
	return n, true
}

// digitValue is the value of an ASCII hexadecimal digit.
func digitValue(c byte) (uint64, bool) {
	switch {
	case c >= '0' && c <= '9':
		return uint64(c - '0'), true
	case c >= 'a' && c <= 'f':
		return uint64(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return uint64(c-'A') + 10, true
	}
	return 0, false
}

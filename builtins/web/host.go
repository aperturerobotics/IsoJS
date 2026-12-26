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

// isPlainLowerASCIIDomain reports whether domain consists solely of lowercase
// ASCII letters, digits, hyphens, and dots with no "xn--" punycode label.
// For such inputs domainProfile.ToASCII is an identity operation.
func isPlainLowerASCIIDomain(domain string) bool {
	if domain == "" {
		return false
	}
	labelStart := true
	for i := 0; i < len(domain); i++ {
		c := domain[i]
		if c == '.' {
			labelStart = true
			continue
		}
		if labelStart {
			if c == 'x' && i+3 < len(domain) && domain[i+1] == 'n' && domain[i+2] == '-' && domain[i+3] == '-' {
				return false
			}
			labelStart = false
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	return true
}

// parseDomain serializes a special scheme's percent-decoded domain: an IPv4
// address when its last label is a number, else its ASCII form. It fails on
// a domain UTS #46 refuses, a forbidden code point, or a bad IPv4 address.
func parseDomain(domain string) (string, bool) {
	// Fast path plain lowercase ASCII domains without punycode labels.
	var ascii string
	if isPlainLowerASCIIDomain(domain) {
		ascii = domain
	} else {
		var err error
		ascii, err = domainProfile.ToASCII(domain)
		if err != nil || ascii == "" {
			return "", false
		}
		for i := 0; i < len(ascii); i++ {
			if isForbiddenDomainByte(ascii[i]) {
				return "", false
			}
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
	// Find the last label without splitting into a slice, then test it.
	if len(s) > 0 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
		if s == "" {
			return false
		}
	}
	last := s
	if dot := strings.LastIndexByte(s, '.'); dot >= 0 {
		last = s[dot+1:]
	}
	if last == "" {
		return false
	}
	allDigits := true
	for i := 0; i < len(last); i++ {
		if last[i] < '0' || last[i] > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		return true
	}
	_, ok := parseIPv4Number(last)
	return ok
}

// parseIPv4 parses one to four dot-separated numbers, the last filling the
// remaining bytes, and serializes the address in dotted decimal.
func parseIPv4(s string) (string, bool) {
	// Drop one trailing empty label, then parse up to four dot-separated parts.
	if len(s) > 1 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	var nums [4]uint64
	count := 0
	for {
		part, rest, hasDot := strings.Cut(s, ".")
		if count >= 4 {
			return "", false
		}
		n, ok := parseIPv4Number(part)
		if !ok {
			return "", false
		}
		nums[count] = n
		count++
		if !hasDot {
			break
		}
		s = rest
	}

	// Every number but the last is one byte; the last fills the rest.
	var addr uint64
	for i := 0; i < count-1; i++ {
		if nums[i] > 255 {
			return "", false
		}
		addr |= nums[i] << (8 * (3 - i))
	}
	last := nums[count-1]
	if last >= 1<<(8*(5-count)) {
		return "", false
	}
	addr += last

	// Serialize the four bytes in one stack buffer.
	var buf [16]byte
	b := buf[:0]
	for i := 3; i >= 0; i-- {
		if i < 3 {
			b = append(b, '.')
		}
		b = strconv.AppendUint(b, (addr>>(8*i))&0xff, 10)
	}
	return string(b), true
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

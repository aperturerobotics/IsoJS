package web

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ParsedURL holds a URL's WHATWG components in their serialized, percent-encoded form.
type ParsedURL struct {
	scheme      string
	username    string
	password    string
	host        string // serialized host; IPv6 addresses keep their brackets
	port        string // explicit non-default port, or ""
	path        string
	query       string
	fragment    string
	hasHost     bool // the URL has an authority (its host may be empty for non-special schemes)
	opaque      bool // the path is opaque, as in "mailto:user@example.com"
	hasQuery    bool
	hasFragment bool
	// dotlessPath marks a path the pathname setter wrote: as in the url
	// crate, a host-less "//" path then serializes without the "/." that
	// keeps it from reparsing as an authority.
	dotlessPath bool
}

// specialDefaultPorts maps WHATWG special schemes to their default port strings.
var specialDefaultPorts = map[string]string{
	"http":  "80",
	"https": "443",
	"ws":    "80",
	"wss":   "443",
	"ftp":   "21",
	"file":  "",
}

var (
	errInvalidScheme = errors.New("missing or invalid URL scheme")
	errInvalidHost   = errors.New("invalid host")
	errInvalidPort   = errors.New("invalid port")
	errOpaqueBase    = errors.New("cannot resolve a relative URL against a URL with an opaque path")
)

func isSpecialScheme(scheme string) bool {
	_, ok := specialDefaultPorts[scheme]
	return ok
}

func isValidScheme(scheme string) bool {
	// Accept a scheme that starts with a letter and goes on with letters, digits,
	// plus, minus and dot.
	if len(scheme) == 0 {
		return false
	}
	c0 := scheme[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return false
	}
	for i := 1; i < len(scheme); i++ {
		c := scheme[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
		if !ok {
			return false
		}
	}
	return true
}

// removeTabNewline drops ASCII tab and newline characters, which URL parsing ignores.
func removeTabNewline(s string) string {
	if strings.ContainsAny(s, "\t\n\r") {
		s = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(s)
	}
	return s
}

// stripURLControls trims leading/trailing C0 controls and spaces, and removes ASCII tab/newline inside.
func stripURLControls(s string) string {
	return removeTabNewline(strings.TrimFunc(s, func(r rune) bool { return r <= 0x20 }))
}

// Percent-encode sets from the WHATWG URL standard.

func inC0ControlSet(c byte) bool { return c < 0x20 || c > 0x7e }

func inFragmentSet(c byte) bool { return inC0ControlSet(c) || strings.IndexByte(" \"<>`", c) >= 0 }

func inQuerySet(c byte) bool { return inC0ControlSet(c) || strings.IndexByte(" \"#<>", c) >= 0 }

func inSpecialQuerySet(c byte) bool { return inQuerySet(c) || c == '\'' }

func inPathSet(c byte) bool { return inQuerySet(c) || strings.IndexByte("?^`{}", c) >= 0 }

func inUserinfoSet(c byte) bool { return inPathSet(c) || strings.IndexByte("/:;=@[\\]^|", c) >= 0 }

// percentEncode encodes every byte of s in set as %XX. Existing '%' escapes are left untouched.
func percentEncode(s string, set func(byte) bool) string {
	// Count the bytes in the set, then copy the string in one allocation, escaping
	// those bytes.
	n := 0
	for i := 0; i < len(s); i++ {
		if set(s[i]) {
			n++
		}
	}
	if n == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 2*n)
	for i := 0; i < len(s); i++ {
		if c := s[i]; set(c) {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// percentDecode decodes %XX escapes, leaving malformed ones as-is. With plusAsSpace, '+' decodes to ' '.
func percentDecode(s string, plusAsSpace bool) []byte {
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '+' && plusAsSpace:
			buf = append(buf, ' ')
		case c == '%' && i+2 < len(s):
			hi, ok1 := fromHex(s[i+1])
			lo, ok2 := fromHex(s[i+2])
			if ok1 && ok2 {
				buf = append(buf, hi<<4|lo)
				i += 2
				continue
			}
			buf = append(buf, c)
		default:
			buf = append(buf, c)
		}
	}
	return buf
}

func (p *ParsedURL) special() bool { return isSpecialScheme(p.scheme) }

func (p *ParsedURL) querySet() func(byte) bool {
	if p.special() {
		return inSpecialQuerySet
	}
	return inQuerySet
}

// portText formats n as a port, returning "" when it is the scheme's default port.
func (p *ParsedURL) portText(n int) string {
	s := strconv.Itoa(n)
	if def, ok := specialDefaultPorts[p.scheme]; ok && def == s {
		return ""
	}
	return s
}

// cannotHaveCredentials reports whether the URL cannot carry a username, password, or port.
func (p *ParsedURL) cannotHaveCredentials() bool {
	return !p.hasHost || p.host == "" || p.scheme == "file"
}

// ParseURL parses raw as an absolute URL, or resolves it against base when base is non-empty.
func ParseURL(raw, base string) (*ParsedURL, error) {
	if base == "" {
		return basicParse(raw, nil, nil, stateNone)
	}
	b, err := basicParse(base, nil, nil, stateNone)
	if err != nil {
		return nil, err
	}
	return basicParse(raw, b, nil, stateNone)
}

// leadingPort parses the leading ASCII digits of s as a port, as the port and host setters do.
// It fails when s has no leading digit or the number exceeds 65535.
func leadingPort(s string) (int, bool) {
	n, i := 0, 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = n*10 + int(s[i]-'0')
		if n > 0xffff {
			return 0, false
		}
	}
	return n, i > 0
}

// isForbiddenHostByte reports WHATWG forbidden host code points (ASCII only).
func isForbiddenHostByte(c byte) bool {
	return c == 0 || strings.IndexByte("\t\n\r #/:<>?@[\\]^|", c) >= 0
}

// isForbiddenDomainByte reports WHATWG forbidden domain code points (ASCII only).
func isForbiddenDomainByte(c byte) bool {
	return c < 0x20 || c == 0x7f || c == '%' || isForbiddenHostByte(c)
}

// parseHost validates and serializes a host: an IPv6 literal, a special-scheme domain
// (percent-decoded, then parsed by parseDomain), or an opaque host for other schemes.
func parseHost(s string, special bool) (string, bool) {
	// Accept a bracketed IPv6 literal, an opaque host for a scheme that is not
	// special, or else a percent-decoded domain.
	if strings.HasPrefix(s, "[") {
		if !strings.HasSuffix(s, "]") {
			return "", false
		}
		inner := s[1 : len(s)-1]
		ip := net.ParseIP(inner)
		if ip == nil || !strings.Contains(inner, ":") {
			return "", false
		}
		return "[" + serializeIPv6(ip) + "]", true
	}
	if !special {
		for i := 0; i < len(s); i++ {
			if isForbiddenHostByte(s[i]) {
				return "", false
			}
		}
		return percentEncode(s, inC0ControlSet), true
	}
	host := string(percentDecode(s, false))
	if host == "" || !utf8.ValidString(host) {
		return "", false
	}
	return parseDomain(host)
}

// serializeIPv6 writes an IPv6 address in WHATWG form: lowercase hex pieces with the
// first longest run of two or more zero pieces compressed to "::".
func serializeIPv6(ip net.IP) string {
	// Read the eight 16-bit pieces and find the first longest run of zero pieces,
	// then write the pieces with that run compressed.
	ip = ip.To16()
	var pieces [8]uint16
	for i := range pieces {
		pieces[i] = uint16(ip[2*i])<<8 | uint16(ip[2*i+1])
	}
	compress, bestLen := -1, 1
	for i := 0; i < len(pieces); {
		j := i
		for j < len(pieces) && pieces[j] == 0 {
			j++
		}
		if j-i > bestLen {
			compress, bestLen = i, j-i
		}
		i = max(j, i+1)
	}
	var b strings.Builder
	for i := 0; i < len(pieces); i++ {
		if i == compress {
			if i == 0 {
				b.WriteString("::")
			} else {
				b.WriteByte(':')
			}
			i += bestLen - 1
			continue
		}
		b.WriteString(strconv.FormatUint(uint64(pieces[i]), 16))
		if i != len(pieces)-1 {
			b.WriteByte(':')
		}
	}
	return b.String()
}

func isSingleDotSegment(s string) bool {
	return s == "." || strings.EqualFold(s, "%2e")
}

func isDoubleDotSegment(s string) bool {
	switch strings.ToLower(s) {
	case "..", ".%2e", "%2e.", "%2e%2e":
		return true
	}
	return false
}

// Href returns the full serialized URL string.
func (p *ParsedURL) Href() string {
	// Write the scheme, the authority with its credentials, the path, the query
	// and the fragment.
	var b strings.Builder
	b.WriteString(p.scheme)
	b.WriteByte(':')
	if p.hasHost {
		b.WriteString("//")
		if p.username != "" || p.password != "" {
			b.WriteString(p.username)
			if p.password != "" {
				b.WriteByte(':')
				b.WriteString(p.password)
			}
			b.WriteByte('@')
		}
		b.WriteString(p.Host())
	} else if !p.opaque && !p.dotlessPath && strings.HasPrefix(p.path, "//") {
		// Keep a host-less path starting with "//" from reparsing as an authority.
		b.WriteString("/.")
	}
	b.WriteString(p.path)
	if p.hasQuery {
		b.WriteByte('?')
		b.WriteString(p.query)
	}
	if p.hasFragment {
		b.WriteByte('#')
		b.WriteString(p.fragment)
	}
	return b.String()
}

// Origin returns the serialized origin, or "null" for opaque/non-special origins.
// A blob URL has the origin of an http, https or file URL in its path, as in
// the url crate.
func (p *ParsedURL) Origin() string {
	if p.scheme == "blob" {
		inner, err := ParseURL(p.path, "")
		if err != nil {
			return "null"
		}
		switch inner.scheme {
		case "http", "https", "file":
			return inner.Origin()
		}
		return "null"
	}
	if p.special() && p.hasHost && p.scheme != "file" {
		return p.scheme + "://" + p.Host()
	}
	return "null"
}

// Protocol returns the URL scheme with trailing colon.
func (p *ParsedURL) Protocol() string { return p.scheme + ":" }

// Username returns the percent-encoded username component.
func (p *ParsedURL) Username() string { return p.username }

// Password returns the percent-encoded password component.
func (p *ParsedURL) Password() string { return p.password }

// Host returns hostname[:port] with default ports omitted.
func (p *ParsedURL) Host() string {
	if p.port == "" {
		return p.host
	}
	return p.host + ":" + p.port
}

// Hostname returns the host without port (retaining brackets for IPv6).
func (p *ParsedURL) Hostname() string { return p.host }

// Port returns the explicit non-default port string.
func (p *ParsedURL) Port() string { return p.port }

// Pathname returns the percent-encoded path component.
func (p *ParsedURL) Pathname() string { return p.path }

// Search returns the query string prefixed with '?', or empty when absent or empty.
func (p *ParsedURL) Search() string {
	if p.query == "" {
		return ""
	}
	return "?" + p.query
}

// Hash returns the fragment prefixed with '#', or empty when absent or empty.
func (p *ParsedURL) Hash() string {
	if p.fragment == "" {
		return ""
	}
	return "#" + p.fragment
}

// SetQuery replaces the query with an already-encoded string; an empty string removes it.
func (p *ParsedURL) SetQuery(raw string) {
	p.query, p.hasQuery = raw, raw != ""
}

// queryPairs decodes the URL's current query string into name-value pairs.
func queryPairs(u *ParsedURL) []Pair {
	if u == nil || u.query == "" {
		return nil
	}
	return parseQuery(u.query)
}

func (p *ParsedURL) setUsername(text string) {
	if p.cannotHaveCredentials() {
		return
	}
	p.username = percentEncode(text, inUserinfoSet)
}

func (p *ParsedURL) setPassword(text string) {
	if p.cannotHaveCredentials() {
		return
	}
	p.password = percentEncode(text, inUserinfoSet)
}

// reparse runs the parser over text from state and keeps what it changed,
// up to a failure.
func (p *ParsedURL) reparse(text string, state urlState) {
	if u, _ := basicParse(text, nil, p, state); u != nil {
		*p = *u
	}
}

func (p *ParsedURL) setProtocol(text string) { p.reparse(text+":", stateSchemeStart) }

func (p *ParsedURL) setHost(text string) {
	if !p.opaque {
		p.reparse(text, stateHost)
	}
}

func (p *ParsedURL) setHostname(text string) {
	if !p.opaque {
		p.reparse(text, stateHostname)
	}
}

func (p *ParsedURL) setPort(text string) {
	// An empty value removes the port.
	switch {
	case p.cannotHaveCredentials():
	case text == "":
		p.port = ""
	default:
		p.reparse(text, statePort)
	}
}

func (p *ParsedURL) setPathname(text string) {
	// Empty the path, then parse the value as a new one.
	if p.opaque {
		return
	}
	u := *p
	u.path = ""
	u.reparse(text, statePathStart)
	u.dotlessPath = true
	*p = u
}

func (p *ParsedURL) setSearch(text string) {
	// An empty value removes the query; a leading "?" is dropped.
	if text == "" {
		p.query, p.hasQuery = "", false
		return
	}
	u := *p
	u.query, u.hasQuery = "", true
	u.reparse(strings.TrimPrefix(text, "?"), stateQuery)
	*p = u
}

func (p *ParsedURL) setHash(text string) {
	// An empty value removes the fragment; a leading "#" is dropped.
	if text == "" {
		p.fragment, p.hasFragment = "", false
		return
	}
	u := *p
	u.fragment, u.hasFragment = "", true
	u.reparse(strings.TrimPrefix(text, "#"), stateFragment)
	*p = u
}

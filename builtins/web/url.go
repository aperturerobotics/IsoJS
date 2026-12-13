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
}

// specialDefaultPorts maps WHATWG special schemes to their default port strings.
var specialDefaultPorts = map[string]string{
	"http":  "80",
	"https": "443",
	"ws":    "80",
	"wss":   "443",
	"ftp":   "21",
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

func inPathSet(c byte) bool { return inQuerySet(c) || strings.IndexByte("?`{}", c) >= 0 }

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
	// Parse the input as absolute when there is no base, and otherwise parse the
	// base and resolve the input against it.
	input := stripURLControls(raw)
	if base == "" {
		return parseAbsolute(input)
	}
	b, err := ParseURL(base, "")
	if err != nil {
		return nil, err
	}
	return b.resolve(input)
}

// splitScheme returns the lowercased scheme and the rest of input when it starts with a valid "scheme:".
func splitScheme(input string) (scheme, rest string, ok bool) {
	i := strings.IndexByte(input, ':')
	if i <= 0 || !isValidScheme(input[:i]) {
		return "", input, false
	}
	return strings.ToLower(input[:i]), input[i+1:], true
}

func parseAbsolute(input string) (*ParsedURL, error) {
	// Split off the scheme, query and fragment, then parse the rest by the
	// scheme's kind: special, with an authority, with a rooted path, or opaque.
	scheme, rest, ok := splitScheme(input)
	if !ok {
		return nil, errInvalidScheme
	}
	p := &ParsedURL{scheme: scheme}
	rest = p.splitQueryFragment(rest)
	switch {
	case p.special():
		// Special schemes always have an authority, ignoring any run of slashes before it.
		rest = strings.TrimLeft(strings.ReplaceAll(rest, "\\", "/"), "/")
		if err := p.parseAuthorityAndPath(rest); err != nil {
			return nil, err
		}
	case strings.HasPrefix(rest, "//"):
		if err := p.parseAuthorityAndPath(rest[2:]); err != nil {
			return nil, err
		}
	case strings.HasPrefix(rest, "/"):
		p.path = normalizePath(percentEncode(rest, inPathSet))
	default:
		p.opaque = true
		p.path = percentEncode(rest, inC0ControlSet)
	}
	return p, nil
}

// resolve parses input relative to the base URL p.
func (p *ParsedURL) resolve(input string) (*ParsedURL, error) {
	// Parse an input with its own scheme as absolute unless it is a relative
	// reference to the base's special scheme, and let a base with an opaque path
	// accept only a fragment.
	if scheme, rest, ok := splitScheme(input); ok {
		// Only a special scheme matching the base's, without "//", stays relative.
		if scheme != p.scheme || !p.special() || strings.HasPrefix(rest, "//") ||
			strings.HasPrefix(rest, "\\\\") || strings.HasPrefix(rest, "/\\") || strings.HasPrefix(rest, "\\/") {
			return parseAbsolute(input)
		}
		input = rest
	}
	if p.opaque {
		if !strings.HasPrefix(input, "#") {
			return nil, errOpaqueBase
		}
		u := *p
		u.fragment, u.hasFragment = percentEncode(input[1:], inFragmentSet), true
		return &u, nil
	}

	// Parse the query and fragment, and a leading authority if there is one.
	u := &ParsedURL{scheme: p.scheme}
	rest := u.splitQueryFragment(input)
	if u.special() {
		rest = strings.ReplaceAll(rest, "\\", "/")
	}
	if after, ok := strings.CutPrefix(rest, "//"); ok {
		if u.special() {
			after = strings.TrimLeft(after, "/")
		}
		if err := u.parseAuthorityAndPath(after); err != nil {
			return nil, err
		}
		return u, nil
	}

	// Inherit the base authority and resolve the path against the base path.
	u.username, u.password, u.host, u.port, u.hasHost = p.username, p.password, p.host, p.port, p.hasHost
	switch {
	case strings.HasPrefix(rest, "/"):
		u.path = normalizePath(percentEncode(rest, inPathSet))
	case rest == "":
		u.path = p.path
		if !u.hasQuery {
			u.query, u.hasQuery = p.query, p.hasQuery
		}
	default:
		dir := p.path[:strings.LastIndexByte(p.path, '/')+1]
		if dir == "" {
			dir = "/"
		}
		u.path = normalizePath(percentEncode(dir+rest, inPathSet))
	}
	return u, nil
}

// splitQueryFragment stores the fragment and query of rest percent-encoded and returns what precedes them.
func (p *ParsedURL) splitQueryFragment(rest string) string {
	if before, frag, ok := strings.Cut(rest, "#"); ok {
		p.fragment, p.hasFragment = percentEncode(frag, inFragmentSet), true
		rest = before
	}
	if before, query, ok := strings.Cut(rest, "?"); ok {
		p.query, p.hasQuery = percentEncode(query, p.querySet()), true
		rest = before
	}
	return rest
}

// parseAuthorityAndPath parses "[userinfo@]host[:port][/path]" (the text after "//").
func (p *ParsedURL) parseAuthorityAndPath(s string) error {
	// Split the authority from the path, and the credentials from the host.
	authority, path := s, ""
	if i := strings.IndexByte(s, '/'); i >= 0 {
		authority, path = s[:i], s[i:]
	}
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		user, pass, _ := strings.Cut(authority[:i], ":")
		p.username = percentEncode(user, inUserinfoSet)
		p.password = percentEncode(pass, inUserinfoSet)
		authority = authority[i+1:]
	}

	// Parse the host and the optional port.
	hostText, portText := splitHostPort(authority)
	host, ok := parseHost(hostText, p.special())
	if !ok {
		return errInvalidHost
	}
	if portText != "" {
		n, ok := parsePort(portText)
		if !ok {
			return errInvalidPort
		}
		p.port = p.portText(n)
	}

	// Refuse credentials or a port on an empty host, then store the host and the
	// normalized path, which is a slash at least for a special scheme.
	if host == "" && (p.username != "" || p.password != "" || p.port != "") {
		return errInvalidHost
	}
	p.host, p.hasHost = host, true
	if p.special() && path == "" {
		path = "/"
	}
	p.path = normalizePath(percentEncode(path, inPathSet))
	return nil
}

// splitHostPort splits "host[:port]" at the first colon outside IPv6 brackets.
func splitHostPort(s string) (host, port string) {
	start := 0
	if strings.HasPrefix(s, "[") {
		if j := strings.IndexByte(s, ']'); j >= 0 {
			start = j
		}
	}
	if i := strings.IndexByte(s[start:], ':'); i >= 0 {
		return s[:start+i], s[start+i+1:]
	}
	return s, ""
}

// cutHostInput truncates setter input at the first character that ends a host.
func cutHostInput(s string, special bool) string {
	stops := "/?#"
	if special {
		stops = "/?#\\"
	}
	if i := strings.IndexAny(s, stops); i >= 0 {
		return s[:i]
	}
	return s
}

// parsePort parses a port made only of ASCII digits, as the URL parser requires.
func parsePort(s string) (int, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	return leadingPort(s)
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
// (percent-decoded and lowercased), or an opaque host for other schemes.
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
	for i := 0; i < len(host); i++ {
		if isForbiddenDomainByte(host[i]) {
			return "", false
		}
	}
	return strings.ToLower(host), true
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

// normalizePath removes "." and ".." segments from an absolute path, keeping a trailing slash
// when the path ends in one of them. Paths not starting with '/' are returned unchanged.
func normalizePath(path string) string {
	// Resolve each dot segment of the path, keeping a trailing slash after a dot
	// segment at the end.
	if !strings.HasPrefix(path, "/") {
		return path
	}
	segs := strings.Split(path[1:], "/")
	out := make([]string, 0, len(segs))
	for i, seg := range segs {
		last := i == len(segs)-1
		switch {
		case isDoubleDotSegment(seg):
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		case isSingleDotSegment(seg):
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, seg)
		}
	}
	return "/" + strings.Join(out, "/")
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
	} else if !p.opaque && strings.HasPrefix(p.path, "//") {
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

func (p *ParsedURL) setProtocol(text string) {
	// Take the scheme before any colon; switching between special and non-special schemes is not allowed.
	scheme, _, _ := strings.Cut(removeTabNewline(text), ":")
	if !isValidScheme(scheme) {
		return
	}
	scheme = strings.ToLower(scheme)
	if isSpecialScheme(p.scheme) != isSpecialScheme(scheme) {
		return
	}
	p.scheme = scheme
	if def, ok := specialDefaultPorts[scheme]; ok && p.port == def {
		p.port = ""
	}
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

func (p *ParsedURL) setHost(text string) {
	// Replace the host, and the port only when a valid one follows; otherwise the port is kept.
	if p.opaque {
		return
	}
	hostText, portText := splitHostPort(cutHostInput(removeTabNewline(text), p.special()))
	host, ok := parseHost(hostText, p.special())
	if !ok {
		return
	}
	port := p.port
	if n, ok := leadingPort(portText); ok {
		port = p.portText(n)
	}
	if host == "" && (p.username != "" || p.password != "" || port != "") {
		return
	}
	p.host, p.port, p.hasHost = host, port, true
}

func (p *ParsedURL) setHostname(text string) {
	// Replace the host only; a colon after the host leaves the URL as it was.
	if p.opaque {
		return
	}
	if p.scheme == "file" && text == "" {
		p.host, p.hasHost = "", true
		return
	}

	// Cut the input at the end of the host and refuse a colon after it.
	cut := cutHostInput(removeTabNewline(text), p.special())
	hostText, _ := splitHostPort(cut)
	if len(hostText) < len(cut) {
		// A colon after the host fails the setter, as in the url crate.
		return
	}

	// Parse the host, and refuse an empty one when credentials or a port need a
	// host.
	host, ok := parseHost(hostText, p.special())
	if !ok {
		return
	}
	if host == "" && (p.username != "" || p.password != "" || p.port != "") {
		return
	}
	p.host, p.hasHost = host, true
}

func (p *ParsedURL) setPort(text string) {
	// An empty value removes the port; otherwise its leading digits are used, dropping the default port.
	if p.cannotHaveCredentials() {
		return
	}
	text = removeTabNewline(text)
	if text == "" {
		p.port = ""
		return
	}
	if n, ok := leadingPort(text); ok {
		p.port = p.portText(n)
	}
}

func (p *ParsedURL) setPathname(text string) {
	// Ignore an opaque URL, and otherwise normalize the path, with a leading slash
	// when the scheme or the host calls for one.
	if p.opaque {
		return
	}
	text = removeTabNewline(text)
	if p.special() {
		text = strings.ReplaceAll(text, "\\", "/")
	}
	if !strings.HasPrefix(text, "/") && (p.special() || p.hasHost) {
		text = "/" + text
	}
	p.path = normalizePath(percentEncode(text, inPathSet))
}

func (p *ParsedURL) setSearch(text string) {
	// An empty value removes the query; a lone "?" leaves an empty one.
	text = removeTabNewline(text)
	if text == "" {
		p.query, p.hasQuery = "", false
		return
	}
	p.query, p.hasQuery = percentEncode(strings.TrimPrefix(text, "?"), p.querySet()), true
}

func (p *ParsedURL) setHash(text string) {
	// An empty value removes the fragment; a lone "#" leaves an empty one.
	text = removeTabNewline(text)
	if text == "" {
		p.fragment, p.hasFragment = "", false
		return
	}
	p.fragment, p.hasFragment = percentEncode(strings.TrimPrefix(text, "#"), inFragmentSet), true
}

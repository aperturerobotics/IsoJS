package web

import (
	"errors"
	"net"
	"strconv"
	"strings"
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

// UrlData stores a parsed URL and its linked URLSearchParams object ID.
type UrlData struct {
	URL    *ParsedURL
	Params ObjID
}

// urlFields lists the standard URL component properties exposed on URL instances.
var urlFields = []string{
	"href", "origin", "protocol", "username", "password",
	"host", "hostname", "port", "pathname", "search", "hash",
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
	if host == "" || host != toValidUTF8(host, false) {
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
func (p *ParsedURL) Origin() string {
	if p.special() && p.hasHost {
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

// NewUrl allocates a URL object with its linked URLSearchParams object.
func NewUrl(vm *VM, u *ParsedURL) Value {
	// Ensure web prototypes are registered before allocating.
	Setup(vm)
	list := queryPairs(u)
	paramsID := vm.Alloc(&Obj{
		Proto:  vm.Std.ParamsProto,
		Kind:   KindSearchParams,
		Params: &Params{List: list, URL: 0},
	})
	urlID := vm.Alloc(&Obj{
		Proto: vm.Std.UrlProto,
		Kind:  KindUrl,
		Url:   &UrlData{URL: u, Params: paramsID},
	})
	vm.Obj(paramsID).Params.URL = urlID
	return ObjVal(urlID)
}

func urlData(vm *VM, id ObjID) *UrlData {
	return vm.Obj(id).Url
}

func urlText(vm *VM, v Value) (string, error) {
	if id, ok := v.AsObj(); ok {
		if o := vm.Obj(id); o != nil && o.Kind == KindUrl && o.Url != nil {
			return o.Url.URL.Href(), nil
		}
	}
	return usvText(vm, v)
}

func parseURLArgs(vm *VM, args []Value) (*ParsedURL, bool, error) {
	// Convert input and optional base URL to strings before parsing.
	input, err := urlText(vm, arg(args, 0))
	if err != nil {
		return nil, false, err
	}
	baseArg := arg(args, 1)
	if baseArg.Kind == ValUndef {
		u, parseErr := ParseURL(input, "")
		return u, parseErr == nil, nil
	}
	base, err := urlText(vm, baseArg)
	if err != nil {
		return nil, false, err
	}
	u, parseErr := ParseURL(input, base)
	return u, parseErr == nil, nil
}

func urlCtor(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	if err := requiresNew(vm, this, "URL"); err != nil {
		return Undef(), err
	}
	if len(args) == 0 {
		return Undef(), vm.TypeError("new URL(...) requires a URL string and an optional base URL.")
	}
	u, ok, err := parseURLArgs(vm, args)
	if err != nil {
		return Undef(), err
	}
	if !ok {
		suffix := ""
		if arg(args, 1).Kind != ValUndef {
			suffix = " or base URL"
		}
		return Undef(), vm.TypeError("new URL(...) received an invalid URL" + suffix + ".")
	}
	return NewUrl(vm, u), nil
}

func urlCanParse(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	if len(args) == 0 {
		return Undef(), vm.TypeError("URL.canParse requires a URL argument.")
	}
	_, ok, err := parseURLArgs(vm, args)
	if err != nil {
		return Undef(), err
	}
	return BoolVal(ok), nil
}

func urlParse(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	if len(args) == 0 {
		return Undef(), vm.TypeError("URL.parse requires a URL argument.")
	}
	u, ok, err := parseURLArgs(vm, args)
	if err != nil {
		return Undef(), err
	}
	if !ok {
		return Null(), nil
	}
	return NewUrl(vm, u), nil
}

func thisURL(vm *VM, this Value, name string) (ObjID, error) {
	if id, ok := this.AsObj(); ok {
		if o := vm.Obj(id); o != nil && o.Kind == KindUrl {
			return id, nil
		}
	}
	return 0, incompatible(vm, "URL.prototype."+name, this)
}

func urlToString(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	id, err := thisURL(vm, this, "toString")
	if err != nil {
		return Undef(), err
	}
	return StrVal(urlData(vm, id).URL.Href()), nil
}

// installURLAccessors defines prototype getter/setter descriptors for all URL fields and searchParams.
func installURLAccessors(vm *VM, proto ObjID) {
	for _, field := range urlFields {
		key := vm.Intern(field)
		var set NativeFunc
		if field != "origin" {
			set = makeURLSetter(field, key)
		}
		vm.DefineAccessor(proto, key, makeURLGetter(field, key), set)
	}
	spKey := vm.Intern("searchParams")
	vm.DefineAccessor(proto, spKey, makeURLGetter("searchParams", spKey), nil)
}

func makeURLGetter(field string, key Atom) NativeFunc {
	return func(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
		// Validate the URL receiver before reading the field.
		id, err := thisURL(vm, this, field)
		if err != nil {
			return Undef(), err
		}
		v, _ := UrlGet(vm, id, key)
		return v, nil
	}
}

func makeURLSetter(field string, key Atom) NativeFunc {
	return func(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
		// Validate the URL receiver before mutating the field.
		id, err := thisURL(vm, this, field)
		if err != nil {
			return Undef(), err
		}
		err, _ = UrlSet(vm, id, key, arg(args, 0))
		return Undef(), err
	}
}

func isURLField(name string) bool {
	for _, f := range urlFields {
		if f == name {
			return true
		}
	}
	return false
}

// UrlGet reads a standard URL component or searchParams property from a URL object.
func UrlGet(vm *VM, id ObjID, key Atom) (Value, bool) {
	name := vm.AtomText(key)
	data := urlData(vm, id)
	if data == nil {
		return Undef(), false
	}
	if name == "searchParams" {
		return ObjVal(data.Params), true
	}
	if !isURLField(name) {
		return Undef(), false
	}

	// Dispatch component getter on the parsed URL.
	u := data.URL
	switch name {
	case "href":
		return StrVal(u.Href()), true
	case "origin":
		return StrVal(u.Origin()), true
	case "protocol":
		return StrVal(u.Protocol()), true
	case "username":
		return StrVal(u.Username()), true
	case "password":
		return StrVal(u.Password()), true
	case "host":
		return StrVal(u.Host()), true
	case "hostname":
		return StrVal(u.Hostname()), true
	case "port":
		return StrVal(u.Port()), true
	case "pathname":
		return StrVal(u.Pathname()), true
	case "search":
		return StrVal(u.Search()), true
	default:
		return StrVal(u.Hash()), true
	}
}

// UrlSet updates a writable URL component and synchronizes its linked URLSearchParams.
func UrlSet(vm *VM, id ObjID, key Atom, val Value) (error, bool) {
	name := vm.AtomText(key)
	if name == "searchParams" || name == "origin" {
		return vm.OnlyGetter(id, key), true
	}
	if !isURLField(name) {
		return nil, false
	}
	text, err := usvText(vm, val)
	if err != nil {
		return err, true
	}
	data := urlData(vm, id)
	if data == nil {
		return nil, false
	}

	// Apply the requested component mutation; invalid values other than href are ignored.
	u := data.URL
	switch name {
	case "href":
		parsed, parseErr := ParseURL(text, "")
		if parseErr != nil {
			return vm.TypeError("URL.href received an invalid value."), true
		}
		data.URL = parsed
	case "protocol":
		u.setProtocol(text)
	case "username":
		u.setUsername(text)
	case "password":
		u.setPassword(text)
	case "host":
		u.setHost(text)
	case "hostname":
		u.setHostname(text)
	case "port":
		u.setPort(text)
	case "pathname":
		u.setPathname(text)
	case "search":
		u.setSearch(text)
	default:
		u.setHash(text)
	}

	// Keep the linked searchParams list synchronized with the mutated URL query.
	if paramsObj := vm.Obj(data.Params); paramsObj != nil && paramsObj.Params != nil {
		paramsObj.Params.List = queryPairs(data.URL)
	}
	return nil, true
}

// UrlHref returns the serialized href string of a URL object.
func UrlHref(vm *VM, id ObjID) string {
	o := vm.Obj(id)
	if o == nil || o.Kind != KindUrl || o.Url == nil || o.Url.URL == nil {
		return ""
	}
	return o.Url.URL.Href()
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
	// Replace the host only; anything from a colon on is ignored.
	if p.opaque {
		return
	}
	hostText, _ := splitHostPort(cutHostInput(removeTabNewline(text), p.special()))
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

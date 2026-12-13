package web

import (
	"strings"
)

// parser.go ports the WHATWG basic URL parser, the state machine the url
// crate psychoscript uses implements: it walks the input one code point at a
// time, and the URL setters reenter it at a given state with an existing URL.

// urlState names a state of the basic URL parser.
type urlState int

const (
	stateNone urlState = iota
	stateSchemeStart
	stateScheme
	stateNoScheme
	stateSpecialRelativeOrAuthority
	statePathOrAuthority
	stateRelative
	stateRelativeSlash
	stateSpecialAuthoritySlashes
	stateSpecialAuthorityIgnoreSlashes
	stateAuthority
	stateHost
	stateHostname
	statePort
	stateFile
	stateFileSlash
	stateFileHost
	statePathStart
	statePath
	stateOpaquePath
	stateQuery
	stateFragment
)

// eof is the code point past the input's end.
const eof = rune(-1)

// urlParser is one run of the basic URL parser. The URL's path is kept as
// segments while it runs and serialized into url.path when it ends.
type urlParser struct {
	input    []rune
	pointer  int
	base     *ParsedURL
	url      *ParsedURL
	segs     []string
	override urlState
	buf      strings.Builder

	atSignSeen, insideBrackets, passwordTokenSeen bool

	// keepDriveLetters is set when "file://" is followed by an empty or
	// localhost host: the url crate then parses the path as though a host
	// were present and leaves "C|" unnormalized.
	keepDriveLetters bool
	// fileAuthority is set when a file URL's host follows "//": the url crate
	// then drops the path's leading empty segments.
	fileAuthority bool
}

// basicParse runs the parser over input. Without an override it builds a new
// URL, resolving against base when base is non-nil; with one it updates a
// copy of url from that state and returns the copy, which keeps what the
// states before a failure changed, as the setters do.
func basicParse(input string, base, url *ParsedURL, override urlState) (*ParsedURL, error) {
	// Start a new URL from the stripped input, or a copy of url with its path
	// split into segments.
	p := &urlParser{base: base, override: override}
	if url == nil {
		p.url = &ParsedURL{}
		input = strings.TrimFunc(input, func(r rune) bool { return r <= 0x20 })
	} else {
		cp := *url
		p.url = &cp
		if !cp.opaque && cp.path != "" {
			p.segs = strings.Split(cp.path[1:], "/")
		}
		// The url crate's pathname setter on a file URL also drops leading
		// empty segments.
		p.fileAuthority = override == statePathStart && cp.scheme == "file"
	}
	p.input = []rune(removeTabNewline(input))

	// Run each state on the code point at the pointer until the pointer passes
	// the input's end or a state returns.
	state := override
	if state == stateNone {
		state = stateSchemeStart
	}
	for {
		c := eof
		if p.pointer >= 0 && p.pointer < len(p.input) {
			c = p.input[p.pointer]
		}
		next, done, err := p.step(state, c)
		if err != nil {
			if override == stateNone {
				return nil, err
			}
			p.serializePath()
			return p.url, err
		}
		if done {
			break
		}
		state = next
		if p.pointer >= len(p.input) {
			break
		}
		p.pointer++
	}

	// Join the gathered segments into the path.
	p.serializePath()
	return p.url, nil
}

// serializePath writes the path segments into the URL.
func (p *urlParser) serializePath() {
	// An opaque path is already a string.
	if !p.url.opaque {
		p.url.path = ""
		for _, s := range p.segs {
			p.url.path += "/" + s
		}
	}
}

// step runs one state on c and returns the next state, or done when the
// state ends the run early, as a state override does.
func (p *urlParser) step(state urlState, c rune) (urlState, bool, error) {
	switch state {
	case stateSchemeStart, stateScheme, stateNoScheme:
		return p.schemeStates(state, c)
	case stateSpecialRelativeOrAuthority, statePathOrAuthority, stateRelative, stateRelativeSlash,
		stateSpecialAuthoritySlashes, stateSpecialAuthorityIgnoreSlashes:
		return p.relativeStates(state, c), false, nil
	case stateAuthority:
		return p.authority(c)
	case stateHost, stateHostname:
		return p.host(state, c)
	case statePort:
		return p.port(c)
	case stateFile, stateFileSlash:
		return p.fileStates(state, c), false, nil
	case stateFileHost:
		return p.fileHost(c)
	case statePathStart:
		return p.pathStart(c), false, nil
	case statePath:
		return p.path(c), false, nil
	case stateOpaquePath:
		return p.opaquePath(c), false, nil
	case stateQuery:
		return p.query(c), false, nil
	}
	if c != eof {
		p.url.fragment += percentEncode(string(c), inFragmentSet)
	}
	return stateFragment, false, nil
}

// remaining is the input after the pointer.
func (p *urlParser) remaining() []rune {
	if p.pointer+1 >= len(p.input) {
		return nil
	}
	return p.input[p.pointer+1:]
}

// special reports whether the URL's scheme is special.
func (p *urlParser) special() bool { return isSpecialScheme(p.url.scheme) }

// endsHost reports whether c ends an authority, host or path segment: the
// input's end, a slash, "?" or "#", or a backslash in a special URL.
func (p *urlParser) endsHost(c rune) bool {
	return c == eof || c == '/' || c == '?' || c == '#' || (c == '\\' && p.special())
}

// takeBuf returns the buffer and empties it.
func (p *urlParser) takeBuf() string {
	s := p.buf.String()
	p.buf.Reset()
	return s
}

// schemeStates runs the scheme start, scheme and no scheme states.
func (p *urlParser) schemeStates(state urlState, c rune) (urlState, bool, error) {
	// Scheme start: a letter begins a scheme; anything else, without an
	// override, means the input has none.
	u := p.url
	switch state {
	case stateSchemeStart:
		if isASCIIAlpha(c) {
			p.buf.WriteRune(toASCIILower(c))
			return stateScheme, false, nil
		}
		if p.override != stateNone {
			return 0, false, errInvalidScheme
		}
		p.pointer--
		return stateNoScheme, false, nil
	case stateNoScheme:
		return p.noScheme(c)
	}

	// Scheme: gather scheme characters until the colon; anything else
	// restarts without a scheme.
	if isASCIIAlpha(c) || (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.' {
		p.buf.WriteRune(toASCIILower(c))
		return stateScheme, false, nil
	}
	if c != ':' {
		if p.override != stateNone {
			return 0, false, errInvalidScheme
		}
		p.buf.Reset()
		p.pointer = -1
		return stateNoScheme, false, nil
	}

	// A protocol setter can't change specialness, give file credentials or a
	// port, or leave a file URL with an empty host.
	scheme := p.takeBuf()
	if p.override != stateNone {
		if isSpecialScheme(u.scheme) != isSpecialScheme(scheme) ||
			(scheme == "file" && (u.username != "" || u.password != "" || u.port != "")) ||
			(u.scheme == "file" && u.hasHost && u.host == "") {
			return 0, true, nil
		}
		u.scheme = scheme
		if def, ok := specialDefaultPorts[scheme]; ok && u.port == def {
			u.port = ""
		}
		return 0, true, nil
	}
	u.scheme = scheme

	// Continue by the scheme's kind.
	switch {
	case scheme == "file":
		return stateFile, false, nil
	case p.special() && p.base != nil && p.base.scheme == scheme:
		return stateSpecialRelativeOrAuthority, false, nil
	case p.special():
		return stateSpecialAuthoritySlashes, false, nil
	case len(p.remaining()) > 0 && p.remaining()[0] == '/':
		p.pointer++
		return statePathOrAuthority, false, nil
	}
	u.opaque, u.path = true, ""
	return stateOpaquePath, false, nil
}

// noScheme resolves a scheme-less input against the base: only a fragment
// against an opaque base, otherwise relative or file.
func (p *urlParser) noScheme(c rune) (urlState, bool, error) {
	// Fail without a usable base; copy an opaque base for a fragment.
	b := p.base
	switch {
	case b == nil:
		return 0, false, errInvalidScheme
	case b.opaque && c != '#':
		return 0, false, errOpaqueBase
	case b.opaque:
		u := p.url
		u.scheme, u.opaque, u.path = b.scheme, true, b.path
		u.query, u.hasQuery = b.query, b.hasQuery
		u.fragment, u.hasFragment = "", true
		return stateFragment, false, nil
	}
	p.pointer--
	if b.scheme != "file" {
		return stateRelative, false, nil
	}
	return stateFile, false, nil
}

// copyAuthority copies the base's credentials, host and port.
func (p *urlParser) copyAuthority() {
	u, b := p.url, p.base
	u.username, u.password, u.host, u.hasHost, u.port = b.username, b.password, b.host, b.hasHost, b.port
}

// baseSegs is a copy of the base's path segments.
func (p *urlParser) baseSegs() []string {
	if p.base.path == "" {
		return nil
	}
	return strings.Split(p.base.path[1:], "/")
}

// relativeStates runs the states between a scheme and an authority or path.
func (p *urlParser) relativeStates(state urlState, c rune) urlState {
	// Pick an authority after two slashes, else a path.
	rem := p.remaining()
	switch state {
	case stateSpecialRelativeOrAuthority, stateSpecialAuthoritySlashes:
		if c == '/' && len(rem) > 0 && rem[0] == '/' {
			p.pointer++
			return stateSpecialAuthorityIgnoreSlashes
		}
		p.pointer--
		if state == stateSpecialRelativeOrAuthority {
			return stateRelative
		}
		return stateSpecialAuthorityIgnoreSlashes
	case statePathOrAuthority:
		if c == '/' {
			return stateAuthority
		}
		p.pointer--
		return statePath
	case stateSpecialAuthorityIgnoreSlashes:
		if c != '/' && c != '\\' {
			p.pointer--
			return stateAuthority
		}
		return stateSpecialAuthorityIgnoreSlashes
	case stateRelativeSlash:
		// As in the url crate, a backslash counts as a slash here in every
		// scheme, and a pair other than "//" skips every slash after it.
		if c == '/' && p.input[p.pointer-1] == '/' {
			return stateAuthority
		}
		if c == '/' || c == '\\' {
			return stateSpecialAuthorityIgnoreSlashes
		}
		p.copyAuthority()
		p.pointer--
		return statePath
	}

	// Relative: take the base's scheme, then its authority, path and query
	// unless the input replaces them.
	u, b := p.url, p.base
	u.scheme = b.scheme
	if c == '/' || c == '\\' {
		return stateRelativeSlash
	}

	// Inherit everything the input has not yet replaced.
	p.copyAuthority()
	p.segs = p.baseSegs()
	u.query, u.hasQuery = b.query, b.hasQuery
	switch c {
	case '?':
		u.query, u.hasQuery = "", true
		return stateQuery
	case '#':
		u.fragment, u.hasFragment = "", true
		return stateFragment
	case eof:
		return stateRelative
	}
	u.query, u.hasQuery = "", false
	p.shortenPath()
	p.pointer--
	return statePath
}

// authority gathers credentials up to the last "@" before the host.
func (p *urlParser) authority(c rune) (urlState, bool, error) {
	// At "@", split the buffer into the username and password.
	u := p.url
	if c == '@' {
		text := p.takeBuf()
		if p.atSignSeen {
			text = "%40" + text
		}
		p.atSignSeen = true
		for _, r := range text {
			if r == ':' && !p.passwordTokenSeen {
				p.passwordTokenSeen = true
				continue
			}
			enc := percentEncode(string(r), inUserinfoSet)
			if p.passwordTokenSeen {
				u.password += enc
			} else {
				u.username += enc
			}
		}
		return stateAuthority, false, nil
	}

	// At the end of the authority, back up to parse the host.
	if p.endsHost(c) {
		if p.atSignSeen && p.buf.Len() == 0 {
			return 0, false, errInvalidHost
		}
		p.pointer -= len([]rune(p.takeBuf())) + 1
		return stateHost, false, nil
	}
	p.buf.WriteRune(c)
	return stateAuthority, false, nil
}

// host gathers a host up to a port or the end of the authority.
func (p *urlParser) host(state urlState, c rune) (urlState, bool, error) {
	// A file URL's host setter parses a file host.
	u := p.url
	if p.override != stateNone && u.scheme == "file" {
		p.pointer--
		return stateFileHost, false, nil
	}

	// A colon outside brackets ends the host before a port.
	if c == ':' && !p.insideBrackets {
		if p.buf.Len() == 0 {
			return 0, false, errInvalidHost
		}
		if p.override == stateHostname {
			return 0, false, errInvalidHost
		}
		host, ok := parseHost(p.takeBuf(), p.special())
		if !ok {
			return 0, false, errInvalidHost
		}
		u.host, u.hasHost = host, true
		return statePort, false, nil
	}

	// The end of the authority ends the host.
	if p.endsHost(c) {
		p.pointer--
		if p.special() && p.buf.Len() == 0 {
			return 0, false, errInvalidHost
		}
		if p.override != stateNone && p.buf.Len() == 0 && (u.username != "" || u.password != "" || u.port != "") {
			return 0, false, errInvalidHost
		}
		host, ok := parseHost(p.takeBuf(), p.special())
		if !ok {
			return 0, false, errInvalidHost
		}
		u.host, u.hasHost = host, true
		return statePathStart, p.override != stateNone, nil
	}
	if c == '[' {
		p.insideBrackets = true
	} else if c == ']' {
		p.insideBrackets = false
	}
	p.buf.WriteRune(c)
	return state, false, nil
}

// port gathers a port's digits.
func (p *urlParser) port(c rune) (urlState, bool, error) {
	// Gather digits; anything but a host terminator is an error.
	if c >= '0' && c <= '9' {
		p.buf.WriteRune(c)
		return statePort, false, nil
	}
	if !p.endsHost(c) && p.override == stateNone {
		return 0, false, errInvalidPort
	}

	// Store the port, dropping the scheme's default.
	if p.buf.Len() > 0 {
		n, ok := leadingPort(p.takeBuf())
		if !ok {
			return 0, false, errInvalidPort
		}
		p.url.port = p.url.portText(n)
		if p.override != stateNone {
			return 0, true, nil
		}
	}
	if p.override != stateNone {
		return 0, false, errInvalidPort
	}
	p.pointer--
	return statePathStart, false, nil
}

// fileStates runs the file and file slash states.
func (p *urlParser) fileStates(state urlState, c rune) urlState {
	// File slash: a second slash starts a host; otherwise inherit the base's
	// host and drive letter.
	u, b := p.url, p.base
	baseFile := b != nil && b.scheme == "file"
	if state == stateFileSlash {
		if c == '/' || c == '\\' {
			return stateFileHost
		}
		if baseFile {
			u.host, u.hasHost = b.host, b.hasHost
			if bs := p.baseSegs(); !startsWithDriveLetter(p.input[p.pointer:]) && len(bs) > 0 && isDriveLetter(bs[0], true) {
				p.segs = append(p.segs, bs[0])
			}
		}
		p.pointer--
		return statePath
	}

	// File: a slash may start a host; otherwise inherit the base's host, path
	// and query unless the input replaces them.
	u.scheme, u.host, u.hasHost = "file", "", true
	if c == '/' || c == '\\' {
		return stateFileSlash
	}
	if !baseFile {
		p.pointer--
		return statePath
	}

	// Inherit the file base's host, path and query.
	u.host, u.hasHost = b.host, b.hasHost
	p.segs = p.baseSegs()
	u.query, u.hasQuery = b.query, b.hasQuery
	switch c {
	case '?':
		u.query, u.hasQuery = "", true
		return stateQuery
	case '#':
		u.fragment, u.hasFragment = "", true
		return stateFragment
	case eof:
		return stateFile
	}
	u.query, u.hasQuery = "", false
	if !startsWithDriveLetter(p.input[p.pointer:]) {
		p.shortenPath()
	} else {
		p.segs = nil
	}
	p.pointer--
	return statePath
}

// fileHost gathers a file URL's host; a drive letter there is a path.
func (p *urlParser) fileHost(c rune) (urlState, bool, error) {
	// Gather until a terminator, then classify what was gathered.
	if c != eof && c != '/' && c != '\\' && c != '?' && c != '#' {
		p.buf.WriteRune(c)
		return stateFileHost, false, nil
	}
	p.pointer--
	u := p.url
	switch text := p.buf.String(); {
	case p.override == stateNone && isDriveLetter(text, false):
		return statePath, false, nil
	case p.override == stateNone:
		p.fileAuthority = true
	}
	switch text := p.buf.String(); {
	case text == "":
		u.host, u.hasHost = "", true
		p.keepDriveLetters = true
		return statePathStart, p.override != stateNone, nil
	default:
		host, ok := parseHost(p.takeBuf(), true)
		if !ok {
			return 0, false, errInvalidHost
		}
		if host == "localhost" {
			host = ""
			p.keepDriveLetters = true
		}
		u.host, u.hasHost = host, true
		return statePathStart, p.override != stateNone, nil
	}
}

// pathStart begins a path, or a query or fragment where one may follow.
func (p *urlParser) pathStart(c rune) urlState {
	u := p.url
	switch {
	case p.special():
		if c != '/' && c != '\\' {
			p.pointer--
		}
		return statePath
	case p.override == stateNone && c == '?':
		u.query, u.hasQuery = "", true
		return stateQuery
	case p.override == stateNone && c == '#':
		u.fragment, u.hasFragment = "", true
		return stateFragment
	case c != eof:
		if c != '/' {
			p.pointer--
		}
		return statePath
	case p.override != stateNone && !u.hasHost:
		p.segs = append(p.segs, "")
	}
	return statePathStart
}

// path gathers path segments, resolving dot segments as each ends.
func (p *urlParser) path(c rune) urlState {
	// Gather the segment's code points, percent-encoded.
	slash := c == '/' || (p.special() && c == '\\')
	if c != eof && !slash && (p.override != stateNone || (c != '?' && c != '#')) {
		p.buf.WriteString(percentEncode(string(c), inPathSet))
		return statePath
	}

	// End the segment: ".." pops, "." drops, and a file URL's first segment
	// normalizes a drive letter.
	seg := p.takeBuf()
	switch {
	case isDoubleDotSegment(seg):
		// As in the url crate, ".." never removes a drive letter segment, in
		// any scheme.
		if n := len(p.segs); n == 0 || !isDriveLetter(p.segs[n-1], false) {
			p.shortenPath()
		}
		if !slash {
			p.segs = append(p.segs, "")
		}
	case isSingleDotSegment(seg):
		if !slash {
			p.segs = append(p.segs, "")
		}
	case p.fileAuthority && len(p.segs) == 0 && seg == "" && slash:
		// Dropping one also leaves a later "C|" unnormalized.
		p.keepDriveLetters = true
	default:
		if p.url.scheme == "file" && len(p.segs) == 0 && !p.keepDriveLetters && isDriveLetter(seg, false) {
			seg = seg[:1] + ":"
		}
		p.segs = append(p.segs, seg)
	}

	// Go on to a query or fragment.
	u := p.url
	switch c {
	case '?':
		u.query, u.hasQuery = "", true
		return stateQuery
	case '#':
		u.fragment, u.hasFragment = "", true
		return stateFragment
	}
	return statePath
}

// opaquePath gathers an opaque path.
func (p *urlParser) opaquePath(c rune) urlState {
	u := p.url
	switch c {
	case '?':
		u.query, u.hasQuery = "", true
		return stateQuery
	case '#':
		u.fragment, u.hasFragment = "", true
		return stateFragment
	case eof:
		return stateOpaquePath
	}
	u.path += percentEncode(string(c), inC0ControlSet)
	return stateOpaquePath
}

// query gathers the query, encoding it when it ends.
func (p *urlParser) query(c rune) urlState {
	// Gather until a fragment starts, or to the end in override mode.
	u := p.url
	if c != eof && (p.override != stateNone || c != '#') {
		p.buf.WriteRune(c)
		return stateQuery
	}
	u.query += percentEncode(p.takeBuf(), u.querySet())
	if c == '#' {
		u.fragment, u.hasFragment = "", true
		return stateFragment
	}
	return stateQuery
}

// shortenPath drops the last path segment, except a file URL's lone drive
// letter.
func (p *urlParser) shortenPath() {
	if p.url.scheme == "file" && len(p.segs) == 1 && isDriveLetter(p.segs[0], true) {
		return
	}
	if len(p.segs) > 0 {
		p.segs = p.segs[:len(p.segs)-1]
	}
}

// isDriveLetter reports whether s is a Windows drive letter: a letter then
// ":", or "|" when not normalized.
func isDriveLetter(s string, normalized bool) bool {
	if len(s) != 2 || !isASCIIAlpha(rune(s[0])) {
		return false
	}
	return s[1] == ':' || (!normalized && s[1] == '|')
}

// startsWithDriveLetter reports whether rs starts with a drive letter that
// ends there or before a slash, backslash, "?" or "#".
func startsWithDriveLetter(rs []rune) bool {
	if len(rs) < 2 || !isASCIIAlpha(rs[0]) || (rs[1] != ':' && rs[1] != '|') {
		return false
	}
	return len(rs) == 2 || strings.ContainsRune("/\\?#", rs[2])
}

// isASCIIAlpha reports whether c is an ASCII letter.
func isASCIIAlpha(c rune) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// toASCIILower lowercases an ASCII letter.
func toASCIILower(c rune) rune {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

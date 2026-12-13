package mobile

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/core"
)

const (
	// MaxRequestBytes is the maximum allowed fetch request body size (256 KB).
	MaxRequestBytes = 256 * 1024
	// MaxResponseBytes is the maximum allowed fetch response body size (2 MB).
	MaxResponseBytes = 2 * 1024 * 1024
	// FetchTimeout is the total per-request deadline including redirects.
	FetchTimeout = 15 * time.Second
	// MaxInFlight is the maximum concurrent fetch requests per run.
	MaxInFlight = 4
	// MaxPerSecond is the maximum fetch requests started per second per run.
	MaxPerSecond = 10
	// MaxRedirects is the maximum number of HTTP redirects followed per request.
	MaxRedirects = 5

	defaultHTTPSPort    = 443
	defaultHTTPPort     = 80
	bytesPerKB          = 1024
	bytesPerMB          = 1024 * 1024
	cgnatFirstOctet     = 100
	cgnatSecondMin      = 64
	cgnatSecondMax      = 128
	multicastFirstOctet = 224
)

var allowedMethods = map[string]struct{}{
	"GET": {}, "POST": {}, "PUT": {}, "PATCH": {}, "DELETE": {}, "HEAD": {},
}

// droppedHeaders are request headers the program cannot set (cookies and transport-owned headers).
var droppedHeaders = map[string]struct{}{
	"cookie":              {},
	"cookie2":             {},
	"host":                {},
	"content-length":      {},
	"connection":          {},
	"keep-alive":          {},
	"transfer-encoding":   {},
	"te":                  {},
	"trailer":             {},
	"upgrade":             {},
	"proxy-authorization": {},
	"proxy-connection":    {},
}

// HttpHeader is a single HTTP header name/value pair.
type HttpHeader struct {
	Name  string
	Value string
}

// FetchRequest describes one HTTP exchange for a FetchTransport to execute.
type FetchRequest struct {
	ID               uint64
	URL              string
	Addresses        []string
	Method           string
	Headers          []HttpHeader
	Body             []byte
	TimeoutMs        uint64
	MaxResponseBytes uint64
}

// FetchResponse is the raw response returned by a FetchTransport without following redirects.
type FetchResponse struct {
	Status        uint16
	Headers       []HttpHeader
	Body          []byte
	RemoteAddress *string
}

// FetchTransport executes HTTP requests on behalf of a live run.
type FetchTransport interface {
	// Start begins executing request and must invoke completion.Succeed or completion.Fail once.
	Start(request FetchRequest, completion *FetchCompletion)
	// Cancel aborts an in-flight request by ID if it is still running.
	Cancel(id uint64)
}

type fetchOutcome struct {
	response FetchResponse
	errMsg   string
	failed   bool
}

// FetchCompletion receives the single outcome of a FetchTransport.Start call.
// Calls after the first Succeed or Fail are ignored.
type FetchCompletion struct {
	once sync.Once
	ch   chan fetchOutcome
}

// NewFetchCompletion creates a FetchCompletion wired to an internal single-slot channel.
func NewFetchCompletion() *FetchCompletion {
	return &FetchCompletion{ch: make(chan fetchOutcome, 1)}
}

// Succeed delivers a successful FetchResponse.
func (c *FetchCompletion) Succeed(response FetchResponse) {
	c.once.Do(func() {
		c.ch <- fetchOutcome{response: response}
	})
}

// Fail delivers a transport-level failure message.
func (c *FetchCompletion) Fail(message string) {
	c.once.Do(func() {
		c.ch <- fetchOutcome{errMsg: message, failed: true}
	})
}

// IsPublicAddress reports whether address (an IPv4 or IPv6 literal) is a public unicast
// address reachable by a widget: not loopback, private, link-local, CGNAT, unspecified,
// multicast, documentation, or reserved.
func IsPublicAddress(address string) bool {
	trimmed := strings.Trim(address, "[]")
	ip, err := netip.ParseAddr(trimmed)
	if err != nil || ip.Zone() != "" {
		return false
	}
	return isPublicIP(ip)
}

func isPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Is4() {
		return isPublicV4(ip.As4())
	}
	if ip.Is6() {
		return isPublicV6(ip)
	}
	return false
}

func isPublicV4(b [4]byte) bool {
	// Reject local/private/CGNAT ranges, 0/8, IETF protocol (192.0.0/24), documentation, multicast (224/4), and reserved (240/4).
	a, c1, c2 := b[0], b[1], b[2]
	if isLocalV4(b) || a == 0 || (a == 192 && c1 == 0 && c2 == 0) || isDocumentationV4(b) || a >= multicastFirstOctet {
		return false
	}
	return true
}

func isDocumentationV4(b [4]byte) bool {
	return (b[0] == 192 && b[1] == 0 && b[2] == 2) ||
		(b[0] == 198 && b[1] == 51 && b[2] == 100) ||
		(b[0] == 203 && b[1] == 0 && b[2] == 113)
}

// isPublicV6 reports whether an IPv6 address is globally reachable. It allowlists global unicast (2000::/3), then
// refuses the ranges inside it that are not globally reachable, and judges an address that embeds an IPv4 address
// (NAT64 64:ff9b::/96, 6to4, ISATAP) by that IPv4 address, so NAT64 keeps working on IPv6-only cellular networks
// while a private, loopback or link-local IPv4 address cannot be reached through it.
func isPublicV6(ip netip.Addr) bool {
	// Judge an IPv4-mapped address and the NAT64 well-known prefix (RFC 6052) by their embedded IPv4 address.
	if ip.Is4In6() {
		return isPublicV4(ip.Unmap().As4())
	}
	raw := ip.As16()
	var s [8]uint16
	for i := range s {
		s[i] = uint16(raw[2*i])<<8 | uint16(raw[2*i+1])
	}
	embedded := func(hi, lo uint16) [4]byte { return [4]byte{byte(hi >> 8), byte(hi), byte(lo >> 8), byte(lo)} }
	if s[0] == 0x0064 && s[1] == 0xff9b && s[2] == 0 && s[3] == 0 && s[4] == 0 && s[5] == 0 {
		return isPublicV4(embedded(s[6], s[7]))
	}

	// Refuse everything outside global unicast: ::/8, 100::/8, 64:ff9b:1::/48, ULA, link-local, site-local,
	// multicast and unassigned space.
	if s[0]&0xe000 != 0x2000 {
		return false
	}

	// Judge 6to4 (2002::/16) by the IPv4 address in its second and third segments.
	if s[0] == 0x2002 && !isPublicV4(embedded(s[1], s[2])) {
		return false
	}

	// Refuse the ranges inside 2000::/3 that are not globally reachable: Teredo (2001::/32), benchmarking
	// (2001:2::/48), ORCHID (2001:10::/28), ORCHIDv2 (2001:20::/28), Drone Remote ID (2001:30::/28), and
	// documentation (2001:db8::/32, 3fff::/20).
	if s[0] == 0x2001 {
		switch {
		case s[1] == 0, s[1] == 0x0002 && s[2] == 0, s[1]&0xfff0 == 0x0010, s[1]&0xfff0 == 0x0020,
			s[1]&0xfff0 == 0x0030, s[1] == 0x0db8:
			return false
		}
	}
	if s[0] == 0x3fff && s[1]&0xf000 == 0 {
		return false
	}

	// Judge ISATAP (RFC 5214) by the IPv4 address in its lower 32 bits.
	if s[4]&0xfcff == 0 && s[5] == 0x5efe {
		return isPublicV4(embedded(s[6], s[7]))
	}
	return true
}

func isLocalIP(ip netip.Addr) bool {
	// Normalize IPv4-mapped IPv6 addresses so IPv4 local ranges apply uniformly.
	ip = ip.Unmap()
	if ip.Is4() {
		return isLocalV4(ip.As4())
	}
	if ip.Is6() {
		raw := ip.As16()
		first := uint16(raw[0])<<8 | uint16(raw[1])
		return ip.IsLoopback() || (first&0xfe00) == 0xfc00 || (first&0xffc0) == 0xfe80
	}
	return false
}

func isLocalV4(b [4]byte) bool {
	a, c1 := b[0], b[1]
	return a == 127 ||
		a == 10 ||
		(a == 172 && c1 >= 16 && c1 <= 31) ||
		(a == 192 && c1 == 168) ||
		(a == 169 && c1 == 254) ||
		(a == cgnatFirstOctet && c1 >= cgnatSecondMin && c1 < cgnatSecondMax)
}

func isReachableIP(ip netip.Addr, localNetwork bool) bool {
	return isPublicIP(ip) || (localNetwork && isLocalIP(ip))
}

// FetchRejection represents a structured fetch error visible to guest code.
type FetchRejection struct {
	Kind    string
	Message string
}

// NewFetchRejection creates a FetchRejection with kind and message.
func NewFetchRejection(kind, message string) *FetchRejection {
	return &FetchRejection{Kind: kind, Message: message}
}

// DeniedRejection creates a CapabilityDenied rejection.
func DeniedRejection(message string) *FetchRejection {
	return NewFetchRejection("CapabilityDenied", message)
}

// RateLimitedRejection creates a RateLimited rejection.
func RateLimitedRejection(message string) *FetchRejection {
	return NewFetchRejection("RateLimited", message)
}

// Denial returns "CapabilityDenied: <message>" when the rejection is a capability denial.
func (r *FetchRejection) Denial() (string, bool) {
	if r == nil || r.Kind != "CapabilityDenied" {
		return "", false
	}
	return fmt.Sprintf("%s: %s", r.Kind, r.Message), true
}

// Value converts the rejection into a located HostError and records it on thrown.
func (r *FetchRejection) Value(thrown *Thrown) core.HostValue {
	thrown.Named(r.Kind, r.Message)
	err := core.NamedHostError(r.Kind, r.Message).
		WithField("kind", core.StringValue(r.Kind))
	return core.LocatedErrorValue(err)
}

// Error implements the standard error interface.
func (r *FetchRejection) Error() string {
	return fmt.Sprintf("%s: %s", r.Kind, r.Message)
}

// ParsedRequest is a guest fetch request validated for shape, method, headers, and body size.
type ParsedRequest struct {
	URL     *url.URL
	Method  string
	Headers []HttpHeader
	Body    []byte
}

// ParseFetchRequest parses and validates a guest fetch argument ({ url, method?, headers?, body? | body64? } or URL string).
func ParseFetchRequest(value *core.HostValue) (*ParsedRequest, *FetchRejection) {
	bad := func(msg string) *FetchRejection {
		return NewFetchRejection("Network", fmt.Sprintf("invalid request: %s", msg))
	}
	if value == nil {
		return nil, bad("expected { url, method?, headers?, body? }")
	}

	// Extract and parse the URL from either a string shorthand or the object's url field.
	rawURL, rej := extractRequestURL(value, bad)
	if rej != nil {
		return nil, rej
	}
	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Scheme == "" {
		return nil, bad(fmt.Sprintf("%s: invalid URL", rawURL))
	}

	// Parse and validate the HTTP method (defaults to GET).
	method, rej := extractRequestMethod(value, bad)
	if rej != nil {
		return nil, rej
	}

	// Filter request headers, dropping forbidden and malformed headers.
	headers := extractRequestHeaders(value)

	// Decode body (UTF-8 string) or body64 (base64) and enforce the request size limit.
	body, rej := extractRequestBody(value, bad)
	if rej != nil {
		return nil, rej
	}

	return &ParsedRequest{
		URL:     parsedURL,
		Method:  method,
		Headers: headers,
		Body:    body,
	}, nil
}

func extractRequestURL(value *core.HostValue, bad func(string) *FetchRejection) (string, *FetchRejection) {
	if value.Kind == core.KindString {
		return value.Str, nil
	}
	field, ok := value.Get("url")
	if !ok {
		return "", bad("no url")
	}
	str, ok := field.AsStr()
	if !ok {
		return "", bad("no url")
	}
	return str, nil
}

func extractRequestMethod(value *core.HostValue, bad func(string) *FetchRejection) (string, *FetchRejection) {
	field, ok := value.Get("method")
	if !ok || field.Kind == core.KindUndefined || field.Kind == core.KindNull {
		return "GET", nil
	}
	str, ok := field.AsStr()
	if !ok {
		return "", bad("method isn't a string")
	}
	method := strings.ToUpper(str)
	if _, allowed := allowedMethods[method]; !allowed {
		return "", DeniedRejection(fmt.Sprintf("method %s isn't allowed (GET, POST, PUT, PATCH, DELETE, HEAD)", method))
	}
	return method, nil
}

func extractRequestHeaders(value *core.HostValue) []HttpHeader {
	field, ok := value.Get("headers")
	if !ok || field.Kind != core.KindObject {
		return nil
	}
	var headers []HttpHeader
	for _, entry := range field.Object {
		valStr, ok := headerValueString(entry.Value)
		if !ok {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(entry.Key))
		if name == "" || strings.ContainsAny(name, "\r\n") || strings.ContainsAny(valStr, "\r\n") {
			continue
		}
		if _, dropped := droppedHeaders[name]; dropped {
			continue
		}
		headers = append(headers, HttpHeader{Name: name, Value: valStr})
	}
	return headers
}

// headerValueString renders a string, number, or boolean header value; other kinds are skipped.
func headerValueString(v core.HostValue) (string, bool) {
	switch v.Kind {
	case core.KindString:
		return v.Str, true
	case core.KindNumber:
		switch {
		case math.IsInf(v.Number, 1):
			return "inf", true
		case math.IsInf(v.Number, -1):
			return "-inf", true
		}
		return strconv.FormatFloat(v.Number, 'f', -1, 64), true
	case core.KindBool:
		return strconv.FormatBool(v.Bool), true
	default:
		return "", false
	}
}

func extractRequestBody(value *core.HostValue, bad func(string) *FetchRejection) ([]byte, *FetchRejection) {
	var body []byte
	if b, ok := value.Get("body"); ok && b.Kind == core.KindString {
		body = []byte(b.Str)
	} else if b64, ok := value.Get("body64"); ok && b64.Kind == core.KindString {
		decoded, ok := Base64Decode(b64.Str)
		if !ok {
			return nil, bad("body64 isn't base64")
		}
		body = decoded
	}
	if len(body) > MaxRequestBytes {
		return nil, NewFetchRejection("TooLarge", fmt.Sprintf("the request body is over %d KB", MaxRequestBytes/bytesPerKB))
	}
	return body, nil
}

// HostAllowed reports whether host and port match at least one entry in allowed.
// Entries support exact hostnames, "*.suffix" wildcards (excluding the bare domain),
// "*" for any host, and an optional ":port" restriction.
func HostAllowed(host string, port uint16, allowed []string) bool {
	normalizedHost := strings.ToLower(strings.TrimRight(strings.Trim(host, "[]"), "."))
	for _, rawEntry := range allowed {
		entry := strings.ToLower(strings.TrimSpace(rawEntry))
		name, entryPort, hasPort := splitHostPortPattern(entry)
		if hasPort && entryPort != port {
			continue
		}
		name = strings.TrimRight(strings.Trim(name, "[]"), ".")
		if name == "*" {
			return true
		}
		if strings.HasPrefix(name, "*.") {
			suffix := name[2:]
			if len(normalizedHost) > len(suffix)+1 &&
				strings.HasSuffix(normalizedHost, suffix) &&
				normalizedHost[len(normalizedHost)-len(suffix)-1] == '.' {
				return true
			}
			continue
		}
		if normalizedHost == name {
			return true
		}
	}
	return false
}

func splitHostPortPattern(entry string) (string, uint16, bool) {
	idx := strings.LastIndexByte(entry, ':')
	if idx < 0 {
		return entry, 0, false
	}
	name, portStr := entry[:idx], entry[idx+1:]
	if strings.ContainsRune(name, ':') && !strings.HasSuffix(name, "]") {
		return entry, 0, false
	}
	p, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return name, 0, false
	}
	return name, uint16(p), true
}

// HostResolver resolves a domain name to IP addresses.
type HostResolver func(host string) ([]netip.Addr, error)

func defaultResolveHost(host string) ([]netip.Addr, error) {
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, err
	}
	out := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		if addr, ok := netip.AddrFromSlice(ip); ok {
			out = append(out, addr.Unmap())
		}
	}
	return out, nil
}

func checkFetchURL(u *url.URL, allowed []string, localNetwork bool, resolve HostResolver) ([]netip.Addr, *FetchRejection) {
	// Validate scheme and forbid embedded credentials.
	isHTTP := false
	switch u.Scheme {
	case "https":
	case "http":
		if !localNetwork {
			return nil, DeniedRejection(fmt.Sprintf("only https: URLs, not %s:", u.Scheme))
		}
		isHTTP = true
	default:
		return nil, DeniedRejection(fmt.Sprintf("only https: URLs, not %s:", u.Scheme))
	}
	if u.User != nil {
		if _, hasPassword := u.User.Password(); u.User.Username() != "" || hasPassword {
			return nil, DeniedRejection("URLs with credentials aren't allowed")
		}
	}

	// Extract host, port, and verify against the allowlist.
	host := u.Hostname()
	if host == "" {
		return nil, DeniedRejection("the URL has no host")
	}
	port := urlPortOrDefault(u)
	name := strings.ToLower(strings.TrimRight(host, "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		// Compare IP literals in their canonical form, as the URL parser serializes them.
		name = ip.String()
	}
	if !HostAllowed(name, port, allowed) {
		return nil, DeniedRejection(fmt.Sprintf("%s isn't among the hosts this widget may reach", name))
	}

	// Resolve host to IP addresses and verify reachability of every address.
	addresses, rej := resolveAndFilterAddresses(name, localNetwork, resolve)
	if rej != nil {
		return nil, rej
	}
	for _, ip := range addresses {
		if !isReachableIP(ip, localNetwork) {
			what := "a public"
			if localNetwork {
				what = "a public or local"
			}
			return nil, DeniedRejection(fmt.Sprintf("%s is at %s, which isn't %s address", name, ip, what))
		}
		if isHTTP && !isLocalIP(ip) {
			return nil, DeniedRejection(fmt.Sprintf("http: only to the local network, and %s is at %s", name, ip))
		}
	}
	return addresses, nil
}

func urlPortOrDefault(u *url.URL) uint16 {
	if p := u.Port(); p != "" {
		if parsed, err := strconv.ParseUint(p, 10, 16); err == nil {
			return uint16(parsed)
		}
	}
	if u.Scheme == "http" {
		return defaultHTTPPort
	}
	return defaultHTTPSPort
}

func resolveAndFilterAddresses(name string, localNetwork bool, resolve HostResolver) ([]netip.Addr, *FetchRejection) {
	if ip, err := netip.ParseAddr(name); err == nil {
		return []netip.Addr{ip.Unmap()}, nil
	}
	if !localNetwork && (name == "localhost" || strings.HasSuffix(name, ".localhost") || strings.HasSuffix(name, ".local")) {
		return nil, DeniedRejection(fmt.Sprintf("%s is a local name", name))
	}
	if resolve == nil {
		resolve = defaultResolveHost
	}
	raw, err := resolve(name)
	if err != nil {
		return nil, NewFetchRejection("Network", fmt.Sprintf("can't resolve %s: %v", name, err))
	}
	// Deduplicate resolved addresses while preserving order.
	seen := make(map[netip.Addr]struct{}, len(raw))
	out := make([]netip.Addr, 0, len(raw))
	for _, addr := range raw {
		if _, ok := seen[addr]; !ok {
			seen[addr] = struct{}{}
			out = append(out, addr)
		}
	}
	if len(out) == 0 {
		return nil, NewFetchRejection("Network", fmt.Sprintf("%s has no address", name))
	}
	return out, nil
}

// FetchBudget enforces per-run concurrency and per-second rate limits for fetch requests.
type FetchBudget struct {
	mu       sync.Mutex
	inFlight int
	recent   []time.Time
	now      func() time.Time
}

// NewFetchBudget creates a FetchBudget using time.Now.
func NewFetchBudget() *FetchBudget {
	return &FetchBudget{now: time.Now}
}

// Admit checks concurrency and rate limits and reserves a fetch slot if permitted.
func (b *FetchBudget) Admit() *FetchRejection {
	b.mu.Lock()
	defer b.mu.Unlock()

	// Evict timestamps older than one second from the sliding window.
	now := time.Now()
	if b.now != nil {
		now = b.now()
	}
	cutoff := now.Add(-time.Second)
	drop := 0
	for drop < len(b.recent) && !b.recent[drop].After(cutoff) {
		drop++
	}
	if drop > 0 {
		b.recent = append(b.recent[:0], b.recent[drop:]...)
	}

	// Enforce in-flight and per-second caps.
	if b.inFlight >= MaxInFlight {
		return RateLimitedRejection(fmt.Sprintf("at most %d requests in flight", MaxInFlight))
	}
	if len(b.recent) >= MaxPerSecond {
		return RateLimitedRejection(fmt.Sprintf("at most %d requests a second", MaxPerSecond))
	}
	b.inFlight++
	b.recent = append(b.recent, now)
	return nil
}

// Release decrements the in-flight counter when a fetch finishes.
func (b *FetchBudget) Release() {
	b.mu.Lock()
	if b.inFlight > 0 {
		b.inFlight--
	}
	b.mu.Unlock()
}

var nextFetchID atomic.Uint64

// PerformFetch executes a validated request through transport, enforcing URL checks,
// DNS pinning, remote address verification, response size limits, timeout, and redirects.
func PerformFetch(
	ctx context.Context,
	transport FetchTransport,
	allowed []string,
	localNetwork bool,
	request *ParsedRequest,
	resolve HostResolver,
) (core.HostValue, *FetchRejection) {
	// Initialize mutable hop state and overall deadline.
	deadline := time.Now().Add(FetchTimeout)
	currentURL := request.URL
	method := request.Method
	headers := append([]HttpHeader(nil), request.Headers...)
	body := request.Body

	for hop := 0; ; hop++ {
		addresses, rej := checkFetchURL(currentURL, allowed, localNetwork, resolve)
		if rej != nil {
			return core.HostValue{}, rej
		}
		resp, rej := executeSingleHop(ctx, transport, currentURL, addresses, method, headers, body, deadline)
		if rej != nil {
			return core.HostValue{}, rej
		}
		if rej := verifyResponse(currentURL, resp, localNetwork); rej != nil {
			return core.HostValue{}, rej
		}

		// Follow redirects up to MaxRedirects; otherwise return the response value.
		location, isRedirect := redirectLocation(resp)
		if !isRedirect {
			return ResponseValue(currentURL.String(), resp), nil
		}
		if hop == MaxRedirects {
			return core.HostValue{}, NewFetchRejection("Network", fmt.Sprintf("more than %d redirects", MaxRedirects))
		}
		nextURL, err := currentURL.Parse(location)
		if err != nil {
			return core.HostValue{}, NewFetchRejection("Network", fmt.Sprintf("bad redirect to %s: %v", location, err))
		}
		currentURL = nextURL
		if resp.Status == 303 || ((resp.Status == 301 || resp.Status == 302) && method == "POST") {
			if method != "HEAD" {
				method = "GET"
			}
			body = nil
			headers = stripContentHeaders(headers)
		}
	}
}

func executeSingleHop(
	ctx context.Context,
	transport FetchTransport,
	u *url.URL,
	addresses []netip.Addr,
	method string,
	headers []HttpHeader,
	body []byte,
	deadline time.Time,
) (FetchResponse, *FetchRejection) {
	// Dispatch the request to the transport.
	id := nextFetchID.Add(1)
	completion := NewFetchCompletion()
	addrStrings := make([]string, len(addresses))
	for i, a := range addresses {
		addrStrings[i] = a.String()
	}
	left := time.Until(deadline)
	if left < 0 {
		left = 0
	}
	transport.Start(FetchRequest{
		ID:               id,
		URL:              u.String(),
		Addresses:        addrStrings,
		Method:           method,
		Headers:          headers,
		Body:             body,
		TimeoutMs:        uint64(left.Milliseconds()),
		MaxResponseBytes: MaxResponseBytes,
	}, completion)

	// Wait for completion, cancellation, or the overall request deadline.
	remaining := time.Until(deadline)
	if remaining <= 0 {
		transport.Cancel(id)
		return FetchResponse{}, NewFetchRejection("Timeout", fmt.Sprintf("no response within %d s", int(FetchTimeout.Seconds())))
	}
	var done <-chan struct{}
	if ctx != nil {
		if ctx.Err() != nil {
			transport.Cancel(id)
			return FetchResponse{}, NewFetchRejection("Network", "the run stopped")
		}
		done = ctx.Done()
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case out := <-completion.ch:
		if out.failed {
			return FetchResponse{}, NewFetchRejection("Network", out.errMsg)
		}
		return out.response, nil
	case <-done:
		transport.Cancel(id)
		return FetchResponse{}, NewFetchRejection("Network", "the run stopped")
	case <-timer.C:
		transport.Cancel(id)
		return FetchResponse{}, NewFetchRejection("Timeout", fmt.Sprintf("no response within %d s", int(FetchTimeout.Seconds())))
	}
}

func verifyResponse(u *url.URL, resp FetchResponse, localNetwork bool) *FetchRejection {
	// Re-check the transport-reported remote IP address if provided.
	if resp.RemoteAddress != nil {
		addr := *resp.RemoteAddress
		clean := strings.Trim(addr, "[]")
		if zoneIdx := strings.IndexByte(clean, '%'); zoneIdx >= 0 {
			clean = clean[:zoneIdx]
		}
		ip, err := netip.ParseAddr(clean)
		isHTTP := u.Scheme == "http"
		if err != nil || !isReachableIP(ip, localNetwork) || (isHTTP && !isLocalIP(ip)) {
			return DeniedRejection(fmt.Sprintf("%s connected to %s, which this widget may not reach", u.Hostname(), addr))
		}
	}

	// Enforce response body size limit.
	if len(resp.Body) > MaxResponseBytes {
		return NewFetchRejection("TooLarge", fmt.Sprintf("the response body is over %d MB", MaxResponseBytes/bytesPerMB))
	}
	return nil
}

func redirectLocation(resp FetchResponse) (string, bool) {
	switch resp.Status {
	case 301, 302, 303, 307, 308:
	default:
		return "", false
	}
	for _, h := range resp.Headers {
		if strings.EqualFold(h.Name, "location") {
			return h.Value, true
		}
	}
	return "", false
}

func stripContentHeaders(headers []HttpHeader) []HttpHeader {
	out := headers[:0]
	for _, h := range headers {
		if !strings.HasPrefix(h.Name, "content-") {
			out = append(out, h)
		}
	}
	return out
}

// ResponseValue converts a FetchResponse into { status, url, headers, body | body64 }.
// Set-Cookie headers are stripped, duplicate headers are joined with ", ", and valid UTF-8
// bodies are returned as "body" while binary bodies are base64-encoded as "body64".
func ResponseValue(finalURL string, resp FetchResponse) core.HostValue {
	// Normalize and coalesce response headers in O(n) while preserving first-seen order.
	var headerFields []core.ObjectField
	indexByName := make(map[string]int, len(resp.Headers))
	for _, h := range resp.Headers {
		name := strings.ToLower(h.Name)
		if name == "set-cookie" || name == "set-cookie2" {
			continue
		}
		if idx, exists := indexByName[name]; exists {
			headerFields[idx].Value = core.StringValue(headerFields[idx].Value.Str + ", " + h.Value)
		} else {
			indexByName[name] = len(headerFields)
			headerFields = append(headerFields, core.ObjectField{
				Key:   name,
				Value: core.StringValue(h.Value),
			})
		}
	}

	// Represent valid UTF-8 bodies as text and arbitrary binary payloads as base64.
	var bodyField core.ObjectField
	if utf8.Valid(resp.Body) {
		bodyField = core.ObjectField{Key: "body", Value: core.StringValue(string(resp.Body))}
	} else {
		bodyField = core.ObjectField{Key: "body64", Value: core.StringValue(Base64Encode(resp.Body))}
	}

	return core.ObjectValue(
		core.ObjectField{Key: "status", Value: core.NumberValue(float64(resp.Status))},
		core.ObjectField{Key: "url", Value: core.StringValue(finalURL)},
		core.ObjectField{Key: "headers", Value: core.ObjectValue(headerFields...)},
		bodyField,
	)
}

// Base64Encode encodes bytes using standard padded base64.
func Base64Encode(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

// Base64Decode decodes standard base64 leniently: ASCII whitespace and '=' are ignored
// wherever they appear, and leftover bits of an incomplete final group are dropped. It fails
// only on a byte outside the standard alphabet.
func Base64Decode(text string) ([]byte, bool) {
	out := make([]byte, 0, len(text)/4*3)
	var n uint32
	bits := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '=' {
			continue
		}
		v, ok := base64Value(c)
		if !ok {
			return nil, false
		}
		n = n<<6 | v
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(n>>bits))
		}
	}
	return out, true
}

func base64Value(c byte) (uint32, bool) {
	switch {
	case c >= 'A' && c <= 'Z':
		return uint32(c - 'A'), true
	case c >= 'a' && c <= 'z':
		return uint32(c-'a') + 26, true
	case c >= '0' && c <= '9':
		return uint32(c-'0') + 52, true
	case c == '+':
		return 62, true
	case c == '/':
		return 63, true
	default:
		return 0, false
	}
}

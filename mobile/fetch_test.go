package mobile

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

func TestFetchCompletionFirstOutcomeWins(t *testing.T) {
	c := NewFetchCompletion()
	c.Succeed(FetchResponse{Status: 204})
	c.Fail("late")
	c.Succeed(FetchResponse{Status: 500})
	out := <-c.ch
	if out.failed || out.response.Status != 204 {
		t.Fatalf("outcome = %+v", out)
	}
	select {
	case extra := <-c.ch:
		t.Fatalf("second outcome delivered: %+v", extra)
	default:
	}

	c = NewFetchCompletion()
	c.Fail("no route")
	c.Succeed(FetchResponse{Status: 200})
	out = <-c.ch
	if !out.failed || out.errMsg != "no route" {
		t.Fatalf("outcome = %+v", out)
	}

	// Concurrent calls deliver exactly one outcome without blocking.
	c = NewFetchCompletion()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				c.Succeed(FetchResponse{Status: 200})
			} else {
				c.Fail("x")
			}
		}(i)
	}
	wg.Wait()
	<-c.ch
	if len(c.ch) != 0 {
		t.Fatal("more than one outcome delivered")
	}
}

func TestIsPublicAddress(t *testing.T) {
	cases := map[string]bool{
		// IPv4 public.
		"8.8.8.8": true, "1.1.1.1": true, "93.184.216.34": true, "172.15.255.255": true, "172.32.0.1": true,
		"100.63.255.255": true, "100.128.0.1": true, "192.0.1.1": true, "192.169.0.1": true, "169.253.1.1": true,
		"223.255.255.255": true, "198.51.99.1": true, "203.0.114.1": true,
		// IPv4 non-public.
		"127.0.0.1": false, "127.255.255.254": false, "10.0.0.1": false, "10.255.255.255": false,
		"172.16.0.1": false, "172.31.255.255": false, "192.168.1.1": false, "169.254.169.254": false,
		"0.0.0.0": false, "0.1.2.3": false, "100.64.0.1": false, "100.127.255.255": false,
		"192.0.0.1": false, "192.0.0.255": false, "192.0.2.1": false, "198.51.100.7": false, "203.0.113.9": false,
		"224.0.0.1": false, "239.255.255.255": false, "240.0.0.1": false, "255.255.255.255": false,
		// IPv6 public.
		"2606:4700:4700::1111": true, "2001:4860:4860::8888": true, "[2606:4700:4700::1111]": true, "2001:db9::1": true,
		// IPv6 non-public.
		"::1": false, "[::1]": false, "::": false, "ff02::1": false, "ff0e::1": false,
		"fc00::1": false, "fd12:3456::1": false, "fe80::1": false, "febf::1": false,
		"fec0::1": false, "feff::1": false, "2001:db8::1": false, "2001:db8:ffff::1": false,
		// IPv4-mapped and IPv4-compatible.
		"::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false, "::ffff:8.8.8.8": true, "[::ffff:8.8.8.8]": true,
		"::127.0.0.1": false, "::10.1.2.3": false, "::8.8.8.8": false,
		// Not addresses.
		"": false, "example.com": false, "256.1.1.1": false, "1.2.3": false, "::g": false, "8.8.8.8:53": false,
		"2606:4700:4700::1111%en0": false, "fe80::1%en0": false,
	}
	for addr, want := range cases {
		if got := IsPublicAddress(addr); got != want {
			t.Errorf("IsPublicAddress(%q) = %v, want %v", addr, got, want)
		}
	}
}

// TestIsPublicAddressEmbeddedAndReservedV6 checks IPv6 addresses that embed a non-public IPv4 address (NAT64, 6to4,
// ISATAP) or sit in reserved or non-global ranges are not public, while public NAT64 and 6to4 addresses and the
// fake-IP range mobile VPN apps answer DNS with stay reachable.
func TestIsPublicAddressEmbeddedAndReservedV6(t *testing.T) {
	blocked := []string{
		// NAT64 well-known prefix embedding non-public IPv4, and the local-use NAT64 prefix.
		"64:ff9b::127.0.0.1", "64:ff9b::10.0.0.1", "64:ff9b::169.254.169.254", "64:ff9b:1::8.8.8.8", "64:ff9b:0:1::1",
		// 6to4 and ISATAP embedding non-public IPv4.
		"2002:7f00:0001::1", "2002:a9fe:a9fe::1",
		"::5efe:127.0.0.1", "2001:4860::5efe:127.0.0.1", "2001:4860::200:5efe:169.254.169.254",
		// Non-globally-reachable ranges inside 2000::/3.
		"2001::1", "2001:2::1", "2001:10::1", "2001:20::1", "2001:30::1", "2001:db8::1", "3fff::1",
		// Outside global unicast.
		"100::1", "100:0:0:1::1", "5f00::1", "fe00::1", "::10.0.0.1", "::ffff:0:127.0.0.1", "::ffff:0:10.0.0.1",
		"::ffff:0:8.8.8.8", "fc00::1", "fec0::1", "ff02::1",
	}
	for _, addr := range blocked {
		if IsPublicAddress(addr) {
			t.Errorf("IsPublicAddress(%q) = true, want false", addr)
		}
	}
	allowed := []string{
		"2606:4700:4700::1111", "64:ff9b::8.8.8.8", "2002:0101:0101::1", "2002:0808:0808::1",
		"198.18.0.2", "::ffff:198.18.0.1", "64:ff9b::198.18.0.1",
	}
	for _, addr := range allowed {
		if !IsPublicAddress(addr) {
			t.Errorf("IsPublicAddress(%q) = false, want true", addr)
		}
	}
}

func TestIsLocalAndReachableIP(t *testing.T) {
	cases := []struct {
		addr       string
		local      bool
		public     bool
		reachLocal bool
	}{
		{"127.0.0.1", true, false, true},
		{"10.1.2.3", true, false, true},
		{"172.20.0.1", true, false, true},
		{"172.32.0.1", false, true, true},
		{"192.168.0.10", true, false, true},
		{"169.254.1.1", true, false, true},
		{"100.64.0.1", true, false, true},
		{"100.128.0.1", false, true, true},
		{"8.8.8.8", false, true, true},
		{"0.0.0.0", false, false, false},
		{"224.0.0.1", false, false, false},
		{"192.0.2.1", false, false, false},
		{"::1", true, false, true},
		{"fd00::1", true, false, true},
		{"fe80::1", true, false, true},
		{"fec0::1", false, false, false},
		{"::", false, false, false},
		{"ff02::1", false, false, false},
		{"2001:db8::1", false, false, false},
		{"2606:4700::1", false, true, true},
		{"::ffff:192.168.1.1", true, false, true},
		{"::ffff:8.8.8.8", false, true, true},
	}
	for _, c := range cases {
		ip := netip.MustParseAddr(c.addr)
		if got := isLocalIP(ip); got != c.local {
			t.Errorf("isLocalIP(%s) = %v, want %v", c.addr, got, c.local)
		}
		if got := isReachableIP(ip, false); got != c.public {
			t.Errorf("isReachableIP(%s, false) = %v, want %v", c.addr, got, c.public)
		}
		if got := isReachableIP(ip, true); got != c.reachLocal {
			t.Errorf("isReachableIP(%s, true) = %v, want %v", c.addr, got, c.reachLocal)
		}
	}
	var zero netip.Addr
	if isLocalIP(zero) || isPublicIP(zero) || isReachableIP(zero, true) {
		t.Fatal("the zero address is neither local nor public")
	}
}

func TestFetchRejection(t *testing.T) {
	r := NewFetchRejection("Network", "down")
	if r.Kind != "Network" || r.Message != "down" || r.Error() != "Network: down" {
		t.Fatalf("rejection = %+v", r)
	}
	if msg, ok := r.Denial(); ok || msg != "" {
		t.Fatalf("Network Denial = %q, %v", msg, ok)
	}
	d := DeniedRejection("not allowed")
	if d.Kind != "CapabilityDenied" {
		t.Fatalf("denied = %+v", d)
	}
	if msg, ok := d.Denial(); !ok || msg != "CapabilityDenied: not allowed" {
		t.Fatalf("Denial = %q, %v", msg, ok)
	}
	rl := RateLimitedRejection("slow down")
	if rl.Kind != "RateLimited" || rl.Error() != "RateLimited: slow down" {
		t.Fatalf("rate limited = %+v", rl)
	}
	if _, ok := rl.Denial(); ok {
		t.Fatal("RateLimited is not a denial")
	}
	var nilRej *FetchRejection
	if msg, ok := nilRej.Denial(); ok || msg != "" {
		t.Fatal("a nil rejection is not a denial")
	}
	var err error = d
	var asRej *FetchRejection
	if !errors.As(err, &asRej) || asRej != d {
		t.Fatal("FetchRejection is an error")
	}

	// Value gives a located error with its kind, and names the run's error.
	var thrown Thrown
	v := d.Value(&thrown)
	if v.Kind != core.KindError || !v.Located || v.ErrKind != "CapabilityDenied" || v.ErrMsg != "not allowed" {
		t.Fatalf("value = %+v", v)
	}
	if len(v.Object) != 1 || v.Object[0].Key != "kind" || v.Object[0].Value.Str != "CapabilityDenied" {
		t.Fatalf("value fields = %+v", v.Object)
	}
	psErr := &IsoJSError{Kind: ErrorRuntime, RuntimeKind: "ExecutionFailure", ReasonText: "Error: not allowed"}
	thrown.Name(psErr)
	if psErr.RuntimeKind != "CapabilityDenied" {
		t.Fatalf("thrown kind = %q", psErr.RuntimeKind)
	}
}

func obj(fields ...core.HostField) core.HostValue { return core.ObjectValue(fields...) }

func fld(key string, v core.HostValue) core.HostField { return core.HostField{Key: key, Value: v} }

func str(s string) core.HostValue { return core.StringValue(s) }

func TestParseFetchRequestURL(t *testing.T) {
	if _, rej := ParseFetchRequest(nil); rej == nil || rej.Kind != "Network" || !strings.Contains(rej.Message, "invalid request: expected") {
		t.Fatalf("nil request = %+v", rej)
	}

	// A string is the URL; GET without headers or body.
	s := str("https://example.com/a?b=1")
	req, rej := ParseFetchRequest(&s)
	if rej != nil || req.URL.String() != "https://example.com/a?b=1" || req.Method != "GET" || req.Headers != nil || req.Body != nil {
		t.Fatalf("string request = %+v, %+v", req, rej)
	}

	for _, bad := range []core.HostValue{
		obj(),
		obj(fld("url", core.NumberValue(1))),
		core.NumberValue(3),
		core.Null(),
	} {
		v := bad
		if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "Network" || rej.Message != "invalid request: no url" {
			t.Fatalf("request %+v = %+v", bad, rej)
		}
	}
	for _, raw := range []string{"not a url", "://x", "https://exa mple.com/", "%zz"} {
		v := obj(fld("url", str(raw)))
		if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "Network" || !strings.Contains(rej.Message, "invalid URL") {
			t.Fatalf("url %q = %+v", raw, rej)
		}
	}
}

func TestParseFetchRequestMethods(t *testing.T) {
	for _, m := range []string{"get", "Post", "PUT", "patch", "delete", "head"} {
		v := obj(fld("url", str("https://example.com")), fld("method", str(m)))
		req, rej := ParseFetchRequest(&v)
		if rej != nil || req.Method != strings.ToUpper(m) {
			t.Fatalf("method %q = %+v, %+v", m, req, rej)
		}
	}
	for _, m := range []core.HostValue{core.Undefined(), core.Null()} {
		v := obj(fld("url", str("https://example.com")), fld("method", m))
		if req, rej := ParseFetchRequest(&v); rej != nil || req.Method != "GET" {
			t.Fatalf("default method = %+v, %+v", req, rej)
		}
	}
	v := obj(fld("url", str("https://example.com")), fld("method", str("trace")))
	if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "CapabilityDenied" ||
		rej.Message != "method TRACE isn't allowed (GET, POST, PUT, PATCH, DELETE, HEAD)" {
		t.Fatalf("trace = %+v", rej)
	}
	v = obj(fld("url", str("https://example.com")), fld("method", core.NumberValue(1)))
	if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "Network" || rej.Message != "invalid request: method isn't a string" {
		t.Fatalf("numeric method = %+v", rej)
	}
}

func TestParseFetchRequestHeaders(t *testing.T) {
	v := obj(
		fld("url", str("https://example.com")),
		fld("headers", obj(
			fld("Accept", str("text/plain")),
			fld(" X-Trim ", str("t")),
			fld("X-Count", core.NumberValue(3)),
			fld("X-Ratio", core.NumberValue(1.5)),
			fld("X-Flag", core.BoolValue(true)),
			fld("X-Null", core.Null()),
			fld("X-Obj", obj()),
			fld("Cookie", str("a=b")),
			fld("COOKIE2", str("c")),
			fld("Host", str("evil")),
			fld("Content-Length", str("9")),
			fld("Connection", str("close")),
			fld("Keep-Alive", str("1")),
			fld("Transfer-Encoding", str("chunked")),
			fld("TE", str("x")),
			fld("Trailer", str("x")),
			fld("Upgrade", str("x")),
			fld("Proxy-Authorization", str("x")),
			fld("Proxy-Connection", str("x")),
			fld("X-Inject", str("a\r\nX-Evil: 1")),
			fld("X-Bad\nName", str("v")),
			fld("X-LF", str("a\nb")),
			fld("   ", str("blank")),
			fld("Content-Type", str("application/json")),
		)),
	)
	req, rej := ParseFetchRequest(&v)
	if rej != nil {
		t.Fatal(rej)
	}
	want := []HttpHeader{
		{"accept", "text/plain"},
		{"x-trim", "t"},
		{"x-count", "3"},
		{"x-ratio", "1.5"},
		{"x-flag", "true"},
		{"content-type", "application/json"},
	}
	if len(req.Headers) != len(want) {
		t.Fatalf("headers = %+v", req.Headers)
	}
	for i, h := range want {
		if req.Headers[i] != h {
			t.Fatalf("header %d = %+v, want %+v", i, req.Headers[i], h)
		}
	}

	// Headers that aren't an object are ignored.
	v = obj(fld("url", str("https://example.com")), fld("headers", str("Accept: x")))
	if req, rej := ParseFetchRequest(&v); rej != nil || req.Headers != nil {
		t.Fatalf("string headers = %+v, %+v", req, rej)
	}
}

func TestHeaderValueString(t *testing.T) {
	cases := []struct {
		v    core.HostValue
		want string
		ok   bool
	}{
		{str("x"), "x", true},
		{core.NumberValue(42), "42", true},
		{core.NumberValue(-0.25), "-0.25", true},
		{core.NumberValue(1e21), "1000000000000000000000", true},
		{core.NumberValue(posInf()), "inf", true},
		{core.NumberValue(-posInf()), "-inf", true},
		{core.BoolValue(false), "false", true},
		{core.Null(), "", false},
		{core.Undefined(), "", false},
		{core.ArrayValue(nil), "", false},
	}
	for _, c := range cases {
		got, ok := headerValueString(c.v)
		if got != c.want || ok != c.ok {
			t.Errorf("headerValueString(%+v) = %q, %v", c.v, got, ok)
		}
	}
}

func posInf() float64 {
	big := 1e308
	return big * 10
}

func TestParseFetchRequestBody(t *testing.T) {
	v := obj(fld("url", str("https://example.com")), fld("body", str("héllo")))
	if req, rej := ParseFetchRequest(&v); rej != nil || string(req.Body) != "héllo" {
		t.Fatalf("text body = %+v, %+v", req, rej)
	}
	v = obj(fld("url", str("https://example.com")), fld("body64", str("AAEC/w==")))
	if req, rej := ParseFetchRequest(&v); rej != nil || !bytes.Equal(req.Body, []byte{0, 1, 2, 255}) {
		t.Fatalf("base64 body = %+v, %+v", req, rej)
	}
	// body wins over body64; a non-string body falls back to body64.
	v = obj(fld("url", str("https://example.com")), fld("body", str("t")), fld("body64", str("AAEC")))
	if req, _ := ParseFetchRequest(&v); string(req.Body) != "t" {
		t.Fatalf("body precedence = %q", req.Body)
	}
	v = obj(fld("url", str("https://example.com")), fld("body", core.NumberValue(1)), fld("body64", str("AAEC")))
	if req, _ := ParseFetchRequest(&v); !bytes.Equal(req.Body, []byte{0, 1, 2}) {
		t.Fatalf("body64 fallback = %v", req.Body)
	}
	v = obj(fld("url", str("https://example.com")), fld("body", core.NumberValue(1)))
	if req, rej := ParseFetchRequest(&v); rej != nil || req.Body != nil {
		t.Fatalf("non-string body = %+v, %+v", req, rej)
	}
	v = obj(fld("url", str("https://example.com")), fld("body64", str("not*base64")))
	if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "Network" || rej.Message != "invalid request: body64 isn't base64" {
		t.Fatalf("bad base64 = %+v", rej)
	}

	// The request body limit is inclusive.
	v = obj(fld("url", str("https://example.com")), fld("body", str(strings.Repeat("a", MaxRequestBytes))))
	if req, rej := ParseFetchRequest(&v); rej != nil || len(req.Body) != MaxRequestBytes {
		t.Fatalf("body at limit = %v", rej)
	}
	v = obj(fld("url", str("https://example.com")), fld("body", str(strings.Repeat("a", MaxRequestBytes+1))))
	if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "TooLarge" || rej.Message != "the request body is over 256 KB" {
		t.Fatalf("body over limit = %+v", rej)
	}
	v = obj(fld("url", str("https://example.com")), fld("body64", str(Base64Encode(make([]byte, MaxRequestBytes+1)))))
	if _, rej := ParseFetchRequest(&v); rej == nil || rej.Kind != "TooLarge" {
		t.Fatalf("body64 over limit = %+v", rej)
	}
}

func TestHostAllowed(t *testing.T) {
	cases := []struct {
		host    string
		port    uint16
		allowed []string
		want    bool
	}{
		{"example.com", 443, []string{"example.com"}, true},
		{"EXAMPLE.com.", 443, []string{" Example.COM "}, true},
		{"example.com", 443, []string{"example.com."}, true},
		{"api.example.com", 443, []string{"example.com"}, false},
		{"api.example.com", 443, []string{"*.example.com"}, true},
		{"a.b.example.com", 443, []string{"*.example.com"}, true},
		{"example.com", 443, []string{"*.example.com"}, false},
		{"badexample.com", 443, []string{"*.example.com"}, false},
		{".example.com", 443, []string{"*.example.com"}, false},
		{"anything.test", 8443, []string{"*"}, true},
		{"anything.test", 8443, []string{"*:8443"}, true},
		{"anything.test", 443, []string{"*:8443"}, false},
		{"example.com", 8443, []string{"example.com:8443"}, true},
		{"example.com", 443, []string{"example.com:8443"}, false},
		{"api.example.com", 8443, []string{"*.example.com:8443"}, true},
		{"api.example.com", 443, []string{"*.example.com:8443"}, false},
		// A port that isn't a port leaves the entry unrestricted, compared by its name.
		{"example.com", 443, []string{"example.com:notaport"}, true},
		{"example.com", 443, []string{"example.com:99999"}, true},
		{"other.com", 443, []string{"example.com:notaport"}, false},
		{"example.com", 443, []string{"other.com", "example.com"}, true},
		{"example.com", 443, nil, false},
		{"example.com", 443, []string{""}, false},
		{"1.2.3.4", 443, []string{"1.2.3.4"}, true},
		{"1.2.3.4", 8080, []string{"1.2.3.4:8080"}, true},
		{"::1", 443, []string{"[::1]"}, true},
		{"[::1]", 443, []string{"::1"}, true},
		{"::1", 8443, []string{"[::1]:8443"}, true},
		{"::1", 443, []string{"[::1]:8443"}, false},
		{"2001:db8::1", 443, []string{"2001:db8::1"}, true},
	}
	for _, c := range cases {
		if got := HostAllowed(c.host, c.port, c.allowed); got != c.want {
			t.Errorf("HostAllowed(%q, %d, %q) = %v, want %v", c.host, c.port, c.allowed, got, c.want)
		}
	}
}

func TestSplitHostPortPattern(t *testing.T) {
	cases := []struct {
		entry   string
		name    string
		port    uint16
		hasPort bool
	}{
		{"example.com", "example.com", 0, false},
		{"example.com:8080", "example.com", 8080, true},
		{"example.com:x", "example.com", 0, false},
		{"::1", "::1", 0, false},
		{"[::1]:80", "[::1]", 80, true},
		{"[::1]", "[::1]", 0, false},
	}
	for _, c := range cases {
		name, port, hasPort := splitHostPortPattern(c.entry)
		if name != c.name || port != c.port || hasPort != c.hasPort {
			t.Errorf("splitHostPortPattern(%q) = %q, %d, %v", c.entry, name, port, hasPort)
		}
	}
}

// fixedResolver answers names from a table, failing for names it doesn't know.
func fixedResolver(table map[string][]string) (HostResolver, *[]string) {
	var mu sync.Mutex
	asked := []string{}
	return func(host string) ([]netip.Addr, error) {
		mu.Lock()
		asked = append(asked, host)
		mu.Unlock()
		addrs, ok := table[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		out := make([]netip.Addr, 0, len(addrs))
		for _, a := range addrs {
			out = append(out, netip.MustParseAddr(a))
		}
		return out, nil
	}, &asked
}

func TestResolveAndFilterAddresses(t *testing.T) {
	resolve, asked := fixedResolver(map[string][]string{
		"dup.test":      {"8.8.8.8", "1.1.1.1", "8.8.8.8"},
		"empty.test":    {},
		"printer.local": {"192.168.1.5"},
		"dev.localhost": {"127.0.0.1"},
		"localhost":     {"127.0.0.1"},
	})

	// IP literals are taken as they are, unmapped, without resolving.
	got, rej := resolveAndFilterAddresses("::ffff:8.8.8.8", false, resolve)
	if rej != nil || len(got) != 1 || got[0] != netip.MustParseAddr("8.8.8.8") {
		t.Fatalf("mapped literal = %v, %+v", got, rej)
	}
	got, rej = resolveAndFilterAddresses("10.0.0.1", false, resolve)
	if rej != nil || len(got) != 1 || got[0].String() != "10.0.0.1" {
		t.Fatalf("literal = %v, %+v", got, rej)
	}
	if len(*asked) != 0 {
		t.Fatalf("literals were resolved: %v", *asked)
	}

	got, rej = resolveAndFilterAddresses("dup.test", false, resolve)
	if rej != nil || len(got) != 2 || got[0].String() != "8.8.8.8" || got[1].String() != "1.1.1.1" {
		t.Fatalf("dedup = %v, %+v", got, rej)
	}
	if _, rej := resolveAndFilterAddresses("empty.test", false, resolve); rej == nil || rej.Kind != "Network" || rej.Message != "empty.test has no address" {
		t.Fatalf("empty = %+v", rej)
	}
	if _, rej := resolveAndFilterAddresses("missing.test", false, resolve); rej == nil || rej.Kind != "Network" || !strings.HasPrefix(rej.Message, "can't resolve missing.test: ") {
		t.Fatalf("missing = %+v", rej)
	}
	for _, name := range []string{"localhost", "dev.localhost", "printer.local"} {
		if _, rej := resolveAndFilterAddresses(name, false, resolve); rej == nil || rej.Kind != "CapabilityDenied" || rej.Message != name+" is a local name" {
			t.Fatalf("%s = %+v", name, rej)
		}
		if got, rej := resolveAndFilterAddresses(name, true, resolve); rej != nil || len(got) != 1 {
			t.Fatalf("%s in local mode = %v, %+v", name, got, rej)
		}
	}
}

func TestDefaultResolveHost(t *testing.T) {
	// IP literals are answered without a lookup, and come back unmapped.
	got, err := defaultResolveHost("127.0.0.1")
	if err != nil || len(got) != 1 || got[0] != netip.MustParseAddr("127.0.0.1") || !got[0].Is4() {
		t.Fatalf("defaultResolveHost(127.0.0.1) = %v, %v", got, err)
	}
	got, err = defaultResolveHost("::1")
	if err != nil || len(got) != 1 || got[0] != netip.IPv6Loopback() {
		t.Fatalf("defaultResolveHost(::1) = %v, %v", got, err)
	}
	if _, err := defaultResolveHost("bad host name!"); err == nil {
		t.Fatal("an invalid name resolved")
	}
	// Without a resolver, the default is used; a malformed name fails without a lookup.
	if _, rej := resolveAndFilterAddresses("bad host name!", true, nil); rej == nil || rej.Kind != "Network" || !strings.HasPrefix(rej.Message, "can't resolve bad host name!: ") {
		t.Fatalf("default resolver = %+v", rej)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCheckFetchURL(t *testing.T) {
	resolve, _ := fixedResolver(map[string][]string{
		"example.com": {"93.184.216.34", "2606:2800:220:1:248:1893:25c8:1946"},
		"mixed.test":  {"93.184.216.34", "10.0.0.2"},
		"lan.test":    {"192.168.1.20"},
		"doc.test":    {"192.0.2.1"},
	})
	allowed := []string{"example.com", "mixed.test", "lan.test", "doc.test", "93.184.216.34", "10.0.0.1", "[2606:4700::1111]", "8.8.8.8:8443", "user.test"}

	cases := []struct {
		raw   string
		local bool
		kind  string
		msg   string
		addrs int
	}{
		{"https://example.com/x", false, "", "", 2},
		{"https://EXAMPLE.com./x", false, "", "", 2},
		{"https://93.184.216.34/", false, "", "", 1},
		{"https://[2606:4700:0:0::1111]/", false, "", "", 1},
		{"https://8.8.8.8:8443/", false, "", "", 1},
		{"https://8.8.8.8/", false, "CapabilityDenied", "8.8.8.8 isn't among the hosts this widget may reach", 0},
		{"http://example.com/", false, "CapabilityDenied", "only https: URLs, not http:", 0},
		{"ftp://example.com/", true, "CapabilityDenied", "only https: URLs, not ftp:", 0},
		{"https://u:p@example.com/", false, "CapabilityDenied", "URLs with credentials aren't allowed", 0},
		{"https://u@example.com/", false, "CapabilityDenied", "URLs with credentials aren't allowed", 0},
		{"https://:p@example.com/", false, "CapabilityDenied", "URLs with credentials aren't allowed", 0},
		{"https://@example.com/", false, "", "", 2},
		{"https:///path", false, "CapabilityDenied", "the URL has no host", 0},
		{"https://other.com/", false, "CapabilityDenied", "other.com isn't among the hosts this widget may reach", 0},
		{"https://mixed.test/", false, "CapabilityDenied", "mixed.test is at 10.0.0.2, which isn't a public address", 0},
		{"https://mixed.test/", true, "", "", 2},
		{"https://doc.test/", true, "CapabilityDenied", "doc.test is at 192.0.2.1, which isn't a public or local address", 0},
		{"https://10.0.0.1/", false, "CapabilityDenied", "10.0.0.1 is at 10.0.0.1, which isn't a public address", 0},
		{"https://10.0.0.1/", true, "", "", 1},
		{"http://lan.test/", true, "", "", 1},
		{"http://10.0.0.1:8080/", true, "", "", 1},
		{"https://8.8.8.8:9000/", false, "CapabilityDenied", "8.8.8.8 isn't among the hosts this widget may reach", 0},
		{"http://93.184.216.34/", true, "CapabilityDenied", "http: only to the local network, and 93.184.216.34 is at 93.184.216.34", 0},
		{"https://user.test/", false, "Network", "can't resolve user.test: no such host", 0},
	}
	for _, c := range cases {
		addrs, rej := checkFetchURL(mustURL(t, c.raw), allowed, c.local, resolve)
		if c.kind == "" {
			if rej != nil || len(addrs) != c.addrs {
				t.Errorf("checkFetchURL(%q, %v) = %v, %+v", c.raw, c.local, addrs, rej)
			}
			continue
		}
		if rej == nil || rej.Kind != c.kind || rej.Message != c.msg {
			t.Errorf("checkFetchURL(%q, %v) = %+v, want %s: %s", c.raw, c.local, rej, c.kind, c.msg)
		}
	}
}

func TestURLPortOrDefault(t *testing.T) {
	for raw, want := range map[string]uint16{
		"https://a.test/":      443,
		"http://a.test/":       80,
		"https://a.test:8443/": 8443,
		"http://a.test:81/":    81,
	} {
		if got := urlPortOrDefault(mustURL(t, raw)); got != want {
			t.Errorf("urlPortOrDefault(%q) = %d, want %d", raw, got, want)
		}
	}
	// A port out of range falls back to the scheme's default.
	u := &url.URL{Scheme: "https", Host: "a.test:70000"}
	if got := urlPortOrDefault(u); got != 443 {
		t.Fatalf("out-of-range port = %d", got)
	}
}

func TestFetchBudget(t *testing.T) {
	now := time.Unix(1000, 0)
	b := &FetchBudget{now: func() time.Time { return now }}

	// At most MaxInFlight at once.
	for i := 0; i < MaxInFlight; i++ {
		if rej := b.Admit(); rej != nil {
			t.Fatalf("admit %d = %+v", i, rej)
		}
	}
	if rej := b.Admit(); rej == nil || rej.Kind != "RateLimited" || rej.Message != "at most 4 requests in flight" {
		t.Fatalf("over in-flight = %+v", rej)
	}
	for i := 0; i < MaxInFlight; i++ {
		b.Release()
	}
	b.Release() // Releasing more than admitted stays at zero.
	if b.inFlight != 0 {
		t.Fatalf("in flight = %d", b.inFlight)
	}

	// At most MaxPerSecond started within a second.
	for i := MaxInFlight; i < MaxPerSecond; i++ {
		if rej := b.Admit(); rej != nil {
			t.Fatalf("admit %d = %+v", i, rej)
		}
		b.Release()
	}
	if rej := b.Admit(); rej == nil || rej.Kind != "RateLimited" || rej.Message != "at most 10 requests a second" {
		t.Fatalf("over per-second = %+v", rej)
	}

	// Just under a second later the window is still full; at a full second it has room again.
	now = now.Add(time.Second - time.Nanosecond)
	if rej := b.Admit(); rej == nil {
		t.Fatal("admitted before the window passed")
	}
	now = now.Add(time.Nanosecond)
	if rej := b.Admit(); rej != nil {
		t.Fatalf("admit after a second = %+v", rej)
	}
	if len(b.recent) != 1 {
		t.Fatalf("recent = %d", len(b.recent))
	}

	// NewFetchBudget uses the wall clock; a zero budget does too.
	if rej := NewFetchBudget().Admit(); rej != nil {
		t.Fatal(rej)
	}
	var zero FetchBudget
	if rej := zero.Admit(); rej != nil {
		t.Fatal(rej)
	}
	zero.Release()
}

// mockTransport answers each request through respond, recording requests and cancellations.
type mockTransport struct {
	mu       sync.Mutex
	requests []FetchRequest
	canceled []uint64
	respond  func(n int, request FetchRequest, completion *FetchCompletion)
}

func (m *mockTransport) Start(request FetchRequest, completion *FetchCompletion) {
	m.mu.Lock()
	n := len(m.requests)
	m.requests = append(m.requests, request)
	m.mu.Unlock()
	if m.respond != nil {
		m.respond(n, request, completion)
	}
}

func (m *mockTransport) Cancel(id uint64) {
	m.mu.Lock()
	m.canceled = append(m.canceled, id)
	m.mu.Unlock()
}

var (
	testResolve, _ = fixedResolver(map[string][]string{
		"example.com":     {"93.184.216.34"},
		"api.example.com": {"93.184.216.35"},
		"evil.test":       {"8.8.4.4"},
	})
	testAllowed = []string{"example.com", "*.example.com"}
)

func parsed(t *testing.T, method, raw string, headers []HttpHeader, body []byte) *ParsedRequest {
	return &ParsedRequest{URL: mustURL(t, raw), Method: method, Headers: headers, Body: body}
}

func TestPerformFetchSuccess(t *testing.T) {
	remote := "93.184.216.34"
	tr := &mockTransport{respond: func(_ int, r FetchRequest, c *FetchCompletion) {
		c.Succeed(FetchResponse{
			Status:        200,
			Headers:       []HttpHeader{{"Content-Type", "text/plain"}, {"Set-Cookie", "a=b"}},
			Body:          []byte("hello"),
			RemoteAddress: &remote,
		})
	}}
	headers := []HttpHeader{{"accept", "*/*"}}
	v, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "POST", "https://example.com/p", headers, []byte("x")), testResolve)
	if rej != nil {
		t.Fatal(rej)
	}
	if s, _ := v.Get("status"); s.Number != 200 {
		t.Fatalf("status = %+v", s)
	}
	if u, _ := v.Get("url"); u.Str != "https://example.com/p" {
		t.Fatalf("url = %+v", u)
	}
	if b, _ := v.Get("body"); b.Str != "hello" {
		t.Fatalf("body = %+v", b)
	}
	if len(tr.requests) != 1 {
		t.Fatalf("requests = %+v", tr.requests)
	}
	r := tr.requests[0]
	if r.ID == 0 || r.URL != "https://example.com/p" || r.Method != "POST" || string(r.Body) != "x" ||
		len(r.Addresses) != 1 || r.Addresses[0] != "93.184.216.34" || r.MaxResponseBytes != MaxResponseBytes ||
		r.TimeoutMs == 0 || r.TimeoutMs > uint64(FetchTimeout.Milliseconds()) || len(r.Headers) != 1 {
		t.Fatalf("request = %+v", r)
	}
	if len(tr.canceled) != 0 {
		t.Fatalf("canceled = %v", tr.canceled)
	}

	// A nil context works, and the transport may complete asynchronously.
	tr = &mockTransport{respond: func(_ int, _ FetchRequest, c *FetchCompletion) {
		go func() {
			time.Sleep(5 * time.Millisecond)
			c.Succeed(FetchResponse{Status: 404, Body: []byte{0xff, 0xfe}})
		}()
	}}
	//nolint:staticcheck // a nil context is accepted.
	v, rej = PerformFetch(nil, tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve)
	if rej != nil {
		t.Fatal(rej)
	}
	if b, _ := v.Get("body64"); b.Str != "//4=" {
		t.Fatalf("binary body = %+v", v)
	}
}

func TestPerformFetchFailures(t *testing.T) {
	// The transport's failure reaches the program as a Network rejection.
	tr := &mockTransport{respond: func(_ int, _ FetchRequest, c *FetchCompletion) { c.Fail("TLS handshake failed") }}
	if _, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve); rej == nil || rej.Kind != "Network" || rej.Message != "TLS handshake failed" {
		t.Fatalf("fail = %+v", rej)
	}

	// A disallowed URL never reaches the transport.
	tr = &mockTransport{}
	if _, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://evil.test/", nil, nil), testResolve); rej == nil || rej.Kind != "CapabilityDenied" {
		t.Fatalf("disallowed = %+v", rej)
	}
	if len(tr.requests) != 0 {
		t.Fatal("a disallowed request was started")
	}

	// An oversized response is refused; one at the limit is not.
	tr = &mockTransport{respond: func(n int, _ FetchRequest, c *FetchCompletion) {
		c.Succeed(FetchResponse{Status: 200, Body: make([]byte, MaxResponseBytes+n)})
	}}
	if _, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve); rej != nil {
		t.Fatalf("body at limit = %+v", rej)
	}
	if _, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve); rej == nil || rej.Kind != "TooLarge" || rej.Message != "the response body is over 2 MB" {
		t.Fatalf("body over limit = %+v", rej)
	}
}

func TestPerformFetchRemoteAddress(t *testing.T) {
	cases := []struct {
		raw    string
		local  bool
		remote string
		ok     bool
	}{
		{"https://example.com/", false, "93.184.216.34", true},
		{"https://example.com/", false, "[2606:4700::1111]", true},
		{"https://example.com/", false, "10.0.0.1", false},
		{"https://example.com/", false, "::1", false},
		{"https://example.com/", false, "not-an-ip", false},
		{"https://example.com/", false, "", false},
		{"https://example.com/", true, "10.0.0.1", true},
		{"https://example.com/", true, "fe80::1%en0", true},
		{"https://example.com/", true, "[fe80::1%en0]", true},
		{"https://example.com/", true, "224.0.0.1", false},
	}
	for _, c := range cases {
		remote := c.remote
		tr := &mockTransport{respond: func(_ int, _ FetchRequest, comp *FetchCompletion) {
			comp.Succeed(FetchResponse{Status: 200, RemoteAddress: &remote})
		}}
		_, rej := PerformFetch(context.Background(), tr, testAllowed, c.local, parsed(t, "GET", c.raw, nil, nil), testResolve)
		if c.ok != (rej == nil) {
			t.Errorf("remote %q (local %v) = %+v", c.remote, c.local, rej)
		}
		if rej != nil && (rej.Kind != "CapabilityDenied" || rej.Message != "example.com connected to "+c.remote+", which this widget may not reach") {
			t.Errorf("remote %q rejection = %+v", c.remote, rej)
		}
	}

	// Plain http must connect to a local address even in local mode.
	lan, _ := fixedResolver(map[string][]string{"lan.test": {"192.168.1.2"}})
	remote := "8.8.8.8"
	tr := &mockTransport{respond: func(_ int, _ FetchRequest, comp *FetchCompletion) {
		comp.Succeed(FetchResponse{Status: 200, RemoteAddress: &remote})
	}}
	if _, rej := PerformFetch(context.Background(), tr, []string{"lan.test"}, true, parsed(t, "GET", "http://lan.test/", nil, nil), lan); rej == nil || rej.Kind != "CapabilityDenied" {
		t.Fatalf("http to a public remote = %+v", rej)
	}
	remote = "192.168.1.2"
	if _, rej := PerformFetch(context.Background(), tr, []string{"lan.test"}, true, parsed(t, "GET", "http://lan.test/", nil, nil), lan); rej != nil {
		t.Fatalf("http to a local remote = %+v", rej)
	}
}

func redirectTo(status uint16, location string) FetchResponse {
	return FetchResponse{Status: status, Headers: []HttpHeader{{"Location", location}}}
}

func TestPerformFetchRedirects(t *testing.T) {
	type hop struct{ method, url, body string }
	contentHeaders := []HttpHeader{{"content-type", "text/plain"}, {"accept", "*/*"}, {"content-encoding", "gzip"}}
	cases := []struct {
		status     uint16
		method     string
		wantMethod string
		dropBody   bool
	}{
		{301, "POST", "GET", true},
		{302, "POST", "GET", true},
		{301, "PUT", "PUT", false},
		{302, "DELETE", "DELETE", false},
		{303, "POST", "GET", true},
		{303, "PUT", "GET", true},
		{303, "HEAD", "HEAD", true},
		{307, "POST", "POST", false},
		{308, "POST", "POST", false},
		{308, "GET", "GET", false},
	}
	for _, c := range cases {
		tr := &mockTransport{respond: func(n int, r FetchRequest, comp *FetchCompletion) {
			if n == 0 {
				comp.Succeed(redirectTo(c.status, "/next?q=1"))
				return
			}
			comp.Succeed(FetchResponse{Status: 200, Body: []byte("done")})
		}}
		body := []byte("payload")
		req := parsed(t, c.method, "https://example.com/start", append([]HttpHeader(nil), contentHeaders...), body)
		v, rej := PerformFetch(context.Background(), tr, testAllowed, false, req, testResolve)
		if rej != nil {
			t.Fatalf("%d %s: %+v", c.status, c.method, rej)
		}
		if u, _ := v.Get("url"); u.Str != "https://example.com/next?q=1" {
			t.Fatalf("%d %s: final url = %+v", c.status, c.method, u)
		}
		if len(tr.requests) != 2 {
			t.Fatalf("%d %s: requests = %d", c.status, c.method, len(tr.requests))
		}
		second := tr.requests[1]
		if second.Method != c.wantMethod || second.URL != "https://example.com/next?q=1" {
			t.Fatalf("%d %s: second = %+v", c.status, c.method, second)
		}
		if c.dropBody {
			if second.Body != nil || len(second.Headers) != 1 || second.Headers[0].Name != "accept" {
				t.Fatalf("%d %s: body/headers kept: %+v", c.status, c.method, second)
			}
		} else if string(second.Body) != "payload" || len(second.Headers) != 3 {
			t.Fatalf("%d %s: body/headers dropped: %+v", c.status, c.method, second)
		}
		// The caller's request is never altered.
		if len(req.Headers) != 3 || req.Headers[0].Name != "content-type" || req.Method != c.method {
			t.Fatalf("%d %s: request altered: %+v", c.status, c.method, req)
		}
		if tr.requests[0].ID == second.ID {
			t.Fatal("hops share an id")
		}
	}

	// A redirect status without a Location is the response itself.
	tr := &mockTransport{respond: func(_ int, _ FetchRequest, comp *FetchCompletion) {
		comp.Succeed(FetchResponse{Status: 302, Headers: []HttpHeader{{"X", "y"}}})
	}}
	v, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve)
	if rej != nil || len(tr.requests) != 1 {
		t.Fatalf("redirect without location = %+v, %+v", v, rej)
	}
	if s, _ := v.Get("status"); s.Number != 302 {
		t.Fatalf("status = %+v", s)
	}

	// Each hop is checked again: an absolute redirect to an allowed subdomain is followed,
	// and one to a disallowed host is refused before it starts.
	tr = &mockTransport{respond: func(n int, _ FetchRequest, comp *FetchCompletion) {
		switch n {
		case 0:
			comp.Succeed(redirectTo(307, "https://api.example.com/v1"))
		case 1:
			comp.Succeed(FetchResponse{Status: 301, Headers: []HttpHeader{{"location", "https://evil.test/"}}})
		default:
			comp.Succeed(FetchResponse{Status: 200})
		}
	}}
	_, rej = PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve)
	if rej == nil || rej.Kind != "CapabilityDenied" || rej.Message != "evil.test isn't among the hosts this widget may reach" {
		t.Fatalf("disallowed redirect = %+v", rej)
	}
	if len(tr.requests) != 2 || tr.requests[1].URL != "https://api.example.com/v1" || tr.requests[1].Addresses[0] != "93.184.216.35" {
		t.Fatalf("requests = %+v", tr.requests)
	}

	// A redirect to http is refused outside local mode.
	tr = &mockTransport{respond: func(n int, _ FetchRequest, comp *FetchCompletion) {
		comp.Succeed(redirectTo(302, "http://example.com/"))
	}}
	if _, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve); rej == nil || rej.Message != "only https: URLs, not http:" {
		t.Fatalf("downgrade = %+v", rej)
	}

	// A malformed Location is a Network rejection.
	tr = &mockTransport{respond: func(n int, _ FetchRequest, comp *FetchCompletion) {
		comp.Succeed(redirectTo(302, "https://exa mple.com/%zz"))
	}}
	if _, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve); rej == nil || rej.Kind != "Network" || !strings.HasPrefix(rej.Message, "bad redirect to ") {
		t.Fatalf("bad location = %+v", rej)
	}
}

func TestPerformFetchRedirectLimit(t *testing.T) {
	// MaxRedirects redirects are followed; one more is refused.
	limit := func(redirects int) (*mockTransport, *FetchRejection) {
		tr := &mockTransport{respond: func(n int, _ FetchRequest, comp *FetchCompletion) {
			if n < redirects {
				comp.Succeed(redirectTo(302, "/loop"))
				return
			}
			comp.Succeed(FetchResponse{Status: 200})
		}}
		_, rej := PerformFetch(context.Background(), tr, testAllowed, false, parsed(t, "GET", "https://example.com/loop", nil, nil), testResolve)
		return tr, rej
	}
	tr, rej := limit(MaxRedirects)
	if rej != nil || len(tr.requests) != MaxRedirects+1 {
		t.Fatalf("%d redirects = %+v after %d requests", MaxRedirects, rej, len(tr.requests))
	}
	tr, rej = limit(1000)
	if rej == nil || rej.Kind != "Network" || rej.Message != "more than 5 redirects" || len(tr.requests) != MaxRedirects+1 {
		t.Fatalf("redirect loop = %+v after %d requests", rej, len(tr.requests))
	}
}

func TestPerformFetchCancellation(t *testing.T) {
	// A run that stops while a request is out cancels it.
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	tr := &mockTransport{respond: func(_ int, _ FetchRequest, _ *FetchCompletion) { close(started) }}
	done := make(chan *FetchRejection, 1)
	go func() {
		_, rej := PerformFetch(ctx, tr, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve)
		done <- rej
	}()
	<-started
	cancel()
	select {
	case rej := <-done:
		if rej == nil || rej.Kind != "Network" || rej.Message != "the run stopped" {
			t.Fatalf("canceled = %+v", rej)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PerformFetch did not return after cancellation")
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if len(tr.canceled) != 1 || tr.canceled[0] != tr.requests[0].ID {
		t.Fatalf("canceled = %v, requests = %+v", tr.canceled, tr.requests)
	}

	// A context already canceled is noticed before waiting.
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	tr2 := &mockTransport{}
	if _, rej := PerformFetch(ctx, tr2, testAllowed, false, parsed(t, "GET", "https://example.com/", nil, nil), testResolve); rej == nil || rej.Message != "the run stopped" {
		t.Fatalf("pre-canceled = %+v", rej)
	}
	if len(tr2.canceled) != 1 {
		t.Fatalf("pre-canceled cancels = %v", tr2.canceled)
	}
}

func TestExecuteSingleHopDeadline(t *testing.T) {
	// A deadline already passed cancels the request as a timeout.
	tr := &mockTransport{}
	u := mustURL(t, "https://example.com/")
	_, rej := executeSingleHop(context.Background(), tr, u, []netip.Addr{netip.MustParseAddr("93.184.216.34")}, "GET", nil, nil, time.Now().Add(-time.Second))
	if rej == nil || rej.Kind != "Timeout" || rej.Message != "no response within 15 s" {
		t.Fatalf("deadline = %+v", rej)
	}
	if len(tr.requests) != 1 || tr.requests[0].TimeoutMs != 0 || len(tr.canceled) != 1 {
		t.Fatalf("requests = %+v, canceled = %v", tr.requests, tr.canceled)
	}

	// A short deadline with a silent transport times out after polling.
	tr = &mockTransport{}
	start := time.Now()
	_, rej = executeSingleHop(nil, tr, u, nil, "GET", nil, nil, time.Now().Add(150*time.Millisecond))
	if rej == nil || rej.Kind != "Timeout" || time.Since(start) < 150*time.Millisecond {
		t.Fatalf("short deadline = %+v", rej)
	}
}

func TestRedirectLocationAndStripContentHeaders(t *testing.T) {
	for _, status := range []uint16{301, 302, 303, 307, 308} {
		if loc, ok := redirectLocation(FetchResponse{Status: status, Headers: []HttpHeader{{"X", "1"}, {"LOCATION", "/a"}, {"location", "/b"}}}); !ok || loc != "/a" {
			t.Fatalf("%d = %q, %v", status, loc, ok)
		}
	}
	for _, status := range []uint16{200, 300, 304, 305, 306, 309, 404} {
		if _, ok := redirectLocation(FetchResponse{Status: status, Headers: []HttpHeader{{"Location", "/a"}}}); ok {
			t.Fatalf("%d is not a redirect", status)
		}
	}
	got := stripContentHeaders([]HttpHeader{{"content-type", "a"}, {"x", "1"}, {"content-language", "en"}, {"y", "2"}})
	if len(got) != 2 || got[0].Name != "x" || got[1].Name != "y" {
		t.Fatalf("stripped = %+v", got)
	}
	if got := stripContentHeaders(nil); len(got) != 0 {
		t.Fatalf("stripped nil = %+v", got)
	}
}

func TestResponseValue(t *testing.T) {
	v := ResponseValue("https://example.com/r", FetchResponse{
		Status: 201,
		Headers: []HttpHeader{
			{"Content-Type", "application/json"},
			{"Set-Cookie", "a=1"},
			{"set-cookie2", "b=2"},
			{"X-Multi", "one"},
			{"Vary", "Accept"},
			{"x-multi", "two"},
			{"X-MULTI", "three"},
		},
		Body: []byte(`{"ok":true}`),
	})
	if v.Kind != core.KindObject || len(v.Object) != 4 {
		t.Fatalf("value = %+v", v)
	}
	keys := []string{v.Object[0].Key, v.Object[1].Key, v.Object[2].Key, v.Object[3].Key}
	if strings.Join(keys, ",") != "status,url,headers,body" {
		t.Fatalf("keys = %v", keys)
	}
	if v.Object[0].Value.Number != 201 || v.Object[1].Value.Str != "https://example.com/r" || v.Object[3].Value.Str != `{"ok":true}` {
		t.Fatalf("value = %+v", v)
	}
	headers := v.Object[2].Value
	want := [][2]string{{"content-type", "application/json"}, {"x-multi", "one, two, three"}, {"vary", "Accept"}}
	if headers.Kind != core.KindObject || len(headers.Object) != len(want) {
		t.Fatalf("headers = %+v", headers)
	}
	for i, w := range want {
		if headers.Object[i].Key != w[0] || headers.Object[i].Value.Str != w[1] {
			t.Fatalf("header %d = %+v, want %v", i, headers.Object[i], w)
		}
	}

	// Binary bodies are base64; an empty body is text.
	v = ResponseValue("u", FetchResponse{Status: 200, Body: []byte{0x80, 0x00, 0x41}})
	if v.Object[3].Key != "body64" || v.Object[3].Value.Str != "gABB" {
		t.Fatalf("binary = %+v", v.Object[3])
	}
	v = ResponseValue("u", FetchResponse{Status: 204})
	if v.Object[3].Key != "body" || v.Object[3].Value.Str != "" || v.Object[2].Value.Kind != core.KindObject || len(v.Object[2].Value.Object) != 0 {
		t.Fatalf("empty = %+v", v)
	}
}

func TestBase64(t *testing.T) {
	for _, c := range []struct {
		raw []byte
		enc string
	}{
		{nil, ""},
		{[]byte("f"), "Zg=="},
		{[]byte("fo"), "Zm8="},
		{[]byte("foo"), "Zm9v"},
		{[]byte("foob"), "Zm9vYg=="},
		{[]byte{0xfb, 0xff, 0xbf}, "+/+/"},
	} {
		if got := Base64Encode(c.raw); got != c.enc {
			t.Errorf("Base64Encode(%v) = %q, want %q", c.raw, got, c.enc)
		}
		if got, ok := Base64Decode(c.enc); !ok || !bytes.Equal(got, c.raw) {
			t.Errorf("Base64Decode(%q) = %v, %v", c.enc, got, ok)
		}
	}

	// Whitespace and '=' are ignored anywhere; missing padding is fine; leftover bits drop.
	for text, want := range map[string]string{
		"Zm9v\nYmFy":       "foobar",
		" Z m 9 v\r\n\t\f": "foo",
		"Zm9vYg":           "foob",
		"Zm8":              "fo",
		"Zg==Zg==":         "f\x06`",
		"Z":                "",
		"Zm9vY":            "foo",
		"=":                "",
		"":                 "",
	} {
		got, ok := Base64Decode(text)
		if !ok || string(got) != want {
			t.Errorf("Base64Decode(%q) = %q, %v; want %q", text, got, ok, want)
		}
	}
	for _, bad := range []string{"Zm9v!", "Zm-_", "\x00", "Zm9v\v", "é"} {
		if got, ok := Base64Decode(bad); ok || got != nil {
			t.Errorf("Base64Decode(%q) = %v, %v; want failure", bad, got, ok)
		}
	}

	// Every byte value round-trips.
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	if got, ok := Base64Decode(Base64Encode(all)); !ok || !bytes.Equal(got, all) {
		t.Fatal("round trip failed")
	}
}

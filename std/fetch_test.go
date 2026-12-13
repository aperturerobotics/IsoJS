package std

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

// callMethod invokes the named function member of obj and waits for its result.
func callMethod(t *testing.T, obj core.HostValue, name string, args ...core.HostValue) (core.HostValue, error) {
	t.Helper()
	fn, ok := obj.Field(name)
	if !ok || fn.Kind != core.KindFunction {
		t.Fatalf("missing function member %q", name)
	}
	return fn.Call(args, &core.CallContext{})
}

func readAllBody(t *testing.T, body core.HttpBody) []byte {
	// Drain all chunks from body until EOF.
	t.Helper()
	var out []byte
	for {
		chunk, err := body.NextChunk(context.Background())
		if err != nil {
			t.Fatalf("NextChunk failed: %v", err)
		}
		if chunk == nil {
			return out
		}
		out = append(out, chunk...)
	}
}

func TestParsePathAndSealAt(t *testing.T) {
	// Verify JSON path parsing and recursive string sealing under matched paths.
	steps, ok := parsePath("$.a.b[0].*")
	if !ok || len(steps) != 4 || steps[0].key != "a" || steps[2].index != 0 || steps[3].kind != stepAny {
		t.Fatalf("unexpected parsed path: %+v, %v", steps, ok)
	}
	if _, ok := parsePath("$"); !ok {
		t.Fatal("root path '$' should be valid")
	}
	if _, ok := parsePath("a.b"); ok {
		t.Fatal("path without leading '$' should be invalid")
	}
	if _, ok := parsePath("$.a[x]"); ok {
		t.Fatal("non-numeric index should be invalid")
	}

	secrets := NewMemorySecrets()
	var doc any
	raw := "{\"id\":\"we_1\",\"secret\":\"whsec_abc\",\"keys\":[{\"value\":\"k1\",\"n\":1},{\"value\":\"k2\",\"n\":2}],\"fields\":{\"a\":\"x\",\"b\":{\"c\":\"y\"}}}"
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, p := range []string{"$.secret", "$.keys[*].value", "$.fields"} {
		st, _ := parsePath(p)
		doc = sealAt(doc, st, secrets)
	}
	encoded, _ := json.Marshal(doc)
	text := string(encoded)
	for _, plain := range []string{"whsec_abc", "k1", "k2", "\"x\"", "\"y\""} {
		if strings.Contains(text, plain) {
			t.Fatalf("expected %s to be sealed in %s", plain, text)
		}
	}
	obj := doc.(map[string]any)
	if obj["id"] != "we_1" {
		t.Fatalf("id should not be sealed: %v", obj["id"])
	}
	rev, err := secrets.Reveal([]byte(obj["secret"].(string)))
	if err != nil || string(rev.Bytes) != "whsec_abc" {
		t.Fatalf("revealed secret mismatch: %q, %v", rev.Bytes, err)
	}
}

func TestDownloadAndFetchNamespace(t *testing.T) {
	// Spin up a local test server covering GET, POST, streaming, redirects, and JSON sealing.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("hello world"))
		case "/status":
			w.WriteHeader(http.StatusTeapot)
		case "/echo":
			body, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\"method\":\"" + r.Method + "\",\"q\":\"" + r.URL.Query().Get("tok") + "\",\"body\":\"" + string(body) + "\",\"secret\":\"s3cr3t\"}"))
		case "/redir":
			http.Redirect(w, r, "/ok", http.StatusSeeOther)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Test Download success, status error, and size limit.
	body, err := Download(srv.URL+"/ok", nil, nil, "test-agent/1", 1024)
	if err != nil || string(body) != "hello world" {
		t.Fatalf("Download /ok failed: %q, %v", body, err)
	}
	if _, err := Download(srv.URL+"/status", nil, nil, "test-agent/1", 1024); err == nil {
		t.Fatal("expected DownloadErrStatus for 418")
	}
	if _, err := Download(srv.URL+"/ok", nil, nil, "test-agent/1", 4); err == nil {
		t.Fatal("expected DownloadErrTooLarge when limit exceeded")
	}

	// Test FetchNamespace with secret in URL, streamed POST body, and response JSON sealing.
	secrets := NewMemorySecrets()
	scope := UnrestrictedHttp()
	client := NewHTTPClient(nil, scope)
	ns := FetchNamespace(client, "test-agent/1", secrets, scope)

	tokHandle := secrets.Seal([]byte("url-secret"))
	ex, err := callMethod(t, ns, "open", objectOf(
		fieldPair("url", core.StringValue(srv.URL+"/echo?tok="+tokHandle)),
		fieldPair("method", core.StringValue("POST")),
		fieldPair("stream", core.BoolValue(true)),
		fieldPair("seal", core.ArrayValue([]core.HostValue{core.StringValue("$.secret")})),
	))
	if err != nil {
		t.Fatalf("fetch.open failed: %v", err)
	}
	if _, err := callMethod(t, ex, "write", core.StringValue("part1-")); err != nil {
		t.Fatalf("fetch.write 1 failed: %v", err)
	}
	if _, err := callMethod(t, ex, "write", core.StringValue("part2")); err != nil {
		t.Fatalf("fetch.write 2 failed: %v", err)
	}
	if _, err := callMethod(t, ex, "close"); err != nil {
		t.Fatalf("fetch.close failed: %v", err)
	}
	headVal, err := callMethod(t, ex, "head")
	if err != nil || headVal.Kind != core.KindResponse {
		t.Fatalf("fetch.head failed: %+v, %v", headVal, err)
	}
	if strings.Contains(headVal.Response.URL, "url-secret") {
		t.Fatalf("response URL should redact secret: %q", headVal.Response.URL)
	}
	respBody := readAllBody(t, headVal.Response.Body)
	if strings.Contains(string(respBody), "s3cr3t") {
		t.Fatalf("sealed response body should not contain plaintext secret: %s", respBody)
	}
	var parsed map[string]string
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if parsed["q"] != "url-secret" || parsed["body"] != "part1-part2" {
		t.Fatalf("unexpected echoed payload: %+v", parsed)
	}

	// Test redirect following (303 POST -> GET) and restricted scope blocking loopback.
	redirEx, err := callMethod(t, ns, "open", objectOf(
		fieldPair("url", core.StringValue(srv.URL+"/redir")),
		fieldPair("method", core.StringValue("POST")),
		fieldPair("body", core.StringValue("ignored")),
	))
	if err != nil {
		t.Fatalf("fetch.open redir failed: %v", err)
	}
	redirHead, err := callMethod(t, redirEx, "head")
	if err != nil || !redirHead.Response.Redirected || redirHead.Response.Status != 200 {
		t.Fatalf("expected followed redirect 200, got %+v, %v", redirHead, err)
	}
	if got := string(readAllBody(t, redirHead.Response.Body)); got != "hello world" {
		t.Fatalf("unexpected redirected body: %q", got)
	}

	// Restricted scope denying private IPs blocks loopback httptest server.
	restricted := ScopedHttp() // denies private and reserved IPs by default
	restrictedClient := NewHTTPClient(nil, restricted)
	restrictedNS := FetchNamespace(restrictedClient, "test-agent/1", secrets, restricted)
	blockedEx, err := callMethod(t, restrictedNS, "open", objectOf(fieldPair("url", core.StringValue(srv.URL+"/ok"))))
	if err != nil {
		t.Fatalf("fetch.open restricted failed: %v", err)
	}
	if _, err := callMethod(t, blockedEx, "head"); err == nil {
		t.Fatal("expected restricted scope to block loopback address")
	}
}

func TestDownloadErrorMessages(t *testing.T) {
	cases := []struct {
		err  DownloadError
		want string
	}{
		{DownloadError{Kind: DownloadErrTransport, Message: "dial tcp: refused"}, "dial tcp: refused"},
		{DownloadError{Kind: DownloadErrStatus, Status: 404}, "the server answered 404"},
		{DownloadError{Kind: DownloadErrTooLarge, Limit: 1024}, "the body is larger than 1024 bytes"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Fatalf("kind %d: %q, want %q", tc.err.Kind, got, tc.want)
		}
	}
}

func TestDownloadLimitsAndTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Echo the custom header and User-Agent so the request shape can be checked.
		_, _ = w.Write([]byte(r.Header.Get("X-Test") + "|" + r.UserAgent()))
	}))
	defer srv.Close()

	body, err := Download(srv.URL, [][2]string{{"X-Test", "yes"}}, nil, "agent/2", 64)
	if err != nil || string(body) != "yes|agent/2" {
		t.Fatalf("Download = %q, %v", body, err)
	}

	// A limit equal to the body length succeeds; one less is DownloadErrTooLarge.
	if _, err := Download(srv.URL, [][2]string{{"X-Test", "yes"}}, nil, "agent/2", uint64(len(body))); err != nil {
		t.Fatalf("exact limit: %v", err)
	}
	_, err = Download(srv.URL, [][2]string{{"X-Test", "yes"}}, nil, "agent/2", uint64(len(body)-1))
	var derr *DownloadError
	if !errors.As(err, &derr) || derr.Kind != DownloadErrTooLarge || derr.Limit != uint64(len(body)-1) {
		t.Fatalf("expected DownloadErrTooLarge, got %v", err)
	}

	// A closed server and an unparsable URL are transport errors.
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	for _, u := range []string{closedURL, "http://[::1"} {
		_, err := Download(u, nil, nil, "", 64)
		if !errors.As(err, &derr) || derr.Kind != DownloadErrTransport || derr.Message == "" {
			t.Fatalf("Download(%q): expected DownloadErrTransport, got %v", u, err)
		}
	}
}

func TestDownloadRedirectStripsAuthCrossOrigin(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("auth=" + r.Header.Get("Authorization")))
	}))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/landing", http.StatusFound)
	}))
	defer origin.Close()

	body, err := Download(origin.URL, [][2]string{{"Authorization", "Bearer t"}}, nil, "", 1024)
	if err != nil || string(body) != "auth=" {
		t.Fatalf("cross-origin Download = %q, %v", body, err)
	}
}

// fetchServer serves the endpoints used by the FetchNamespace tests.
type fetchServer struct {
	*httptest.Server
	release      chan struct{}
	infiniteDone chan struct{}
}

func newFetchServer(t *testing.T) *fetchServer {
	t.Helper()
	fs := &fetchServer{release: make(chan struct{}), infiniteDone: make(chan struct{})}
	mux := http.NewServeMux()

	// /echo reflects the request so tests can check what reached the server.
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"method": r.Method,
			"body":   string(body),
			"auth":   r.Header.Get("Authorization"),
			"host":   r.Host,
			"agent":  r.UserAgent(),
		})
	})
	mux.HandleFunc("/r307", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/echo", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"token\":\"tok-plain\",\"nested\":{\"pw\":\"pw-plain\"},\"id\":7}"))
	})

	// /stream sends one chunk, then waits for the test before sending the next.
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("first"))
		w.(http.Flusher).Flush()
		select {
		case <-fs.release:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write([]byte("second"))
	})

	// /infinite writes until the client goes away, then signals infiniteDone.
	mux.HandleFunc("/infinite", func(w http.ResponseWriter, r *http.Request) {
		defer close(fs.infiniteDone)
		chunk := make([]byte, 32*1024)
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			if r.Context().Err() != nil {
				return
			}
		}
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
		case <-r.Context().Done():
		}
	})

	fs.Server = httptest.NewServer(mux)
	t.Cleanup(fs.Close)
	return fs
}

// openFetch opens an exchange and awaits its head.
func openFetch(t *testing.T, ns core.HostValue, fields ...core.ObjectField) (*core.StreamingResponse, error) {
	t.Helper()
	ex, err := callMethod(t, ns, "open", objectOf(fields...))
	if err != nil {
		return nil, err
	}
	head, err := callMethod(t, ex, "head")
	if err != nil {
		return nil, err
	}
	if head.Kind != core.KindResponse {
		t.Fatalf("head returned %+v", head)
	}
	return head.Response, nil
}

func echoOf(t *testing.T, resp *core.StreamingResponse) map[string]string {
	t.Helper()
	var out map[string]string
	if err := json.Unmarshal(readAllBody(t, resp.Body), &out); err != nil {
		t.Fatalf("echo body is not JSON: %v", err)
	}
	return out
}

func headersOf(pairs ...[2]string) core.ObjectField {
	items := make([]core.HostValue, len(pairs))
	for i, p := range pairs {
		items[i] = core.ArrayValue([]core.HostValue{str(p[0]), str(p[1])})
	}
	return fieldPair("headers", core.ArrayValue(items))
}

func newTestFetch(scope HttpScope) (core.HostValue, *MemorySecrets) {
	secrets := NewMemorySecrets()
	return FetchNamespace(NewHTTPClient(nil, scope), "test-agent/1", secrets, scope), secrets
}

func TestFetchStreamingChunks(t *testing.T) {
	srv := newFetchServer(t)
	ns, _ := newTestFetch(UnrestrictedHttp())
	resp, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/stream")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case <-srv.release:
		default:
			close(srv.release)
		}
	}()

	// The first chunk arrives while the server is still holding the second.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first, err := resp.Body.NextChunk(ctx)
	if err != nil || string(first) != "first" {
		t.Fatalf("first chunk = %q, %v", first, err)
	}
	close(srv.release)
	if rest := readAllBody(t, resp.Body); string(rest) != "second" {
		t.Fatalf("remaining body = %q", rest)
	}
	if resp.Status != 200 || resp.StatusText != "OK" || resp.Redirected {
		t.Fatalf("unexpected response %+v", resp)
	}
}

func TestFetchBodyCancel(t *testing.T) {
	srv := newFetchServer(t)
	ns, _ := newTestFetch(UnrestrictedHttp())
	resp, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/infinite")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if chunk, err := resp.Body.NextChunk(ctx); err != nil || len(chunk) == 0 {
		t.Fatalf("first chunk = %d bytes, %v", len(chunk), err)
	}

	// Cancelling stops the reader, which drops the connection and ends the handler.
	resp.Body.Cancel(core.Undefined())
	resp.Body.Cancel(core.Undefined()) // idempotent
	select {
	case <-srv.infiniteDone:
	case <-time.After(10 * time.Second):
		t.Fatal("server kept writing after the body was cancelled")
	}

}

func TestFetchSealModes(t *testing.T) {
	srv := newFetchServer(t)
	ns, secrets := newTestFetch(UnrestrictedHttp())

	// Without sealing (or with a non-array seal such as "raw") the body passes through untouched.
	for _, extra := range [][]core.ObjectField{nil, {fieldPair("seal", str("raw"))}} {
		resp, err := openFetch(t, ns, append([]core.ObjectField{fieldPair("url", str(srv.URL+"/json"))}, extra...)...)
		if err != nil {
			t.Fatal(err)
		}
		body := string(readAllBody(t, resp.Body))
		if !strings.Contains(body, "tok-plain") || !strings.Contains(body, "pw-plain") {
			t.Fatalf("raw body was altered: %s", body)
		}
	}

	// Sealing "$" seals every string, keeps numbers, and drops Content-Length.
	resp, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/json")), fieldPair("seal", core.ArrayValue([]core.HostValue{str("$")})))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range resp.Headers {
		if h.Name == "content-length" {
			t.Fatal("sealed responses must not carry the original content-length")
		}
	}
	var doc struct {
		Token  string            `json:"token"`
		Nested map[string]string `json:"nested"`
		ID     int               `json:"id"`
	}
	if err := json.Unmarshal(readAllBody(t, resp.Body), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ID != 7 || strings.Contains(doc.Token, "plain") || strings.Contains(doc.Nested["pw"], "plain") {
		t.Fatalf("unexpected sealed document %+v", doc)
	}
	rev, err := secrets.Reveal([]byte(doc.Nested["pw"]))
	if err != nil || string(rev.Bytes) != "pw-plain" {
		t.Fatalf("nested seal reveals %q, %v", rev.Bytes, err)
	}

	// A non-JSON body cannot be sealed: the body stream reports the error.
	resp, err = openFetch(t, ns, fieldPair("url", str(srv.URL+"/stream")), fieldPair("seal", core.ArrayValue([]core.HostValue{str("$.x")})))
	close(srv.release)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resp.Body.NextChunk(context.Background()); err == nil {
		t.Fatal("sealing a non-JSON body should fail")
	}
}

func TestFetchRedirects(t *testing.T) {
	srv := newFetchServer(t)
	ns, _ := newTestFetch(UnrestrictedHttp())

	// 307 keeps the method, body, and same-origin Authorization.
	resp, err := openFetch(t, ns,
		fieldPair("url", str(srv.URL+"/r307")),
		fieldPair("method", str("PUT")),
		fieldPair("body", str("payload")),
		headersOf([2]string{"Authorization", "Bearer same"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	echo := echoOf(t, resp)
	if echo["method"] != "PUT" || echo["body"] != "payload" || echo["auth"] != "Bearer same" || echo["agent"] != "test-agent/1" {
		t.Fatalf("307 echo = %+v", echo)
	}
	if !resp.Redirected || !strings.HasSuffix(resp.URL, "/echo") {
		t.Fatalf("redirected=%v url=%q", resp.Redirected, resp.URL)
	}

	// A streamed body cannot be replayed across a 307.
	ex, err := callMethod(t, ns, "open", objectOf(fieldPair("url", str(srv.URL+"/r307")), fieldPair("method", str("POST")), fieldPair("stream", core.BoolValue(true))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := callMethod(t, ex, "write", str("data")); err != nil {
		t.Fatal(err)
	}
	if _, err := callMethod(t, ex, "close"); err != nil {
		t.Fatal(err)
	}
	_, err = callMethod(t, ex, "head")
	expectThrown(t, err, "TypeError", "streamed")

	// A cross-origin redirect drops Authorization and a custom Host header.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/echo", http.StatusTemporaryRedirect)
	}))
	defer other.Close()
	resp, err = openFetch(t, ns,
		fieldPair("url", str(other.URL+"/start")),
		headersOf([2]string{"Authorization", "Bearer secret"}, [2]string{"Cookie", "c=1"}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if echo := echoOf(t, resp); echo["auth"] != "" || echo["host"] != strings.TrimPrefix(srv.URL, "http://") {
		t.Fatalf("cross-origin echo = %+v", echo)
	}

	// A redirect loop gives up after maxRedirects hops.
	_, err = openFetch(t, ns, fieldPair("url", str(srv.URL+"/loop")))
	expectThrown(t, err, "TypeError", "too many redirects")

	// redirect: "manual" returns the 3xx; redirect: "error" fails.
	resp, err = openFetch(t, ns, fieldPair("url", str(srv.URL+"/loop")), fieldPair("redirect", str("manual")))
	if err != nil || resp.Status != http.StatusFound || resp.Redirected {
		t.Fatalf("manual redirect = %+v, %v", resp, err)
	}
	_ = readAllBody(t, resp.Body)
	_, err = openFetch(t, ns, fieldPair("url", str(srv.URL+"/loop")), fieldPair("redirect", str("error")))
	expectThrown(t, err, "TypeError", "redirected")
}

func TestFetchHostHeaderAndScope(t *testing.T) {
	srv := newFetchServer(t)

	// An explicit Host header reaches the server as the request host.
	ns, _ := newTestFetch(UnrestrictedHttp())
	resp, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/echo")), headersOf([2]string{"Host", "custom.example"}))
	if err != nil {
		t.Fatal(err)
	}
	if echo := echoOf(t, resp); echo["host"] != "custom.example" {
		t.Fatalf("host = %q", echo["host"])
	}

	// A scope allowing loopback reaches the server; the Host header is vetted too, ignoring its port.
	allowed := ScopedHttp().AllowHosts("127.0.0.1").DenyPrivateIPs(false)
	scopedNS, _ := newTestFetch(allowed)
	resp, err = openFetch(t, scopedNS, fieldPair("url", str(srv.URL+"/echo")), headersOf([2]string{"Host", "127.0.0.1:9"}))
	if err != nil {
		t.Fatalf("allowed scoped fetch: %v", err)
	}
	_ = readAllBody(t, resp.Body)
	_, err = openFetch(t, scopedNS, fieldPair("url", str(srv.URL+"/echo")), headersOf([2]string{"Host", "evil.example"}))
	expectThrown(t, err, "TypeError", "fetch failed")

	// A scope that does not list the host denies the request before connecting.
	denied, _ := newTestFetch(ScopedHttp().AllowHosts("example.com").DenyPrivateIPs(false))
	_, err = openFetch(t, denied, fieldPair("url", str(srv.URL+"/echo")))
	expectThrown(t, err, "TypeError", "fetch failed")
}

func TestHeaderHost(t *testing.T) {
	cases := map[string]string{
		"example.com":        "example.com",
		"example.com:8080":   "example.com",
		"  spaced.example  ": "spaced.example",
		"[::1]:443":          "[::1]",
		"[2001:db8::1]":      "[2001:db8::1]",
		"":                   "",
	}
	for in, want := range cases {
		if got := headerHost(in); got != want {
			t.Fatalf("headerHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFetchOptionErrors(t *testing.T) {
	srv := newFetchServer(t)
	ns, secrets := newTestFetch(UnrestrictedHttp())

	// Synchronous validation errors from open.
	bad := []struct {
		name     string
		fields   []core.ObjectField
		contains string
	}{
		{"missing url", nil, "needs a URL"},
		{"non-string url", []core.ObjectField{fieldPair("url", core.NumberValue(1))}, "needs a URL"},
		{"ftp url", []core.ObjectField{fieldPair("url", str("ftp://example.com/x"))}, "not ftp"},
		{"relative url", []core.ObjectField{fieldPair("url", str("/just/a/path"))}, "http: and https:"},
		{"bad seal path", []core.ObjectField{fieldPair("url", str(srv.URL)), fieldPair("seal", core.ArrayValue([]core.HostValue{str("token")}))}, "is not a path"},
		{"bad seal index", []core.ObjectField{fieldPair("url", str(srv.URL)), fieldPair("seal", core.ArrayValue([]core.HostValue{str("$.a[x]")}))}, "is not a path"},
		{"non-string seal", []core.ObjectField{fieldPair("url", str(srv.URL)), fieldPair("seal", core.ArrayValue([]core.HostValue{core.NumberValue(1)}))}, "is not a path"},
		{"short header", []core.ObjectField{fieldPair("url", str(srv.URL)), fieldPair("headers", core.ArrayValue([]core.HostValue{core.ArrayValue([]core.HostValue{str("X")})}))}, "a header is a name and a value"},
		{"unknown url secret", []core.ObjectField{fieldPair("url", str(srv.URL+"/?q="+strings.Replace(secrets.Seal([]byte("s")), "_0__", "_9__", 1)))}, "no value"},
	}
	for _, tc := range bad {
		_, err := callMethod(t, ns, "open", objectOf(tc.fields...))
		expectThrown(t, err, "TypeError", tc.contains)
	}

	// A secret in a rejected URL scheme never appears in the error.
	handle := secrets.Seal([]byte("ftp"))
	_, err := callMethod(t, ns, "open", objectOf(fieldPair("url", str(handle+"://host/"))))
	if _, msg := thrownKind(t, err); strings.Contains(msg, "ftp") {
		t.Fatalf("scheme secret leaked: %q", msg)
	}

	// Errors that surface when the head is awaited.
	_, err = openFetch(t, ns, fieldPair("url", str(srv.URL+"/echo")), fieldPair("method", str("BAD METHOD")))
	expectThrown(t, err, "TypeError", "fetch failed")
	_, err = openFetch(t, ns, fieldPair("url", str("http://[::1")))
	expectThrown(t, err, "TypeError", "fetch failed")
	_, err = openFetch(t, ns, fieldPair("url", str(srv.URL+"/slow")), fieldPair("timeoutMs", core.NumberValue(50)))
	expectThrown(t, err, "TimeoutError", "")
	// Huge and infinite timeouts saturate instead of wrapping into an instant timeout.
	for _, ms := range []float64{1e300, math.Inf(1)} {
		resp, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/echo")), fieldPair("timeoutMs", core.NumberValue(ms)))
		if err != nil {
			t.Fatalf("timeoutMs=%v: %v", ms, err)
		}
		_ = readAllBody(t, resp.Body)
	}

	// head can only be taken once, and abort turns a pending head into an AbortError.
	ex, err := callMethod(t, ns, "open", objectOf(fieldPair("url", str(srv.URL+"/slow"))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := callMethod(t, ex, "abort"); err != nil {
		t.Fatal(err)
	}
	_, err = callMethod(t, ex, "head")
	expectThrown(t, err, "AbortError", "")
	_, err = callMethod(t, ex, "head")
	expectThrown(t, err, "TypeError", "already been taken")
}

func TestFetchHelpersEdgeCases(t *testing.T) {
	// proxyFromEnv selects the first configured proxy variable and parses valid URLs.
	if fn := proxyFromEnv(map[string]string{}); fn != nil {
		t.Fatal("expected nil proxy func for empty env")
	}
	if fn := proxyFromEnv(map[string]string{"https_proxy": "http://127.0.0.1:8080"}); fn == nil {
		t.Fatal("expected proxy func for https_proxy")
	} else if u, err := fn(&http.Request{}); err != nil || u.Host != "127.0.0.1:8080" {
		t.Fatalf("unexpected proxy URL: %v, %v", u, err)
	}
	if fn := proxyFromEnv(map[string]string{"HTTP_PROXY": "://bad"}); fn != nil {
		t.Fatal("expected nil proxy func for invalid proxy URL")
	}

	// isBodiless identifies HEAD and bodiless HTTP status codes.
	if !isBodiless("HEAD", 200) || !isBodiless("GET", 101) || !isBodiless("GET", 204) || !isBodiless("GET", 304) {
		t.Fatal("expected HEAD, 101, 204, 304 to be bodiless")
	}
	if isBodiless("GET", 200) || isBodiless("POST", 201) {
		t.Fatal("expected GET 200 and POST 201 to allow bodies")
	}

	// sameOriginURL compares scheme and host (including port).
	u1, _ := url.Parse("https://example.com:443/a")
	u2, _ := url.Parse("https://example.com:443/b")
	u3, _ := url.Parse("http://example.com/a")
	u4, _ := url.Parse("https://other.example.com/a")
	if !sameOriginURL(u1, u2) || sameOriginURL(u1, u3) || sameOriginURL(u1, u4) || sameOriginURL(nil, u1) {
		t.Fatal("unexpected sameOriginURL results")
	}

	// redirectTarget resolves relative targets and rejects malformed or non-HTTP URLs.
	if got, err := redirectTarget("https://example.com/a/b", "../c"); err != nil || got != "https://example.com/c" {
		t.Fatalf("unexpected relative redirectTarget: %q, %v", got, err)
	}
	if _, err := redirectTarget("https://example.com/a", "ftp://example.com/file"); err == nil {
		t.Fatal("expected non-http redirectTarget to fail")
	}
	if _, err := redirectTarget("https://example.com/a", "http://[::1"); err == nil {
		t.Fatal("expected malformed redirectTarget to fail")
	}

	// newScopedDialer enforces private-IP and host restrictions before dialing.
	dialer := newScopedDialer(UnrestrictedHttp().DenyPrivateIPs(true))
	if _, err := dialer(context.Background(), "tcp", "127.0.0.1:80"); err == nil {
		t.Fatal("expected scoped dialer to deny loopback IP")
	}
	if _, err := dialer(context.Background(), "tcp", "missing-port"); err == nil {
		t.Fatal("expected scoped dialer to fail on invalid host:port")
	}

	// sealAt handles wildcard array traversal and leaves non-string leaves untouched.
	secrets := NewMemorySecrets()
	steps, ok := parsePath("$.items[*].token")
	if !ok {
		t.Fatal("expected $.items[*].token to parse")
	}
	doc := map[string]any{
		"items": []any{
			map[string]any{"token": "secret-a"},
			map[string]any{"token": 42.0},
			"not-an-object",
		},
	}

	sealed := sealAt(doc, steps, secrets).(map[string]any)
	items := sealed["items"].([]any)
	first := items[0].(map[string]any)["token"].(string)
	if first == "secret-a" || !strings.HasPrefix(first, "__secret_") {
		t.Fatalf("expected first token to be sealed, got %q", first)
	}
	if items[1].(map[string]any)["token"] != 42.0 {
		t.Fatalf("expected non-string token to stay untouched, got %v", items[1])
	}

	// Scoped dialer rejects private IP literals when private IPs are denied.
	privDialer := newScopedDialer(UnrestrictedHttp().DenyPrivateIPs(true))
	if _, err := privDialer(context.Background(), "tcp", "127.0.0.1:80"); err == nil {
		t.Fatal("expected scoped dialer to deny loopback IP")
	}

	// Download handles MaxUint64 limits without int64 overflow.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	body, err := Download(srv.URL, nil, nil, "test-agent", math.MaxUint64)
	if err != nil || string(body) != "ok" {
		t.Fatalf("Download with MaxUint64 limit = (%q, %v), want (\"ok\", nil)", string(body), err)
	}
}

// TestFetchSealPathCaps checks a seal option naming too many paths, or a path too deep, fails closed with a TypeError
// before any request is sent, while the caps themselves are accepted.
func TestFetchSealPathCaps(t *testing.T) {
	srv := newFetchServer(t)
	ns, _ := newTestFetch(UnrestrictedHttp())
	sealOf := func(paths ...string) core.ObjectField {
		vals := make([]core.HostValue, len(paths))
		for i, p := range paths {
			vals[i] = str(p)
		}
		return fieldPair("seal", core.ArrayValue(vals))
	}
	repeat := func(n int, p string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = p
		}
		return out
	}
	deep := func(steps int) string { return "$.a" + strings.Repeat("[0]", steps-1) }

	// Paths and steps at the caps are accepted.
	for _, seal := range []core.ObjectField{sealOf(repeat(maxSealPaths, "$.token")...), sealOf(deep(maxSealPathSteps))} {
		resp, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/json")), seal)
		if err != nil {
			t.Fatalf("seal at the cap rejected: %v", err)
		}
		readAllBody(t, resp.Body)
	}

	// One past either cap is a TypeError naming the cap.
	for want, seal := range map[string]core.ObjectField{
		"at most 64 JSON paths": sealOf(repeat(maxSealPaths+1, "$.token")...),
		"at most 128 steps":     sealOf("$.token", deep(maxSealPathSteps+1)),
	} {
		_, err := openFetch(t, ns, fieldPair("url", str(srv.URL+"/json")), seal)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want %q", err, want)
		}
	}
}

// TestFetchAbortWakesPendingBodyRead checks abort() after the head arrives wakes a read already waiting on the body
// with one AbortError and then ends the body, and that cancelling the body wakes a waiting read with a clean end.
func TestFetchAbortWakesPendingBodyRead(t *testing.T) {
	srv := newFetchServer(t)
	t.Cleanup(func() { close(srv.release) })
	ns, _ := newTestFetch(UnrestrictedHttp())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// openStream opens /stream, takes its head, reads the first chunk, and starts a read that waits for the second.
	type read struct {
		chunk []byte
		err   error
	}
	openStream := func() (core.HostValue, *core.StreamingResponse, chan read) {
		ex, err := callMethod(t, ns, "open", objectOf(fieldPair("url", str(srv.URL+"/stream"))))
		if err != nil {
			t.Fatal(err)
		}
		head, err := callMethod(t, ex, "head")
		if err != nil || head.Kind != core.KindResponse {
			t.Fatalf("head = %+v, %v", head, err)
		}
		resp := head.Response
		if chunk, err := resp.Body.NextChunk(ctx); err != nil || string(chunk) != "first" {
			t.Fatalf("first chunk = %q, %v", chunk, err)
		}
		pending := make(chan read, 1)
		go func() {
			chunk, err := resp.Body.NextChunk(ctx)
			pending <- read{chunk, err}
		}()
		return ex, resp, pending
	}
	await := func(pending chan read) read {
		t.Helper()
		select {
		case r := <-pending:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("the pending body read never woke")
			return read{}
		}
	}

	// Abort wakes the waiting read with an AbortError, and the body is over after it.
	ex, resp, pending := openStream()
	if _, err := callMethod(t, ex, "abort"); err != nil {
		t.Fatal(err)
	}
	if r := await(pending); r.err == nil || !strings.Contains(r.err.Error(), "aborted") {
		t.Fatalf("read after abort = %q, %v; want AbortError", r.chunk, r.err)
	}
	if chunk, err := resp.Body.NextChunk(ctx); chunk != nil || err != nil {
		t.Fatalf("read after the AbortError = %q, %v; want the end", chunk, err)
	}

	// Cancelling the body wakes the waiting read with a clean end.
	_, resp, pending = openStream()
	resp.Body.Cancel(core.Undefined())
	if r := await(pending); r.chunk != nil || r.err != nil {
		t.Fatalf("read after cancel = %q, %v; want the end", r.chunk, r.err)
	}
}

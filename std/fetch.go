package std

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aperturerobotics/isojs/core"
)

const (
	connectTimeout  = 30 * time.Second
	responseTimeout = 10 * time.Minute
	maxRedirects    = 20
	bodyChunkSize   = 64 * 1024
	bodyQueueDepth  = 8
	maxSealedBody   = 64 * 1024 * 1024
)

var proxyEnvVars = []string{
	"HTTPS_PROXY",
	"https_proxy",
	"ALL_PROXY",
	"all_proxy",
	"HTTP_PROXY",
	"http_proxy",
}

// DownloadErrorKind classifies failures returned by Download.
type DownloadErrorKind uint8

const (
	// DownloadErrTransport is a failure to connect, send or read.
	DownloadErrTransport DownloadErrorKind = iota
	// DownloadErrStatus is an answer with a status outside 200 to 299.
	DownloadErrStatus
	// DownloadErrTooLarge is a body over the size limit.
	DownloadErrTooLarge
)

// DownloadError describes why Download failed.
type DownloadError struct {
	// Kind is the class of the failure.
	Kind DownloadErrorKind
	// Message describes a transport failure.
	Message string
	// Status is the HTTP status of a DownloadErrStatus failure.
	Status uint16
	// Limit is the size limit that a DownloadErrTooLarge body passed.
	Limit uint64
}

// Error describes the failure.
func (e *DownloadError) Error() string {
	switch e.Kind {
	case DownloadErrStatus:
		return fmt.Sprintf("the server answered %d", e.Status)
	case DownloadErrTooLarge:
		return fmt.Sprintf("the body is larger than %d bytes", e.Limit)
	default:
		return e.Message
	}
}

func proxyFromEnv(env map[string]string) func(*http.Request) (*url.URL, error) {
	// Look up the first non-empty proxy variable in standard precedence order.
	for _, key := range proxyEnvVars {
		raw := strings.TrimSpace(env[key])
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err == nil && parsed.Scheme != "" && parsed.Host != "" {
			return http.ProxyURL(parsed)
		}
	}
	return nil
}

func newScopedDialer(scope HttpScope) func(ctx context.Context, network, addr string) (net.Conn, error) {
	baseDialer := &net.Dialer{Timeout: connectTimeout}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		// Validate host and every resolved IP address against scope before opening a socket.
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid address %q: %w", addr, err)
		}
		if err := scope.CheckHost(host); err != nil {
			return nil, err
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			if err := scope.CheckIP(ip.Unmap()); err != nil {
				return nil, err
			}
			return baseDialer.DialContext(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("host %q resolved to no addresses", host)
		}
		for _, ipAddr := range ips {
			ip, ok := netip.AddrFromSlice(ipAddr.IP)
			if !ok {
				return nil, fmt.Errorf("host %q resolved to an invalid address", host)
			}
			if err := scope.CheckIP(ip.Unmap()); err != nil {
				return nil, err
			}
		}

		// Dial the first vetted IP so DNS rebinding cannot occur between lookup and connect.
		target := net.JoinHostPort(ips[0].IP.String(), port)
		return baseDialer.DialContext(ctx, network, target)
	}
}

// NewHTTPClient creates an HTTP client configured with timeouts, proxy policy, and HttpScope vetting.
// Redirect following is disabled so fetch can vet every redirect hop explicitly.
func NewHTTPClient(env map[string]string, scope HttpScope) *http.Client {
	transport := &http.Transport{
		ResponseHeaderTimeout: responseTimeout,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   connectTimeout,
	}
	if scope.IsRestricted() {
		// Restricted clients never use an ambient proxy and vet every host and IP.
		transport.Proxy = nil
		transport.DialContext = newScopedDialer(scope)
	} else {
		transport.Proxy = proxyFromEnv(env)
		transport.DialContext = (&net.Dialer{Timeout: connectTimeout}).DialContext
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Download fetches a URL for the host embedder, following redirects while stripping
// authentication headers across origins and enforcing the byte limit.
func Download(
	rawURL string,
	headers [][2]string,
	env map[string]string,
	userAgent string,
	limit uint64,
) ([]byte, error) {
	// Build a client that follows redirects while stripping cross-origin auth headers.
	transport := &http.Transport{
		Proxy:                 proxyFromEnv(env),
		DialContext:           (&net.Dialer{Timeout: connectTimeout}).DialContext,
		ResponseHeaderTimeout: responseTimeout,
		TLSHandshakeTimeout:   connectTimeout,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			prev := via[len(via)-1]
			if !sameOriginURL(prev.URL, req.URL) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
				req.Header.Del("Proxy-Authorization")
			}
			return nil
		},
	}

	// Build the GET request with the user agent and headers.
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, &DownloadError{Kind: DownloadErrTransport, Message: err.Error()}
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	for _, h := range headers {
		req.Header.Add(h[0], h[1])
	}

	// Send the request.
	resp, err := client.Do(req)
	if err != nil {
		return nil, &DownloadError{Kind: DownloadErrTransport, Message: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()

	// Reject a status outside 200 to 299.
	status := uint16(resp.StatusCode)
	if status < 200 || status >= 300 {
		return nil, &DownloadError{Kind: DownloadErrStatus, Status: status}
	}

	// Read at most one byte past the limit, then reject a body over the limit.
	readLimit := int64(math.MaxInt64)
	if limit < math.MaxInt64 {
		readLimit = int64(limit) + 1
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, readLimit))
	if err != nil {
		return nil, &DownloadError{Kind: DownloadErrTransport, Message: err.Error()}
	}
	if uint64(len(body)) > limit {
		return nil, &DownloadError{Kind: DownloadErrTooLarge, Limit: limit}
	}
	return body, nil
}

// ---- JSON path sealing ------------------------------------------------------------------------

// maxSealPaths is the most JSON paths one fetch seal option may name.
const maxSealPaths = 64

// maxSealPathSteps is the most steps one JSON seal path may have, enough for any nesting a JSON parser accepts.
const maxSealPathSteps = 128

type pathStepKind uint8

const (
	stepKey pathStepKind = iota
	stepIndex
	stepAny
)

type pathStep struct {
	kind  pathStepKind
	key   string
	index int
}

// parsePath parses a JSON path expression such as "$.a.b[0].*" or "$.items[*].secret".
func parsePath(path string) ([]pathStep, bool) {
	// Parse the "$" root, then each dot-separated step and its bracket indexes.
	if !strings.HasPrefix(path, "$") {
		return nil, false
	}
	rest := path[1:]
	if rest == "" {
		return []pathStep{}, true
	}
	if !strings.HasPrefix(rest, ".") {
		return nil, false
	}
	var steps []pathStep
	for _, part := range strings.Split(rest[1:], ".") {
		name := part
		indexes := ""
		if bracket := strings.IndexByte(part, '['); bracket >= 0 {
			name = part[:bracket]
			indexes = part[bracket:]
		}
		if name == "" && indexes == "" {
			return nil, false
		}
		if name == "*" {
			steps = append(steps, pathStep{kind: stepAny})
		} else if name != "" {
			steps = append(steps, pathStep{kind: stepKey, key: name})
		}
		if indexes != "" {
			for _, rawIdx := range strings.Split(indexes[1:], "[") {
				if !strings.HasSuffix(rawIdx, "]") {
					return nil, false
				}
				inner := rawIdx[:len(rawIdx)-1]
				if inner == "*" {
					steps = append(steps, pathStep{kind: stepAny})
				} else {
					idx, err := strconv.Atoi(inner)
					if err != nil || idx < 0 {
						return nil, false
					}
					steps = append(steps, pathStep{kind: stepIndex, index: idx})
				}
			}
		}
	}
	return steps, true
}

// sealAt replaces every string value at or beneath path with a sealed secret handle.
func sealAt(val any, path []pathStep, secrets Secrets) any {
	if len(path) == 0 {
		switch v := val.(type) {
		case string:
			raw := []byte(v)
			handle := secrets.Seal(raw)
			zeroBytes(raw)
			return handle
		case []any:
			for i := range v {
				v[i] = sealAt(v[i], nil, secrets)
			}
			return v
		case map[string]any:
			for k, item := range v {
				v[k] = sealAt(item, nil, secrets)
			}
			return v
		default:
			return val
		}
	}

	step, rest := path[0], path[1:]
	switch step.kind {
	case stepKey:
		if obj, ok := val.(map[string]any); ok {
			if inner, exists := obj[step.key]; exists {
				obj[step.key] = sealAt(inner, rest, secrets)
			}
		}
	case stepIndex:
		if arr, ok := val.([]any); ok && step.index >= 0 && step.index < len(arr) {
			arr[step.index] = sealAt(arr[step.index], rest, secrets)
		}
	case stepAny:
		switch v := val.(type) {
		case map[string]any:
			for k, inner := range v {
				v[k] = sealAt(inner, rest, secrets)
			}
		case []any:
			for i := range v {
				v[i] = sealAt(v[i], rest, secrets)
			}
		}
	}
	return val
}

// ---- response body streaming ------------------------------------------------------------------

type bodyItem struct {
	chunk []byte
	err   error
	eof   bool
}

// responseBodyQueue carries response chunks from the exchange goroutine to the program. A read ends when the
// producer ends the body, when the program cancels it (clean end), or when the exchange is aborted (one AbortError,
// then a clean end), and a pending read wakes for each of these.
type responseBodyQueue struct {
	ch     chan bodyItem
	closed atomic.Bool
	done   chan struct{}
	once   sync.Once
	// aborted is closed when the program aborts the exchange.
	aborted <-chan struct{}
	// abortReported is set once a read has returned the AbortError.
	abortReported atomic.Bool
}

// newResponseBodyQueue returns an empty queue that ends with an AbortError once aborted is closed.
func newResponseBodyQueue(aborted <-chan struct{}) *responseBodyQueue {
	return &responseBodyQueue{
		ch:      make(chan bodyItem, bodyQueueDepth),
		done:    make(chan struct{}),
		aborted: aborted,
	}
}

func (q *responseBodyQueue) push(chunk []byte, cancelled *atomic.Bool) bool {
	if q.closed.Load() || cancelled.Load() {
		return false
	}
	select {
	case q.ch <- bodyItem{chunk: chunk}:
		return true
	case <-q.done:
		return false
	}
}

func (q *responseBodyQueue) end(err error) {
	item := bodyItem{eof: true}
	if err != nil {
		item = bodyItem{err: err}
	}
	select {
	case q.ch <- item:
	case <-q.done:
	}
	close(q.ch)
}

func (q *responseBodyQueue) close() {
	q.once.Do(func() {
		q.closed.Store(true)
		close(q.done)
	})
}

// NextChunk returns the next chunk, nil at the end of the body, or the read's error. An abort discards buffered chunks
// and wins over them; a cancelled body ends cleanly even when its producer already stopped.
func (q *responseBodyQueue) NextChunk(ctx context.Context) ([]byte, error) {
	// Report an abort before any buffered chunk.
	select {
	case <-q.aborted:
		return nil, q.abortErr()
	default:
	}

	// Wait for a chunk, the end, a cancel, an abort, or the caller giving up.
	select {
	case <-ctx.Done():
		q.close()
		return nil, ctx.Err()
	case <-q.aborted:
		return nil, q.abortErr()
	case <-q.done:
		return nil, nil
	case item, ok := <-q.ch:
		if !ok || item.eof {
			return nil, nil
		}
		if item.err != nil {
			// A read the abort interrupted fails as the abort, not as a transport error.
			select {
			case <-q.aborted:
				return nil, q.abortErr()
			default:
			}
			return nil, typeError(item.err.Error())
		}
		return item.chunk, nil
	}
}

// abortErr returns the AbortError for the first read after an abort and a clean end for every read after it.
func (q *responseBodyQueue) abortErr() error {
	q.close()
	if q.abortReported.Swap(true) {
		return nil
	}
	return thrownError("AbortError", "the request was aborted")
}

// Cancel closes the queue.
func (q *responseBodyQueue) Cancel(_ core.HostValue) {
	q.close()
}

// ---- request body streaming -------------------------------------------------------------------

type reqPiece struct {
	chunk []byte
	end   bool
}

type requestStreamReader struct {
	pieces  <-chan reqPiece
	current []byte
	at      int
	ended   bool
}

// Read reads from the current piece, taking the next piece from the channel once
// it is used up.
func (r *requestStreamReader) Read(p []byte) (int, error) {
	for r.at >= len(r.current) {
		if r.ended {
			return 0, io.EOF
		}
		piece, ok := <-r.pieces
		if !ok {
			return 0, errors.New("the request body was abandoned before it ended")
		}
		if piece.end {
			r.ended = true
			return 0, io.EOF
		}
		r.current = piece.chunk
		r.at = 0
	}
	n := copy(p, r.current[r.at:])
	r.at += n
	return n, nil
}

// ---- exchange helpers -------------------------------------------------------------------------

type redirectMode uint8

const (
	redirectFollow redirectMode = iota
	redirectManual
	redirectError
)

type fetchRequest struct {
	method     string
	url        string
	urlSecrets [][]byte
	headers    []headerBytes
	redirect   redirectMode
	timeout    *time.Duration
	seal       [][]pathStep
}

type headerBytes struct {
	name  string
	value []byte
}

type headFailureKind uint8

const (
	headFailedNetwork headFailureKind = iota
	headFailedTimeout
	headFailedAborted
)

type headResult struct {
	resp       *core.StreamingResponse
	failed     bool
	failKind   headFailureKind
	failReason string
}

func isBodiless(method string, status uint16) bool {
	if strings.EqualFold(method, http.MethodHead) {
		return true
	}
	switch status {
	case 101, 103, 204, 205, 304:
		return true
	default:
		return false
	}
}

func isGetOrHead(method string) bool {
	return strings.EqualFold(method, http.MethodGet) || strings.EqualFold(method, http.MethodHead)
}

func sameOriginURL(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func redirectTarget(currentRaw, location string) (string, error) {
	// Resolve relative locations against currentRaw, strip fragments, and require http/https.
	base, err := url.Parse(currentRaw)
	if err != nil {
		return "", err
	}
	rel, err := url.Parse(location)
	if err != nil {
		return "", err
	}
	target := base.ResolveReference(rel)
	target.Fragment = ""
	if target.Scheme != "http" && target.Scheme != "https" {
		return "", fmt.Errorf("the server redirected to %s, which fetch does not reach", target.Scheme)
	}
	return target.String(), nil
}

func headerHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		if end := strings.IndexByte(trimmed, ']'); end >= 0 {
			return trimmed[:end+1]
		}
	}
	if colon := strings.IndexByte(trimmed, ':'); colon >= 0 {
		return trimmed[:colon]
	}
	return trimmed
}

func redactText(input string, secrets [][]byte) string {
	return validUTF8OrLossy(redactBytes([]byte(input), secrets))
}

func runExchange(
	client *http.Client,
	userAgent string,
	req fetchRequest,
	bodyBytes []byte,
	bodyStream *requestStreamReader,
	secrets Secrets,
	head *core.Promise[headResult],
	abortCtx context.Context,
	cancelled *atomic.Bool,
	scope HttpScope,
) {
	// Clear the request body, header and URL secrets when the exchange ends.
	defer func() {
		zeroBytes(bodyBytes)
		for _, h := range req.headers {
			zeroBytes(h.value)
		}
		for _, s := range req.urlSecrets {
			zeroBytes(s)
		}
	}()

	// Start the timeout clock and copy the request, which redirects may rewrite.
	started := time.Now()
	method := req.method
	currentURL := req.url
	headers := make([]headerBytes, len(req.headers))
	copy(headers, req.headers)

	// Track the request body and redirect state across hops.
	hasBytesBody := bodyBytes != nil
	streamSent := false
	hops := 0
	redirected := false

	// Send the request and follow redirects until the head resolves or the
	// exchange is cancelled.
	for {
		if cancelled.Load() {
			return
		}
		if scope.IsRestricted() {
			parsed, err := url.Parse(currentURL)
			if err != nil || parsed.Hostname() == "" {
				msg := fmt.Sprintf("%s has no host", currentURL)
				if err != nil {
					msg = err.Error()
				}
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: redactText(msg, req.urlSecrets)})
				return
			}
			if err := scope.CheckHost(parsed.Hostname()); err != nil {
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: redactText(err.Error(), req.urlSecrets)})
				return
			}
			for _, h := range headers {
				if strings.EqualFold(h.name, "host") {
					if err := scope.CheckHost(headerHost(string(h.value))); err != nil {
						head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: err.Error()})
						return
					}
				}
			}
		}

		// Compute remaining timeout budget across all redirect hops, under the abort context so abort() interrupts the
		// request and any body read in flight.
		ctx := abortCtx
		var cancelCtx context.CancelFunc
		if req.timeout != nil {
			rem := *req.timeout - time.Since(started)
			if rem <= 0 {
				head.Resolve(headResult{failed: true, failKind: headFailedTimeout})
				return
			}
			ctx, cancelCtx = context.WithTimeout(ctx, rem)
		}

		var reqBody io.Reader
		if bodyStream != nil && !streamSent {
			reqBody = bodyStream
			streamSent = true
		} else if hasBytesBody {
			reqBody = bytes.NewReader(bodyBytes)
		}

		httpReq, err := http.NewRequestWithContext(ctx, method, currentURL, reqBody)
		if err != nil {
			if cancelCtx != nil {
				cancelCtx()
			}
			head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: redactText(err.Error(), req.urlSecrets)})
			return
		}
		if userAgent != "" {
			httpReq.Header.Set("User-Agent", userAgent)
		}
		for _, h := range headers {
			if strings.EqualFold(h.name, "host") {
				httpReq.Host = string(h.value)
			} else {
				httpReq.Header.Add(h.name, string(h.value))
			}
		}

		resp, err := client.Do(httpReq)
		if err != nil {
			if cancelCtx != nil {
				cancelCtx()
			}
			if errors.Is(err, context.DeadlineExceeded) {
				head.Resolve(headResult{failed: true, failKind: headFailedTimeout})
			} else {
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: redactText(err.Error(), req.urlSecrets)})
			}
			return
		}

		status := uint16(resp.StatusCode)
		isRedirect := status == 301 || status == 302 || status == 303 || status == 307 || status == 308
		if isRedirect && req.redirect != redirectManual {
			if req.redirect == redirectError {
				_ = resp.Body.Close()
				if cancelCtx != nil {
					cancelCtx()
				}
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: "the server redirected the request"})
				return
			}
			location := resp.Header.Get("Location")
			if location == "" {
				deliverAnswer(method, redactText(currentURL, req.urlSecrets), redirected, resp, cancelCtx, req.seal, secrets, head, abortCtx.Done(), cancelled)
				return
			}
			_ = resp.Body.Close()
			if cancelCtx != nil {
				cancelCtx()
			}
			hops++
			if hops > maxRedirects {
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: "too many redirects"})
				return
			}
			target, err := redirectTarget(currentURL, location)
			if err != nil {
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: err.Error()})
				return
			}

			// Apply Fetch standard method/body rewriting rules for 301/302/303.
			toGet := (status == 303 && !isGetOrHead(method)) ||
				((status == 301 || status == 302) && strings.EqualFold(method, http.MethodPost))
			if toGet {
				method = http.MethodGet
				hasBytesBody = false
				bodyStream = nil
				filtered := headers[:0]
				for _, h := range headers {
					switch strings.ToLower(h.name) {
					case "content-length", "content-type", "transfer-encoding", "content-encoding":
						continue
					default:
						filtered = append(filtered, h)
					}
				}
				headers = filtered
			} else if streamSent {
				head.Resolve(headResult{failed: true, failKind: headFailedNetwork, failReason: "the request body was streamed, " +
					"so it cannot be sent again after a redirect"})
				return
			}

			curParsed, _ := url.Parse(currentURL)
			tgtParsed, _ := url.Parse(target)
			if !sameOriginURL(curParsed, tgtParsed) {
				filtered := headers[:0]
				for _, h := range headers {
					switch strings.ToLower(h.name) {
					case "authorization", "cookie", "proxy-authorization", "host":
						continue
					default:
						filtered = append(filtered, h)
					}
				}
				headers = filtered
			}
			currentURL = target
			redirected = true
			continue
		}

		deliverAnswer(method, redactText(currentURL, req.urlSecrets), redirected, resp, cancelCtx, req.seal, secrets, head, abortCtx.Done(), cancelled)
		return
	}
}

func deliverAnswer(
	method, safeURL string,
	redirected bool,
	resp *http.Response,
	cancelCtx context.CancelFunc,
	seal [][]pathStep,
	secrets Secrets,
	head *core.Promise[headResult],
	aborted <-chan struct{},
	cancelled *atomic.Bool,
) {
	// Close the response and release its context when the answer is delivered.
	defer func() {
		_ = resp.Body.Close()
		if cancelCtx != nil {
			cancelCtx()
		}
	}()

	// Work out the status and whether paths are sealed, and queue a body unless
	// the answer has none.
	status := uint16(resp.StatusCode)
	sealing := len(seal) > 0
	var queue *responseBodyQueue
	var body core.HttpBody
	if !isBodiless(method, status) {
		queue = newResponseBodyQueue(aborted)
		body = queue
	}

	// Resolve the head with the status, URL and headers, leaving out the lengths
	// when sealing changes the body.
	streaming := core.NewStreamingResponse(status, body)
	streaming.StatusText = http.StatusText(int(status))
	streaming.Redirected = redirected
	streaming.URL = safeURL
	for name, vals := range resp.Header {
		lower := strings.ToLower(name)
		if sealing && (lower == "content-length" || lower == "content-encoding") {
			continue
		}
		for _, v := range vals {
			streaming.Headers = append(streaming.Headers, core.HeaderEntry{Name: lower, Value: v})
		}
	}
	head.Resolve(headResult{resp: streaming})
	if queue == nil {
		return
	}

	// Seal JSON response paths in-memory when requested, zeroing the plaintext buffer afterward.
	if sealing {
		whole, err := io.ReadAll(io.LimitReader(resp.Body, maxSealedBody+1))
		defer zeroBytes(whole)
		if err != nil {
			queue.end(err)
			return
		}
		if int64(len(whole)) > maxSealedBody {
			queue.end(errors.New("the response is too large to seal paths of"))
			return
		}
		var doc any
		if err := json.Unmarshal(whole, &doc); err != nil {
			queue.end(errors.New("the response is not JSON, so its paths can't be sealed"))
			return
		}
		for _, path := range seal {
			doc = sealAt(doc, path, secrets)
		}
		encoded, err := json.Marshal(doc)
		if err != nil {
			queue.end(err)
			return
		}
		if queue.push(encoded, cancelled) {
			queue.end(nil)
		}
		return
	}

	// Stream response body chunks until EOF or cancellation.
	for {
		chunk := make([]byte, bodyChunkSize)
		n, err := resp.Body.Read(chunk)
		if n > 0 {
			if !queue.push(chunk[:n], cancelled) {
				return
			}
		}
		if err == io.EOF {
			queue.end(nil)
			return
		}
		if err != nil {
			queue.end(err)
			return
		}
	}
}

type exchangeHandle struct {
	mu        sync.Mutex
	bodyCh    chan reqPiece
	head      *core.Promise[headResult]
	headTaken bool
	cancelled *atomic.Bool
	// abort cancels the exchange's context, interrupting the request and waking body reads.
	abort    context.CancelFunc
	headDone bool
	bodyDone bool
	guard    *core.SuspendGuard
}

func (h *exchangeHandle) maybeRelease() {
	if h.headDone && h.bodyDone {
		h.guard.Release()
	}
}

// FetchNamespace constructs the host "fetch" namespace with open(options).
func FetchNamespace(client *http.Client, userAgent string, secrets Secrets, scope HttpScope) core.HostValue {
	revealAs := func(data []byte, syntax Syntax) ([]byte, error) {
		rev, err := secrets.RevealAs(data, syntax)
		if err != nil {
			return nil, typeError(err.Error())
		}
		return rev.Bytes, nil
	}

	openFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Read the URL, reveal it and accept only http and https.
		given := argAt(args, 0)
		rawURL, ok := textFrom(fieldOf(given, "url"))
		if !ok {
			return core.Undefined(), typeError("fetch needs a URL")
		}
		revURL, err := secrets.RevealAs([]byte(rawURL), URLSyntax())
		if err != nil {
			return core.Undefined(), typeError(err.Error())
		}
		urlStr := string(revURL.Bytes)
		if !strings.HasPrefix(urlStr, "https://") && !strings.HasPrefix(urlStr, "http://") {
			safe := redactText(urlStr, revURL.Secrets)
			scheme := strings.SplitN(safe, ":", 2)[0]
			return core.Undefined(), typeError(fmt.Sprintf("fetch reaches http: and https: URLs, not %s", scheme))
		}

		// Parse and reveal request headers and determine body secret syntax from Content-Type.
		var headers []headerBytes
		bodySyntax := RawSyntax()
		for _, pairVal := range itemsOf(fieldOf(given, "headers")) {
			pair := itemsOf(&pairVal)
			if len(pair) < 2 {
				return core.Undefined(), typeError("a header is a name and a value")
			}
			name, ok1 := textFrom(&pair[0])
			val, ok2 := textFrom(&pair[1])
			if !ok1 || !ok2 {
				return core.Undefined(), typeError("a header is a name and a value")
			}
			revealedVal, err := revealAs([]byte(val), RawSyntax())
			if err != nil {
				return core.Undefined(), err
			}
			if strings.EqualFold(name, "content-type") {
				bodySyntax = SyntaxOfContentType(string(revealedVal))
			}
			headers = append(headers, headerBytes{name: name, value: revealedVal})
		}

		// Parse JSON sealing paths if provided, failing closed past the path count and depth caps before any I/O,
		// since the sealing walk runs off the VM thread where fuel limits do not apply.
		var sealPaths [][]pathStep
		pathVals := itemsOf(fieldOf(given, "seal"))
		if len(pathVals) > maxSealPaths {
			return core.Undefined(), typeError(fmt.Sprintf("seal takes at most %d JSON paths", maxSealPaths))
		}
		for _, pVal := range pathVals {
			pStr, _ := textFrom(&pVal)
			parsed, ok := parsePath(pStr)
			if !ok {
				return core.Undefined(), typeError(fmt.Sprintf("%q is not a path such as $.a.b[0] or $.items[*].secret", pStr))
			}
			if len(parsed) > maxSealPathSteps {
				return core.Undefined(), typeError(fmt.Sprintf("a seal path has at most %d steps", maxSealPathSteps))
			}
			sealPaths = append(sealPaths, parsed)
		}

		// Read the method, redirect mode and timeout.
		method, ok := textFrom(fieldOf(given, "method"))
		if !ok {
			method = http.MethodGet
		}
		redir := redirectFollow
		if redirStr, ok := textFrom(fieldOf(given, "redirect")); ok {
			switch redirStr {
			case "manual":
				redir = redirectManual
			case "error":
				redir = redirectError
			}
		}
		var timeoutPtr *time.Duration
		if ms, ok := numberFrom(fieldOf(given, "timeoutMs")); ok {
			if ms < 1 {
				ms = 1
			}
			d := time.Duration(uint64(ms)) * time.Millisecond
			timeoutPtr = &d
		}

		// Collect the request fields.
		req := fetchRequest{
			method:     method,
			url:        urlStr,
			urlSecrets: revURL.Secrets,
			headers:    headers,
			redirect:   redir,
			timeout:    timeoutPtr,
			seal:       sealPaths,
		}

		// Open the request body as a stream, or reveal its bytes.
		var bodyBytes []byte
		var bodyStream *requestStreamReader
		var bodyCh chan reqPiece
		if flagFrom(fieldOf(given, "stream")) {
			bodyCh = make(chan reqPiece, bodyQueueDepth)
			bodyStream = &requestStreamReader{pieces: bodyCh}
		} else if rawBody, ok := bytesFrom(fieldOf(given, "body")); ok {
			revealedBody, err := revealAs(rawBody, bodySyntax)
			if err != nil {
				return core.Undefined(), err
			}
			bodyBytes = revealedBody
		}

		// Make the head promise, the abort context and the handle that the
		// functions share.
		headPromise := core.NewPromise[headResult]()
		cancelled := &atomic.Bool{}
		abortCtx, abortExchange := context.WithCancel(context.Background())
		guard := core.NewSuspendGuard("open fetch request")
		handle := &exchangeHandle{
			bodyCh:    bodyCh,
			head:      headPromise,
			cancelled: cancelled,
			abort:     abortExchange,
			bodyDone:  bodyCh == nil,
			guard:     guard,
		}

		// Run the exchange off the VM thread.
		go runExchange(client, userAgent, req, bodyBytes, bodyStream, secrets, headPromise, abortCtx, cancelled, scope)

		// Make write(chunk), which queues a chunk of the request body.
		writeFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
			// Reveal the chunk.
			chunk, ok := bytesFrom(argAt(args, 0))
			if !ok {
				return core.Undefined(), typeError("a request body's chunks are bytes or strings")
			}
			revealed, err := revealAs(chunk, RawSyntax())
			if err != nil {
				return core.Undefined(), err
			}

			// Queue the chunk and return true, or return false after marking the
			// body done when the body is closed or the exchange cancelled.
			handle.mu.Lock()
			ch := handle.bodyCh
			handle.mu.Unlock()
			if ch == nil || handle.cancelled.Load() {
				handle.mu.Lock()
				handle.bodyCh = nil
				handle.bodyDone = true
				handle.maybeRelease()
				handle.mu.Unlock()
				return core.BoolValue(false), nil
			}
			ch <- reqPiece{chunk: revealed}
			return core.BoolValue(true), nil
		}).BlocksSuspend(guard)

		// Make close(), which ends the request body.
		closeFn := core.NewSyncHostFunction(func(_ []core.HostValue) (core.HostValue, error) {
			// Take the body channel, mark the body done and send the end piece.
			handle.mu.Lock()
			ch := handle.bodyCh
			handle.bodyCh = nil
			handle.bodyDone = true
			handle.maybeRelease()
			handle.mu.Unlock()
			if ch != nil {
				ch <- reqPiece{end: true}
				close(ch)
			}
			return core.Undefined(), nil
		}).BlocksSuspend(guard)

		// Make head(), which waits for the response head once.
		headFn := core.NewAsyncHostFunction(func(_ []core.HostValue) core.Returned {
			// Take the head promise, failing if it was already taken.
			handle.mu.Lock()
			if handle.headTaken {
				handle.mu.Unlock()
				return core.Now(core.Undefined(), typeError("fetch head has already been taken"))
			}
			handle.headTaken = true
			p := handle.head
			handle.mu.Unlock()

			return runAsync(func() (core.HostValue, error) {
				// Wait for the head, then map a failure to the error it names.
				res := <-p.Wait()
				handle.mu.Lock()
				handle.headDone = true
				handle.maybeRelease()
				handle.mu.Unlock()
				if !res.failed {
					return core.ResponseValue(res.resp), nil
				}
				switch res.failKind {
				case headFailedTimeout:
					return core.Undefined(), thrownError("TimeoutError", "the request timed out")
				case headFailedAborted:
					return core.Undefined(), thrownError("AbortError", "the request was aborted")
				default:
					return core.Undefined(), typeError(fmt.Sprintf("fetch failed: %s", res.failReason))
				}
			})
		}).BlocksSuspend(guard)

		// Make abort(), which cancels the exchange and fails the head.
		abortFn := core.NewSyncHostFunction(func(_ []core.HostValue) (core.HostValue, error) {
			// Lock the handle and cancel the exchange.
			handle.mu.Lock()
			handle.cancelled.Store(true)
			handle.abort()

			// Mark the body and head done and release the guard.
			ch := handle.bodyCh
			handle.bodyCh = nil
			handle.bodyDone = true
			handle.headDone = true
			handle.guard.Release()
			p := handle.head
			handle.mu.Unlock()

			// Close the body channel and fail the head as aborted.
			if ch != nil {
				close(ch)
			}
			p.Resolve(headResult{failed: true, failKind: headFailedAborted})
			return core.Undefined(), nil
		}).BlocksSuspend(guard)

		return objectOf(
			fieldPair("write", core.FuncValue(writeFn)),
			fieldPair("close", core.FuncValue(closeFn)),
			fieldPair("head", core.FuncValue(headFn)),
			fieldPair("abort", core.FuncValue(abortFn)),
		), nil
	})

	return objectOf(fieldPair("open", core.FuncValue(openFn)))
}

package std

import (
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

func TestPromiseAndBlocking(t *testing.T) {
	// Verify Poll wakes on first Resolve and subsequent Resolves are ignored.
	r, p := NewPromise[int]()
	var woken atomic.Bool
	if _, ok := p.Poll(func() { woken.Store(true) }); ok {
		t.Fatalf("unresolved promise should return ok=false")
	}
	r.Resolve(42)
	r.Resolve(99)
	if !woken.Load() {
		t.Fatalf("expected waker to be invoked on Resolve")
	}
	if got := p.Wait(); got != 42 {
		t.Fatalf("expected first resolved value 42, got %d", got)
	}

	// Verify Blocking executes on a goroutine and resolves.
	bp := Blocking(func() string { return "done" })
	if got := bp.Wait(); got != "done" {
		t.Fatalf("expected done, got %q", got)
	}
}

func TestSecretsRevealAndEncodings(t *testing.T) {
	// Seal a secret containing quotes, spaces, and special characters and reveal in each syntax.
	ms := NewMemorySecrets()
	h := ms.Seal([]byte("a\"b c&d\n"))

	raw, err := ms.Reveal([]byte("tok=" + h))
	if err != nil || string(raw.Bytes) != "tok=a\"b c&d\n" || len(raw.Secrets) != 1 {
		t.Fatalf("raw reveal failed: %q, %v", raw.Bytes, err)
	}

	jsonBody, err := ms.RevealAs([]byte("{\"k\":\""+h+"\"}"), SyntaxOfContentType("application/json; charset=utf-8"))
	if err != nil || string(jsonBody.Bytes) != "{\"k\":\"a\\\"b c&d\\n\"}" {
		t.Fatalf("json reveal failed: %q, %v", jsonBody.Bytes, err)
	}

	formBody, err := ms.RevealAs([]byte("v="+h), SyntaxOfContentType("application/x-www-form-urlencoded"))
	if err != nil || string(formBody.Bytes) != "v=a%22b+c%26d%0A" {
		t.Fatalf("form reveal failed: %q, %v", formBody.Bytes, err)
	}

	urlText, err := ms.RevealAs([]byte("https://example.com/?q="+h), URLSyntax())
	if err != nil || string(urlText.Bytes) != "https://example.com/?q=a%22b%20c%26d%0A" {
		t.Fatalf("url reveal failed: %q, %v", urlText.Bytes, err)
	}

	// Verify multipart delegates to each part's Content-Type.
	mp := "--bnd\r\nContent-Type: application/json\r\n\r\n{\"s\":\"" + h + "\"}\r\n--bnd--"
	mpRev, err := ms.RevealAs([]byte(mp), SyntaxOfContentType("multipart/form-data; boundary=\"bnd\""))
	if err != nil || !strings.Contains(string(mpRev.Bytes), "{\"s\":\"a\\\"b c&d\\n\"}") {
		t.Fatalf("multipart reveal failed: %q, %v", mpRev.Bytes, err)
	}

	// Non-UTF-8 secret inside JSON string must return SecretNotText.
	binH := ms.Seal([]byte{0xff, 0xfe})
	if _, err := ms.RevealAs([]byte("\""+binH+"\""), JSONSyntax()); err == nil {
		t.Fatalf("expected SecretNotText error for invalid UTF-8 in JSON string")
	}

	// Unknown handle returns SecretUnknown.
	badHandle := strings.Replace(h, "_0__", "_999__", 1)
	if _, err := ms.Reveal([]byte(badHandle)); err == nil {
		t.Fatalf("expected SecretUnknown error")
	}

	raw.Zero()
	if !bytes.Equal(raw.Bytes, make([]byte, len(raw.Bytes))) {
		t.Fatalf("Zero should clear revealed bytes")
	}
}

func TestFsScopeAndSymlinks(t *testing.T) {
	// Set up an isolated temporary root and an outside directory.
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	scope := RootsFs(root)
	if !scope.IsRestricted() || scope.MaskMode(0o4755) != 0o755 {
		t.Fatalf("unexpected scope flags or mode mask")
	}
	if _, err := scope.ResolveWrite(root, "ok.txt"); err != nil {
		t.Fatalf("expected ok.txt inside root to succeed: %v", err)
	}
	if _, err := scope.ResolveRead(root, "../outside/secret.txt"); err == nil {
		t.Fatalf("expected traversal outside root to be denied")
	}
	if _, err := scope.ResolveRead(root, "escape"); err == nil {
		t.Fatalf("expected symlink escaping root to be denied")
	}
	if _, err := scope.ResolveRemove(root, "escape"); err != nil {
		t.Fatalf("removing a symlink inside root should be allowed: %v", err)
	}
	if _, err := scope.ResolveRemove(root, "."); err == nil {
		t.Fatalf("removing the root itself must be denied")
	}
}

func TestHttpScopeAndDigest(t *testing.T) {
	// Verify wildcard matching, private IPv4/IPv6 blocking, and deterministic ScopeDigest.
	s := ScopedHttp().AllowHosts("api.example.com", "*.sub.example.com")
	if err := s.CheckHost("API.EXAMPLE.COM."); err != nil {
		t.Fatalf("exact host should match case-insensitively: %v", err)
	}
	if err := s.CheckHost("a.sub.example.com"); err != nil {
		t.Fatalf("wildcard subdomain should match: %v", err)
	}
	if err := s.CheckHost("sub.example.com"); err == nil {
		t.Fatalf("wildcard must not match apex domain")
	}
	if err := s.CheckHost("evil-sub.example.com"); err == nil {
		t.Fatalf("wildcard must not match suffix without dot")
	}

	privateIPs := []string{
		"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "::1", "fc00::1", "fe80::1", "::ffff:127.0.0.1",
		"64:ff9b::10.0.0.1", "2002:7f00:0001::1",
	}
	for _, raw := range privateIPs {
		addr := netip.MustParseAddr(raw)
		if err := s.CheckIP(addr); err == nil {
			t.Fatalf("expected private/reserved IP %s to be blocked", raw)
		}
	}
	if err := s.CheckIP(netip.MustParseAddr("93.184.216.34")); err != nil {
		t.Fatalf("public IPv4 should be allowed: %v", err)
	}
	if err := s.DenyPrivateIPs(false).CheckIP(netip.MustParseAddr("127.0.0.1")); err != nil {
		t.Fatalf("loopback should be allowed when DenyPrivateIPs(false): %v", err)
	}

	d1 := ScopeDigest([]string{"fs", "fetch"}, UnrestrictedFs(), s, []string{"B", "A"}, "/tmp")
	d2 := ScopeDigest([]string{"fs", "fetch"}, UnrestrictedFs(), s, []string{"A", "B"}, "/tmp")
	if d1 != d2 || !strings.HasPrefix(d1, "isojs-std:v1:") {
		t.Fatalf("ScopeDigest should be order-independent for envKeys: %q vs %q", d1, d2)
	}
}

func TestDefaultHostAndNewHost(t *testing.T) {
	h := DefaultHost()
	if h.Cwd != "." || h.UserAgent != "" {
		t.Fatalf("unexpected defaults: cwd=%q ua=%q", h.Cwd, h.UserAgent)
	}
	if h.Env == nil || len(h.Env) != 0 {
		t.Fatalf("expected empty non-nil env, got %v", h.Env)
	}
	if h.Secrets == nil {
		t.Fatalf("expected default secrets")
	}
	if h.FsScope.IsRestricted() || h.HttpScope.IsRestricted() {
		t.Fatalf("expected unrestricted scopes by default")
	}
	if h.Clock.Now() == 0 {
		t.Fatalf("expected system clock by default")
	}

	if got := NewHost("/work").Cwd; got != "/work" {
		t.Fatalf("NewHost cwd = %q, want /work", got)
	}
	if got := NewHost("").Cwd; got != "." {
		t.Fatalf("NewHost(\"\") cwd = %q, want .", got)
	}
}

func TestHostBuilders(t *testing.T) {
	env := map[string]string{"A": "1"}
	h := DefaultHost().WithEnv(env)
	env["A"] = "changed"
	env["B"] = "2"
	if h.Env["A"] != "1" || len(h.Env) != 1 {
		t.Fatalf("WithEnv must copy its map, got %v", h.Env)
	}
	if got := DefaultHost().WithEnv(nil).Env; got == nil || len(got) != 0 {
		t.Fatalf("WithEnv(nil) should yield an empty map, got %v", got)
	}

	if got := h.WithClock(ManualClock(1234)).Clock.Now(); got != 1234 {
		t.Fatalf("WithClock: Now() = %d, want 1234", got)
	}

	custom := NewMemorySecrets()
	if got := h.WithSecrets(custom).Secrets; got != Secrets(custom) {
		t.Fatalf("WithSecrets should install the given store")
	}
	if got := h.WithSecrets(nil).Secrets; got != h.Secrets {
		t.Fatalf("WithSecrets(nil) should keep the existing store")
	}

	if got := h.WithUserAgent("agent/1").UserAgent; got != "agent/1" {
		t.Fatalf("WithUserAgent = %q", got)
	}
	if !h.WithFsScope(RootsFs("/tmp")).FsScope.IsRestricted() {
		t.Fatalf("WithFsScope should install the restricted scope")
	}
	if !h.WithHttpScope(ScopedHttp()).HttpScope.IsRestricted() {
		t.Fatalf("WithHttpScope should install the restricted scope")
	}
	if h.FsScope.IsRestricted() || h.HttpScope.IsRestricted() || h.UserAgent != "" {
		t.Fatalf("builders must not modify the receiver")
	}
}

func TestPartNamesAndAliases(t *testing.T) {
	want := []struct {
		part      Part
		name      string
		specifier string
		global    string
	}{
		{PartFetch, "fetch", "std:fetch", "fetch"},
		{PartCrypto, "crypto", "std:crypto", "crypto"},
		{PartEnv, "env", "std:env", "env"},
		{PartFs, "fs", "std:fs", "fs"},
		{PartProcess, "process", "std:process", "process"},
		{PartTime, "time", "std:time", "time"},
		{PartCompression, "compression", "std:zip", "zip"},
	}
	if len(AllParts) != len(want) {
		t.Fatalf("AllParts has %d parts, want %d", len(AllParts), len(want))
	}
	for i, w := range want {
		if AllParts[i] != w.part {
			t.Fatalf("AllParts[%d] = %v, want %v", i, AllParts[i], w.part)
		}
		if got := w.part.String(); got != w.name {
			t.Fatalf("%v.String() = %q, want %q", w.part, got, w.name)
		}
		spec, global := w.part.ModuleAlias()
		if spec != w.specifier || global != w.global {
			t.Fatalf("%v.ModuleAlias() = (%q, %q), want (%q, %q)", w.part, spec, global, w.specifier, w.global)
		}
	}

	bad := Part(200)
	if bad.String() != "" {
		t.Fatalf("out-of-range Part should have an empty name")
	}
	if spec, global := bad.ModuleAlias(); spec != "" || global != "" {
		t.Fatalf("out-of-range Part should have no alias, got (%q, %q)", spec, global)
	}
}

func TestStdErrorMessage(t *testing.T) {
	err := &StdError{Kind: ErrSource, Message: "boom"}
	if got := err.Error(); got != "the standard library's JavaScript doesn't compile: boom" {
		t.Fatalf("Error() = %q", got)
	}
	var nilErr *StdError
	if got := nilErr.Error(); got != "" {
		t.Fatalf("nil Error() = %q, want empty", got)
	}
}

func TestNewStdAndParts(t *testing.T) {
	s, err := NewStd(DefaultHost())
	if err != nil {
		t.Fatalf("NewStd failed: %v", err)
	}
	if !reflect.DeepEqual(s.Parts(), AllParts[:]) {
		t.Fatalf("NewStd parts = %v, want all", s.Parts())
	}

	parts := s.Parts()
	parts[0] = PartTime
	if s.Parts()[0] != PartFetch {
		t.Fatalf("Parts must return a copy")
	}

	// Duplicates, input order, and unknown parts don't change the selection.
	a, err := WithParts(DefaultHost(), []Part{PartTime, PartEnv, PartTime, Part(99), PartFetch})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	b, err := WithParts(DefaultHost(), []Part{PartFetch, PartEnv, PartTime})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	want := []Part{PartFetch, PartEnv, PartTime}
	if !reflect.DeepEqual(a.Parts(), want) || !reflect.DeepEqual(b.Parts(), want) {
		t.Fatalf("expected canonical parts %v, got %v and %v", want, a.Parts(), b.Parts())
	}
	if a.ScopeID() == "" || a.ScopeID() != b.ScopeID() {
		t.Fatalf("equivalent selections must share a ScopeID: %q vs %q", a.ScopeID(), b.ScopeID())
	}
	if a.ScopeID() == s.ScopeID() {
		t.Fatalf("different selections should have different ScopeIDs")
	}

	none, err := WithParts(DefaultHost(), nil)
	if err != nil {
		t.Fatalf("WithParts(nil) failed: %v", err)
	}
	if len(none.Parts()) != 0 || len(none.Modules()) != 0 {
		t.Fatalf("expected no parts, got %v", none.Parts())
	}

	without, err := WithoutParts(DefaultHost(), []Part{PartFs, PartProcess, PartFs})
	if err != nil {
		t.Fatalf("WithoutParts failed: %v", err)
	}
	wantWithout := []Part{PartFetch, PartCrypto, PartEnv, PartTime, PartCompression}
	if !reflect.DeepEqual(without.Parts(), wantWithout) {
		t.Fatalf("WithoutParts = %v, want %v", without.Parts(), wantWithout)
	}
	all, err := WithoutParts(DefaultHost(), nil)
	if err != nil {
		t.Fatalf("WithoutParts(nil) failed: %v", err)
	}
	if all.ScopeID() != s.ScopeID() {
		t.Fatalf("WithoutParts(nil) should match NewStd")
	}
}

func TestWithPartsFillsHostDefaults(t *testing.T) {
	s, err := WithParts(Host{}, []Part{PartEnv})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	h := s.Host()
	if h.Cwd != "." {
		t.Fatalf("Cwd = %q, want .", h.Cwd)
	}
	if h.Env == nil || h.Secrets == nil {
		t.Fatalf("expected Env and Secrets to be initialized, got env=%v secrets=%v", h.Env, h.Secrets)
	}
	if s.ClockProvider().Now() == 0 {
		t.Fatalf("expected a zero Host's clock to default to the system clock")
	}

	// A zero Host and DefaultHost describe the same scope.
	d, err := WithParts(DefaultHost(), []Part{PartEnv})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	if s.ScopeID() != d.ScopeID() {
		t.Fatalf("zero Host ScopeID %q differs from DefaultHost %q", s.ScopeID(), d.ScopeID())
	}
}

func TestStdAccessors(t *testing.T) {
	host := NewHost("/srv").WithClock(ManualClock(42)).WithUserAgent("ua")
	s, err := WithParts(host, []Part{PartCompression, PartFetch})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	if s.ClockProvider().Now() != 42 {
		t.Fatalf("ClockProvider should return the host clock")
	}
	if s.Host().Cwd != "/srv" || s.Host().UserAgent != "ua" {
		t.Fatalf("Host() = %+v", s.Host())
	}

	wantModules := []core.ModuleAlias{
		{Specifier: "std:fetch", Global: "fetch"},
		{Specifier: "std:zip", Global: "zip"},
	}
	if got := s.Modules(); !reflect.DeepEqual(got, wantModules) {
		t.Fatalf("Modules() = %v, want %v", got, wantModules)
	}

	boot := s.BootModules()
	if len(boot) != 2 || boot[0].Name != "std:parts" || boot[1].Name != "std:library" {
		t.Fatalf("BootModules() = %+v", boot)
	}
	if !strings.Contains(boot[0].Source, "[\"fetch\",\"compression\"]") {
		t.Fatalf("parts module should list enabled parts, got %q", boot[0].Source)
	}

	if !strings.HasPrefix(s.ScopeID(), "isojs-std:v1:") {
		t.Fatalf("ScopeID() = %q", s.ScopeID())
	}

	ext := s.ExtensionGlobals(nil)
	if len(ext) != 1 || ext[0].Name != "__std" || ext[0].Value.Kind != core.KindObject {
		t.Fatalf("ExtensionGlobals() = %+v", ext)
	}
}

func stdNamespace(t *testing.T, s *Std) core.HostValue {
	t.Helper()
	for _, g := range s.Globals() {
		if g.Name == "__std" {
			return g.Value
		}
	}
	t.Fatalf("__std global missing")
	return core.Undefined()
}

func TestStdGlobalsNamespace(t *testing.T) {
	s, err := WithParts(DefaultHost(), []Part{PartEnv, PartCompression})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	globals := s.Globals()
	if len(globals) != 2 || globals[0].Name != "__std" || globals[1].Name != "__std_boot" {
		t.Fatalf("Globals() = %+v", globals)
	}
	if globals[1].Value.Kind != core.KindDirectFunction {
		t.Fatalf("__std_boot should be a direct function")
	}

	ns := globals[0].Value
	var keys []string
	for _, f := range ns.Object {
		keys = append(keys, f.Key)
	}
	if want := []string{"parts", "env", "compress", "zip", "clock"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("__std keys = %v, want %v", keys, want)
	}
	parts, _ := ns.Field("parts")
	if js := (core.Data{Value: parts}).ToJSONString(); js != "[\"env\",\"compression\"]" {
		t.Fatalf("__std.parts = %s", js)
	}
	if _, ok := ns.Field("time"); ok {
		t.Fatalf("time namespace should be absent without PartTime")
	}
	if clock, ok := ns.Field("clock"); !ok || clock.Kind != core.KindObject {
		t.Fatalf("clock namespace must always be present")
	}

	full, err := NewStd(DefaultHost())
	if err != nil {
		t.Fatalf("NewStd failed: %v", err)
	}
	for _, key := range []string{"fetch", "crypto", "env", "fs", "process", "time", "compress", "zip", "clock"} {
		if _, ok := stdNamespace(t, full).Field(key); !ok {
			t.Fatalf("full __std missing %q", key)
		}
	}
}

// fakeEvalContext evaluates a module by returning a fixed exports object, or the
// configured error for each step of installing its globals.
type fakeEvalContext struct {
	evaluated    []core.CompiledModule
	exports      core.HostValue
	globals      map[string]core.HostValue
	evalErr      error
	getErr       error
	setGlobalErr error
}

func (c *fakeEvalContext) EvalCompiled(module core.CompiledModule) (core.HostValue, error) {
	c.evaluated = append(c.evaluated, module)
	if c.evalErr != nil {
		return core.Undefined(), c.evalErr
	}
	return c.exports, nil
}

func (c *fakeEvalContext) Keys(val core.HostValue) []string {
	keys := make([]string, 0, len(val.Object))
	for _, f := range val.Object {
		keys = append(keys, f.Key)
	}
	return keys
}

func (c *fakeEvalContext) Get(obj core.HostValue, key string) (core.HostValue, error) {
	if c.getErr != nil {
		return core.Undefined(), c.getErr
	}
	v, _ := obj.Field(key)
	return v, nil
}

func (c *fakeEvalContext) SetGlobal(name string, val core.HostValue) error {
	if c.setGlobalErr != nil {
		return c.setGlobalErr
	}
	c.globals[name] = val
	return nil
}

func TestStdBootInstallsLibraryGlobals(t *testing.T) {
	s, err := WithParts(DefaultHost(), nil)
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	var boot core.HostValue
	for _, g := range s.Globals() {
		if g.Name == "__std_boot" {
			boot = g.Value
		}
	}
	if boot.Kind != core.KindDirectFunction || boot.DirectFunc == nil {
		t.Fatalf("__std_boot missing or not a direct function")
	}

	ctx := &fakeEvalContext{
		exports: core.ObjectValue(core.HostField{Key: "__std_ready", Value: core.BoolValue(true)}),
		globals: make(map[string]core.HostValue),
	}
	res, err := boot.DirectFunc(ctx, nil)
	if err != nil {
		t.Fatalf("__std_boot failed: %v", err)
	}
	if res.Kind != core.KindUndefined {
		t.Fatalf("__std_boot should return undefined, got %+v", res)
	}
	if len(ctx.evaluated) != 1 || ctx.evaluated[0].Name != "std:library" || ctx.evaluated[0].Source != librarySource {
		t.Fatalf("__std_boot should evaluate the library module, got %+v", ctx.evaluated)
	}
	if v, ok := ctx.globals["__std_ready"]; !ok || v.Kind != core.KindBool || !v.Bool {
		t.Fatalf("__std_ready global not installed: %+v", ctx.globals)
	}
}

func TestEnvGet(t *testing.T) {
	host := DefaultHost().WithEnv(map[string]string{"TOKEN": "s3cret", "NAME": "ps"})
	s, err := WithParts(host, []Part{PartEnv})
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	env, ok := stdNamespace(t, s).Field("env")
	if !ok {
		t.Fatalf("env namespace missing")
	}
	get, ok := env.Field("get")
	if !ok || get.CallFn == nil {
		t.Fatalf("env.get missing")
	}
	call := func(args ...core.HostValue) core.HostValue {
		t.Helper()
		v, err := get.CallFn(args, &core.CallContext{})
		if err != nil {
			t.Fatalf("env.get failed: %v", err)
		}
		return v
	}

	if v := call(core.StringValue("MISSING")); v.Kind != core.KindUndefined {
		t.Fatalf("missing key should be undefined, got %+v", v)
	}
	if v := call(); v.Kind != core.KindUndefined {
		t.Fatalf("no argument should be undefined, got %+v", v)
	}
	if v := call(core.StringValue("NAME")); v.Kind != core.KindString || v.Str != "ps" {
		t.Fatalf("NAME = %+v, want \"ps\"", v)
	}
	notSecret := core.ObjectValue(core.HostField{Key: "secret", Value: core.BoolValue(false)})
	if v := call(core.StringValue("TOKEN"), notSecret); v.Str != "s3cret" {
		t.Fatalf("{secret:false} should return the plain value, got %q", v.Str)
	}
	if v := call(core.StringValue("MISSING"), core.ObjectValue(core.HostField{Key: "secret", Value: core.BoolValue(true)})); v.Kind != core.KindUndefined {
		t.Fatalf("missing secret should be undefined, got %+v", v)
	}

	sealed := call(core.StringValue("TOKEN"), core.ObjectValue(core.HostField{Key: "secret", Value: core.BoolValue(true)}))
	if sealed.Kind != core.KindString || sealed.Str == "" || strings.Contains(sealed.Str, "s3cret") {
		t.Fatalf("expected a sealed handle, got %+v", sealed)
	}
	revealed, err := s.Host().Secrets.Reveal([]byte(sealed.Str))
	if err != nil {
		t.Fatalf("Reveal failed: %v", err)
	}
	if string(revealed.Bytes) != "s3cret" {
		t.Fatalf("revealed %q, want s3cret", revealed.Bytes)
	}
}

// stdBoot returns the __std_boot direct function of s.
func stdBoot(t *testing.T, s *Std) core.HostValue {
	t.Helper()
	for _, g := range s.Globals() {
		if g.Name == "__std_boot" && g.Value.Kind == core.KindDirectFunction && g.Value.DirectFunc != nil {
			return g.Value
		}
	}
	t.Fatalf("__std_boot missing or not a direct function")
	return core.Undefined()
}

func TestStdBootErrorPropagation(t *testing.T) {
	s, err := WithParts(DefaultHost(), nil)
	if err != nil {
		t.Fatalf("WithParts failed: %v", err)
	}
	boot := stdBoot(t, s)
	exports := core.ObjectValue(core.HostField{Key: "__std_ready", Value: core.BoolValue(true)})

	evalErr := errors.New("eval failed")
	getErr := errors.New("get failed")
	setErr := errors.New("set failed")
	cases := []struct {
		name string
		ctx  *fakeEvalContext
		want error
	}{
		{"EvalCompiled", &fakeEvalContext{exports: exports, globals: map[string]core.HostValue{}, evalErr: evalErr}, evalErr},
		{"Get", &fakeEvalContext{exports: exports, globals: map[string]core.HostValue{}, getErr: getErr}, getErr},
		{"SetGlobal", &fakeEvalContext{exports: exports, globals: map[string]core.HostValue{}, setGlobalErr: setErr}, setErr},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := boot.DirectFunc(tc.ctx, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("__std_boot error = %v, want %v", err, tc.want)
			}
			if res.Kind != core.KindUndefined {
				t.Fatalf("__std_boot should return undefined on error, got %+v", res)
			}
			if len(tc.ctx.globals) != 0 {
				t.Fatalf("no globals should be installed on error, got %+v", tc.ctx.globals)
			}
		})
	}
}

// failingModuleEngine delegates to Engine but fails to compile the module named failName.
type failingModuleEngine struct {
	core.Engine
	failName string
	message  string
}

func (e *failingModuleEngine) CompileModule(source string, name string) (core.CompiledModule, *core.Diagnostic) {
	if name == e.failName {
		return core.CompiledModule{}, &core.Diagnostic{Kind: core.DiagnosticSyntax, Message: e.message}
	}
	return e.Engine.CompileModule(source, name)
}

// installEngine makes eng the default engine until the test ends.
func installEngine(t *testing.T, eng core.Engine) {
	t.Helper()
	prev := core.SetDefaultEngine(eng)
	t.Cleanup(func() { core.SetDefaultEngine(prev) })
}

// reset forgets the compiled library module so the next get compiles it again.
func (c *libraryCache) reset() {
	*c = libraryCache{}
}

// resetLibraryModule clears the process-wide library module cache now and again when the
// test ends, so a failure cached by the test never reaches another test.
func resetLibraryModule(t *testing.T) {
	t.Helper()
	reset := func() {
		library.reset()
	}
	reset()
	t.Cleanup(reset)
}

func TestWithPartsCompileModuleError(t *testing.T) {
	installEngine(t, &failingModuleEngine{Engine: core.DefaultEngine(), failName: "std:parts", message: "parts broken"})

	s, err := WithParts(DefaultHost(), []Part{PartEnv})
	if s != nil {
		t.Fatalf("expected no Std on error, got %+v", s)
	}
	var stdErr *StdError
	if !errors.As(err, &stdErr) || stdErr.Kind != ErrSource || stdErr.Message != "parts broken" {
		t.Fatalf("expected ErrSource StdError, got %v", err)
	}
	if got, want := err.Error(), "the standard library's JavaScript doesn't compile: parts broken"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestLibraryModuleCompileFailure(t *testing.T) {
	fail := &failingModuleEngine{Engine: core.DefaultEngine(), failName: "std:library", message: "library broken"}

	// The helper reports the diagnostic's message, and compiles cleanly with the real engine.
	if mod, msg := compileLibraryModule(core.NewRuntime().WithEngine(fail)); msg != "library broken" || mod.Name != "" {
		t.Fatalf("compileLibraryModule(failing) = (%+v, %q), want library broken", mod, msg)
	}
	if mod, msg := compileLibraryModule(core.NewRuntime()); msg != "" || mod.Name != "std:library" || mod.Source != librarySource {
		t.Fatalf("compileLibraryModule(default) = (%+v, %q)", mod, msg)
	}

	// libraryModule caches the failure and every later call reports it, as does WithParts.
	resetLibraryModule(t)
	installEngine(t, fail)
	for i := 0; i < 2; i++ {
		_, err := libraryModule()
		var stdErr *StdError
		if !errors.As(err, &stdErr) || stdErr.Kind != ErrSource || stdErr.Message != "library broken" {
			t.Fatalf("libraryModule call %d = %v, want ErrSource library broken", i, err)
		}
	}
	if s, err := WithParts(DefaultHost(), nil); s != nil || err == nil || !strings.Contains(err.Error(), "library broken") {
		t.Fatalf("WithParts = (%v, %v), want library error", s, err)
	}
}

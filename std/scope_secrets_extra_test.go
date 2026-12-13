package std

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretsEncodedAndErrors(t *testing.T) {
	// Exercise Encoded with JSON, Form, and URL encodings plus invalid UTF-8 in JSON.
	got, err := Encoded([]byte("a b&\"c"), []Encoding{EncodingJSON})
	if err != nil || !strings.Contains(string(got), "\\\"") {
		t.Fatalf("Encoded JSON = (%q, %v)", got, err)
	}
	got, err = Encoded([]byte("a b+c"), []Encoding{EncodingForm})
	if err != nil || string(got) != "a+b%2Bc" {
		t.Fatalf("Encoded Form = (%q, %v)", got, err)
	}
	got, err = Encoded([]byte("a b/c"), []Encoding{EncodingURL})
	if err != nil || string(got) != "a%20b%2Fc" {
		t.Fatalf("Encoded URL = (%q, %v)", got, err)
	}
	if _, err := Encoded([]byte{0xff, 0xfe}, []Encoding{EncodingJSON}); err == nil {
		t.Fatal("expected SecretNotText error for non-UTF8 in JSON")
	} else if !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("unexpected error text: %v", err)
	}

	// Verify unknown-handle SecretError formatting.
	uErr := &SecretError{Kind: SecretUnknown, Handle: "sec_1"}
	if !strings.Contains(uErr.Error(), "sec_1") {
		t.Fatalf("unexpected SecretError: %v", uErr)
	}
}

func TestScopeIPv6PrivateAndSymlinks(t *testing.T) {
	// Exercise IPv6 private/reserved ranges: NAT64, 6to4, Teredo, discard-only, IPv4-translated.
	scope := ScopedHttp().DenyPrivateIPs(true)
	privateAddrs := []string{
		"64:ff9b::10.0.0.1",
		"64:ff9b:1::1",
		"2002:0a00:0001::1",
		"2001::1",
		"100::1",
		"::ffff:0:127.0.0.1",
		"fc00::1",
		"fe80::1",
	}
	for _, s := range privateAddrs {
		ip := netip.MustParseAddr(s)
		if err := scope.CheckIP(ip); err == nil {
			t.Fatalf("expected private IPv6 %s to be denied", s)
		}
	}
	if err := scope.CheckIP(netip.MustParseAddr("2606:4700:4700::1111")); err != nil {
		t.Fatalf("expected public IPv6 allowed, got %v", err)
	}

	// Exercise ScopeDigest with restricted FS and HTTP scopes.
	root := t.TempDir()
	fsScope := RootsFs(root)
	httpScope := ScopedHttp().AllowHosts("example.com").DenyPrivateIPs(true)
	d1 := ScopeDigest([]string{"fs"}, fsScope, httpScope, []string{"K"}, "v1")
	d2 := ScopeDigest(nil, UnrestrictedFs(), UnrestrictedHttp(), nil, "v1")
	if d1 == d2 {
		t.Fatal("expected distinct ScopeDigest values for restricted vs unrestricted scopes")
	}

	// Exercise symlink escape rejection inside FsScope.
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Skip("symlink unavailable")
	}
	if _, err := fsScope.ResolveRead(root, linkPath); err == nil {
		t.Fatal("expected symlink escape outside root to be denied")
	}
}

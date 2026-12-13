package web

import (
	"errors"
	"testing"
)

func TestParseURLComponents(t *testing.T) {
	type parts struct {
		href, origin, username, password, host, hostname, port, pathname, search, hash string
	}
	for _, tc := range []struct {
		name string
		in   string
		want parts
	}{
		{"userinfo percent-encoding uses last @", "http://us er:p@ss@h/",
			parts{"http://us%20er:p%40ss@h/", "http://h", "us%20er", "p%40ss", "h", "h", "", "/", "", ""}},
		{"userinfo set encodes delimiters", "http://a;b=c[d]:x|y^z@h/",
			parts{"http://a%3Bb%3Dc%5Bd%5D:x%7Cy%5Ez@h/", "http://h", "a%3Bb%3Dc%5Bd%5D", "x%7Cy%5Ez", "h", "h", "", "/", "", ""}},
		{"path, special query and fragment encoding", "https://h/a b/{x}?q='\"<#f\x60<",
			parts{"https://h/a%20b/%7Bx%7D?q=%27%22%3C#f%60%3C", "https://h", "", "", "h", "h", "", "/a%20b/%7Bx%7D", "?q=%27%22%3C", "#f%60%3C"}},
		{"existing escapes are preserved", "http://h/%41%zz?%20#%3C",
			parts{"http://h/%41%zz?%20#%3C", "http://h", "", "", "h", "h", "", "/%41%zz", "?%20", "#%3C"}},
		{"non-ASCII path is UTF-8 encoded", "http://h/\u00e9",
			parts{"http://h/%C3%A9", "http://h", "", "", "h", "h", "", "/%C3%A9", "", ""}},
		{"non-special query keeps apostrophe", "foo://h/p?q='",
			parts{"foo://h/p?q='", "null", "", "", "h", "h", "", "/p", "?q='", ""}},
		{"http default port stripped", "http://h:80/",
			parts{"http://h/", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"wss default port stripped", "wss://h:443",
			parts{"wss://h/", "wss://h", "", "", "h", "h", "", "/", "", ""}},
		{"ftp default port stripped", "ftp://h:21/x",
			parts{"ftp://h/x", "ftp://h", "", "", "h", "h", "", "/x", "", ""}},
		{"leading zeros normalize then strip default", "https://h:00443/",
			parts{"https://h/", "https://h", "", "", "h", "h", "", "/", "", ""}},
		{"other scheme's default port kept", "http://h:443/",
			parts{"http://h:443/", "http://h:443", "", "", "h:443", "h", "443", "/", "", ""}},
		{"non-special scheme keeps port 80", "foo://h:80/",
			parts{"foo://h:80/", "null", "", "", "h:80", "h", "80", "/", "", ""}},
		{"port 0 is valid", "http://h:0/",
			parts{"http://h:0/", "http://h:0", "", "", "h:0", "h", "0", "/", "", ""}},
		{"empty port is ignored", "http://h:/",
			parts{"http://h/", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"special host lowercased and percent-decoded", "HTTP://EX%41mple.COM/",
			parts{"http://example.com/", "http://example.com", "", "", "example.com", "example.com", "", "/", "", ""}},
		{"non-special opaque host keeps case", "foo://Host/p",
			parts{"foo://Host/p", "null", "", "", "Host", "Host", "", "/p", "", ""}},
		{"backslashes and extra slashes in special scheme", "http:\\\\\\h\\a",
			parts{"http://h/a", "http://h", "", "", "h", "h", "", "/a", "", ""}},
		{"dot segments incl. encoded forms", "http://h/a/./b/../%2e%2E/c/.",
			parts{"http://h/c/", "http://h", "", "", "h", "h", "", "/c/", "", ""}},
		{"dot-dot above root clamps", "http://h/../../x/..",
			parts{"http://h/", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"opaque mailto path", "mailto:A B@x.com?s=1#h",
			parts{"mailto:A B@x.com?s=1#h", "null", "", "", "", "", "", "A B@x.com", "?s=1", "#h"}},
		{"opaque path encodes controls", "javascript:a\x7fb",
			parts{"javascript:a%7Fb", "null", "", "", "", "", "", "a%7Fb", "", ""}},
		{"non-special path-only URL", "foo:/a/../b",
			parts{"foo:/b", "null", "", "", "", "", "", "/b", "", ""}},
		{"non-special empty authority", "foo://",
			parts{"foo://", "null", "", "", "", "", "", "", "", ""}},
		{"empty host with double-slash path", "foo:////x",
			parts{"foo:////x", "null", "", "", "", "", "", "//x", "", ""}},
		{"hostless path starting with // is guarded", "foo:/.//x",
			parts{"foo:/.//x", "null", "", "", "", "", "", "//x", "", ""}},
		{"empty query and fragment are kept in href only", "http://h/?#",
			parts{"http://h/?#", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"surrounding controls trimmed, tabs/newlines removed", " \x01http://h/a\tb\nc\r ",
			parts{"http://h/abc", "http://h", "", "", "h", "h", "", "/abc", "", ""}},
		{"scheme with digits, plus, dash and dot", "A1+-.b:x",
			parts{"a1+-.b:x", "null", "", "", "", "", "", "x", "", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mustParseURL(t, tc.in)
			got := parts{p.Href(), p.Origin(), p.Username(), p.Password(), p.Host(), p.Hostname(), p.Port(), p.Pathname(), p.Search(), p.Hash()}
			if got != tc.want {
				t.Errorf("ParseURL(%q)\n got %+v\nwant %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseURLIPv6Serialization(t *testing.T) {
	for _, tc := range []struct{ in, host string }{
		{"http://[1:0:0:2:0:0:0:3]/", "[1:0:0:2::3]"},      // longest zero run wins
		{"http://[1:0:0:2:0:0:3:4]/", "[1::2:0:0:3:4]"},    // first of equal runs wins
		{"http://[1:2:3:4:5:6:7:0]/", "[1:2:3:4:5:6:7:0]"}, // a single zero piece is not compressed
		{"http://[0:0:0:0:0:0:0:0]/", "[::]"},
		{"http://[ABCD:EF::1]/", "[abcd:ef::1]"},
		{"http://[0001:0db8::0001]:81/", "[1:db8::1]:81"},
		{"foo://[::1]/", "[::1]"},
	} {
		if got := mustParseURL(t, tc.in).Host(); got != tc.host {
			t.Errorf("ParseURL(%q).Host() = %q, want %q", tc.in, got, tc.host)
		}
	}
}

func TestParseURLInvalid(t *testing.T) {
	for _, tc := range []struct {
		in      string
		wantErr error
	}{
		{"", errInvalidScheme},
		{"no-scheme", errInvalidScheme},
		{"1http://h/", errInvalidScheme},
		{"ht tp://h/", errInvalidScheme},
		{":foo", errInvalidScheme},
		{"http://", errInvalidHost},
		{"http:///", errInvalidHost},
		{"http://a b/", errInvalidHost},
		{"http://h%25/", errInvalidHost}, // decodes to forbidden '%'
		{"http://%ff/", errInvalidHost},  // decodes to invalid UTF-8
		{"http://h%00/", errInvalidHost}, // decodes to NUL
		{"http://h^/", errInvalidHost},
		{"foo://a b/", errInvalidHost},
		{"foo://a<b/", errInvalidHost},
		{"foo://u@/", errInvalidHost}, // credentials without a host
		{"foo://:5/", errInvalidHost}, // port without a host
		{"http://[::1/", errInvalidHost},
		{"http://[1.2.3.4]/", errInvalidHost},
		{"http://h:65536/", errInvalidPort},
		{"http://h:8a/", errInvalidPort}, // the parser requires digits only
		{"http://h:-1/", errInvalidPort},
		{"http://h:99999999999999999999/", errInvalidPort},
	} {
		if _, err := ParseURL(tc.in, ""); !errors.Is(err, tc.wantErr) {
			t.Errorf("ParseURL(%q) error = %v, want %v", tc.in, err, tc.wantErr)
		}
	}
}

func TestParseURLResolve(t *testing.T) {
	const base = "http://u:p@h:81/a/b?q#f"
	for _, tc := range []struct {
		base, in, want string
		wantErr        error
	}{
		{base, "", "http://u:p@h:81/a/b?q", nil},
		{base, "?x", "http://u:p@h:81/a/b?x", nil},
		{base, "#g", "http://u:p@h:81/a/b?q#g", nil},
		{base, "c", "http://u:p@h:81/a/c", nil},
		{base, "c d?e f#g h", "http://u:p@h:81/a/c%20d?e%20f#g%20h", nil},
		{base, "/c", "http://u:p@h:81/c", nil},
		{base, "../../../x", "http://u:p@h:81/x", nil},
		{base, "./", "http://u:p@h:81/a/", nil},
		{base, "\\c\\d", "http://u:p@h:81/c/d", nil},
		{base, "//other/x", "http://other/x", nil},
		{base, "\\\\other\\x", "http://other/x", nil},
		{base, "///other", "http://other/", nil},
		{base, "http:c", "http://u:p@h:81/a/c", nil}, // same special scheme stays relative
		{base, "HTTP:/c", "http://u:p@h:81/c", nil},
		{base, "http://x/", "http://x/", nil},
		{base, "http:\\\\x", "http://x/", nil},
		{base, "https:c", "https://c/", nil}, // a different scheme parses as absolute
		{base, "foo:bar", "foo:bar", nil},
		{base, "//", "", errInvalidHost},
		{base, "//h:x", "", errInvalidPort},
		{"foo://h/a/b", "c", "foo://h/a/c", nil},
		{"foo://h/a/b", "\\c", "foo://h/a/\\c", nil}, // backslash is not a separator
		{"foo://h/a/b", "//o/p", "foo://o/p", nil},
		{"foo://h/a/b", "foo:c", "foo:c", nil}, // a non-special scheme never stays relative
		{"foo://h", "x", "foo://h/x", nil},     // an empty base path resolves from the root
		{"mailto:x@y", "#frag", "mailto:x@y#frag", nil},
		{"mailto:x@y#old", "#a b", "mailto:x@y#a%20b", nil},
		{"mailto:x@y", "rel", "", errOpaqueBase},
		{"mailto:x@y", "?q", "", errOpaqueBase},
		{"not a base", "x", "", errInvalidScheme},
	} {
		got, err := ParseURL(tc.in, tc.base)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseURL(%q, %q) error = %v, want %v", tc.in, tc.base, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseURL(%q, %q) failed: %v", tc.in, tc.base, err)
			continue
		}
		if got.Href() != tc.want {
			t.Errorf("ParseURL(%q, %q) = %q, want %q", tc.in, tc.base, got.Href(), tc.want)
		}
	}
}

func TestPortAndHostSplitHelpers(t *testing.T) {
	for _, tc := range []struct {
		in               string
		strict, lead     int
		strictOK, leadOK bool
	}{
		{"", 0, 0, false, false},
		{"0", 0, 0, true, true},
		{"65535", 65535, 65535, true, true},
		{"65536", 0, 0, false, false},
		{"0000080", 80, 80, true, true},
		{"12ab", 0, 12, false, true},
		{"ab12", 0, 0, false, false},
		{"99999999999999999999", 0, 0, false, false},
	} {
		if n, ok := parsePort(tc.in); n != tc.strict || ok != tc.strictOK {
			t.Errorf("parsePort(%q) = (%d, %v), want (%d, %v)", tc.in, n, ok, tc.strict, tc.strictOK)
		}
		if n, ok := leadingPort(tc.in); n != tc.lead || ok != tc.leadOK {
			t.Errorf("leadingPort(%q) = (%d, %v), want (%d, %v)", tc.in, n, ok, tc.lead, tc.leadOK)
		}
	}
	for _, tc := range []struct{ in, host, port string }{
		{"h", "h", ""},
		{"h:1", "h", "1"},
		{"h:1:2", "h", "1:2"},
		{"[::1]:8", "[::1]", "8"},
		{"[::1]", "[::1]", ""},
		{"[::1", "[", ":1"},
	} {
		if h, p := splitHostPort(tc.in); h != tc.host || p != tc.port {
			t.Errorf("splitHostPort(%q) = (%q, %q), want (%q, %q)", tc.in, h, p, tc.host, tc.port)
		}
	}
}

// ---------------------------------------------------------------------------
// 2. URLSearchParams and Headers argument validation.
// ---------------------------------------------------------------------------

func TestCompareUTF16AndSort(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"a", "a", 0},
		{"a", "b", -1},
		{"b", "a", 1},
		{"a", "ab", -1},
		{"ab", "a", 1},
		{"Z", "a", -1},
		// U+FFFF (BMP) vs U+1F600 (surrogates D83D DE00): code unit order puts the astral one first,
		// even though its code point is larger.
		{"\uFFFF", "\U0001F600", 1},
		{"\U0001F600", "\uFFFF", -1},
		{"\uE000", "\U00010000", 1},
		{"\uD7FF", "\U00010000", -1},
		{"\U00010000", "\U0010FFFF", -1},
		{"\U0001F600", "\U0001F601", -1},
		{"\U0001F600x", "\U0001F600", 1},
	} {
		if got := compareUTF16(tc.a, tc.b); got != tc.want {
			t.Errorf("compareUTF16(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

}

func TestCompareUTF16ZeroAllocAndSurrogates(t *testing.T) {
	// U+1F600 encodes as [0xD83D, 0xDE00], which sorts before U+FF00 in UTF-16 order.
	if compareUTF16("\U0001F600", "\uFF00") >= 0 {
		t.Fatal("expected U+1F600 < U+FF00 in UTF-16 code unit order")
	}
	if compareUTF16("\uFF00", "\U0001F600") <= 0 {
		t.Fatal("expected U+FF00 > U+1F600 in UTF-16 code unit order")
	}
	if compareUTF16("abc\U0001F600", "abc\U0001F601") >= 0 {
		t.Fatal("expected U+1F600 < U+1F601 in UTF-16 code unit order")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = compareUTF16("prefix-\U0001F600-a", "prefix-\U0001F600-b")
	}); allocs != 0 {
		t.Fatalf("compareUTF16 allocated %.1f times, want 0", allocs)
	}
}
func mustParseURL(t *testing.T, raw string) *ParsedURL {
	// Parse raw URL and fail the test immediately on error.
	t.Helper()
	p, err := ParseURL(raw, "")
	if err != nil {
		t.Fatalf("ParseURL(%q) failed: %v", raw, err)
	}
	return p
}

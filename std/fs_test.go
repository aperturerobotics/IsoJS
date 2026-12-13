package std

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

// newFsNamespace returns an unrestricted fs namespace rooted at a fresh temp dir.
func newFsNamespace(t *testing.T) (core.HostValue, string, *MemorySecrets) {
	t.Helper()
	dir := t.TempDir()
	secrets := NewMemorySecrets()
	return FsNamespace(dir, secrets, UnrestrictedFs()), dir, secrets
}

func mustWriteFile(t *testing.T, path string, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func str(s string) core.HostValue { return core.StringValue(s) }

func expectThrown(t *testing.T, err error, kind string, contains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", kind)
	}
	gotKind, msg := thrownKind(t, err)
	if gotKind != kind {
		t.Fatalf("error kind = %q (%s), want %q", gotKind, msg, kind)
	}
	if contains != "" && !strings.Contains(msg, contains) {
		t.Fatalf("error message %q does not contain %q", msg, contains)
	}
}

func TestFsReadEncodings(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	mustWriteFile(t, filepath.Join(dir, "a.txt"), "héllo")

	// Without an encoding, read returns raw bytes.
	v, err := callNs(t, ns, "read", str("a.txt"))
	if err != nil || v.Kind != core.KindBytes || string(v.Bytes) != "héllo" {
		t.Fatalf("raw read = %+v, %v", v, err)
	}

	// Encoding as a bare string or an options field, in both spellings.
	for _, opt := range []core.HostValue{
		str("utf8"),
		str("utf-8"),
		objectOf(fieldPair("encoding", str("utf8"))),
		objectOf(fieldPair("encoding", str("utf-8"))),
	} {
		v, err := callNs(t, ns, "read", str("a.txt"), opt)
		if err != nil || v.Kind != core.KindString || v.Str != "héllo" {
			t.Fatalf("utf8 read with %+v = %+v, %v", opt, v, err)
		}
	}

	// Absolute paths are honored as well.
	v, err = callNs(t, ns, "read", str(filepath.Join(dir, "a.txt")), str("utf8"))
	if err != nil || v.Str != "héllo" {
		t.Fatalf("absolute read = %+v, %v", v, err)
	}
}

func TestFsReadInvalidUTF8IsLossy(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	if err := os.WriteFile(filepath.Join(dir, "bad.bin"), []byte{'a', 0xff, 0xfe, 'b'}, 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := callNs(t, ns, "read", str("bad.bin"), str("utf8"))
	if err != nil {
		t.Fatal(err)
	}
	if v.Str != "a\uFFFD\uFFFDb" {
		t.Fatalf("lossy read = %q", v.Str)
	}
	raw, err := callNs(t, ns, "read", str("bad.bin"))
	if err != nil || string(raw.Bytes) != "a\xff\xfeb" {
		t.Fatalf("raw read of invalid UTF-8 = %q, %v", raw.Bytes, err)
	}
}

func TestFsReadUnsupportedEncoding(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	mustWriteFile(t, filepath.Join(dir, "a.txt"), "x")
	_, err := callNs(t, ns, "read", str("a.txt"), str("latin1"))
	expectThrown(t, err, "TypeError", "latin1")
	_, err = callNs(t, ns, "read", str("a.txt"), objectOf(fieldPair("encoding", str("base64"))))
	expectThrown(t, err, "TypeError", "base64")
}

func TestFsReadMissing(t *testing.T) {
	ns, _, _ := newFsNamespace(t)
	_, err := callNs(t, ns, "read", str("nope.txt"))
	expectThrown(t, err, "NotFound", "nope.txt")
}

func TestFsReadSecret(t *testing.T) {
	ns, dir, secrets := newFsNamespace(t)
	mustWriteFile(t, filepath.Join(dir, "token"), "s3cr3t-value")
	v, err := callNs(t, ns, "read", str("token"), objectOf(fieldPair("secret", core.BoolValue(true))))
	if err != nil || v.Kind != core.KindString {
		t.Fatalf("secret read = %+v, %v", v, err)
	}
	if strings.Contains(v.Str, "s3cr3t") || !strings.HasPrefix(v.Str, "__secret_") {
		t.Fatalf("secret read returned plaintext or non-handle: %q", v.Str)
	}
	rev, err := secrets.Reveal([]byte(v.Str))
	if err != nil || string(rev.Bytes) != "s3cr3t-value" {
		t.Fatalf("revealed = %q, %v", rev.Bytes, err)
	}
}

func TestFsWriteAtomic(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	target := filepath.Join(dir, "out.txt")

	v, err := callNs(t, ns, "write", str("out.txt"), str("first"))
	if err != nil || v.Kind != core.KindUndefined {
		t.Fatalf("write = %+v, %v", v, err)
	}
	if got, _ := os.ReadFile(target); string(got) != "first" {
		t.Fatalf("content = %q", got)
	}

	// Overwrite with bytes; the file is replaced whole and no temp files linger.
	if _, err := callNs(t, ns, "write", str("out.txt"), core.BytesValue([]byte{0, 1, 2})); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "\x00\x01\x02" {
		t.Fatalf("content = %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "out.txt" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected only out.txt after atomic writes, got %v", names)
	}

	// Writing through the namespace then reading back round-trips.
	if _, err := callNs(t, ns, "write", str("rt.txt"), str("round trip")); err != nil {
		t.Fatal(err)
	}
	if v, err := callNs(t, ns, "read", str("rt.txt"), str("utf8")); err != nil || v.Str != "round trip" {
		t.Fatalf("round trip = %+v, %v", v, err)
	}
}

func TestFsWriteCreatesParents(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	if _, err := callNs(t, ns, "write", str("a/b/c/deep.txt"), str("deep")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "a", "b", "c", "deep.txt"))
	if err != nil || string(got) != "deep" {
		t.Fatalf("nested write = %q, %v", got, err)
	}
}

func TestFsWriteMode(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	opts := objectOf(fieldPair("mode", core.NumberValue(0o600)))
	if _, err := callNs(t, ns, "write", str("m.txt"), str("x"), opts); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "m.txt"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}

	// A restricted scope masks special bits such as setuid down to 0o777.
	root := t.TempDir()
	scoped := FsNamespace(root, NewMemorySecrets(), RootsFs(root))
	opts = objectOf(fieldPair("mode", core.NumberValue(0o4750)))
	if _, err := callNs(t, scoped, "write", str("s.txt"), str("x"), opts); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(filepath.Join(root, "s.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSetuid != 0 || info.Mode().Perm() != 0o750 {
		t.Fatalf("scoped mode = %v, want -rwxr-x--- without setuid", info.Mode())
	}
}

func TestFsWriteRevealsSecret(t *testing.T) {
	ns, dir, secrets := newFsNamespace(t)
	handle := secrets.Seal([]byte("hunter2"))
	if _, err := callNs(t, ns, "write", str("cfg"), str("password="+handle+"\n")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "cfg"))
	if err != nil || string(got) != "password=hunter2\n" {
		t.Fatalf("revealed write = %q, %v", got, err)
	}

	// An unknown handle is rejected before touching disk.
	bad := strings.Replace(handle, "_0__", "_77__", 1)
	_, err = callNs(t, ns, "write", str("bad"), str(bad))
	expectThrown(t, err, "TypeError", "")
	if _, statErr := os.Stat(filepath.Join(dir, "bad")); !os.IsNotExist(statErr) {
		t.Fatalf("file should not exist after rejected write: %v", statErr)
	}
}

func TestFsWriteRejectsNonBytes(t *testing.T) {
	ns, _, _ := newFsNamespace(t)
	for _, data := range []core.HostValue{core.NumberValue(1), core.BoolValue(true), core.Null(), objectOf()} {
		_, err := callNs(t, ns, "write", str("x"), data)
		expectThrown(t, err, "TypeError", "fs.write")
	}
	_, err := callNs(t, ns, "write", str("x"))
	expectThrown(t, err, "TypeError", "fs.write")
}

func TestFsList(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	mustWriteFile(t, filepath.Join(dir, "b.txt"), "b")
	mustWriteFile(t, filepath.Join(dir, "a.txt"), "a")
	if err := os.Mkdir(filepath.Join(dir, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a.txt", filepath.Join(dir, "0link")); err != nil {
		t.Fatal(err)
	}

	v, err := callNs(t, ns, "list", str("."))
	if err != nil || v.Kind != core.KindArray {
		t.Fatalf("list = %+v, %v", v, err)
	}
	want := [][2]string{{"0link", "symlink"}, {"a.txt", "file"}, {"b.txt", "file"}, {"c", "directory"}}
	if len(v.Array) != len(want) {
		t.Fatalf("list len = %d, want %d: %+v", len(v.Array), len(want), v.Array)
	}
	for i, w := range want {
		name, _ := v.Array[i].Field("name")
		kind, _ := v.Array[i].Field("type")
		if name.Str != w[0] || kind.Str != w[1] {
			t.Fatalf("entry %d = %s/%s, want %s/%s", i, name.Str, kind.Str, w[0], w[1])
		}
	}

	empty, err := callNs(t, ns, "list", str("c"))
	if err != nil || len(empty.Array) != 0 {
		t.Fatalf("empty list = %+v, %v", empty, err)
	}

	_, err = callNs(t, ns, "list", str("missing"))
	expectThrown(t, err, "NotFound", "fs.list")
}

func TestFsStat(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	mustWriteFile(t, filepath.Join(dir, "f.txt"), "12345")
	if err := os.Chmod(filepath.Join(dir, "f.txt"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("f.txt", filepath.Join(dir, "l")); err != nil {
		t.Fatal(err)
	}

	field := func(v core.HostValue, key string) core.HostValue {
		t.Helper()
		f, ok := v.Field(key)
		if !ok {
			t.Fatalf("missing field %q in %+v", key, v)
		}
		return f
	}

	f, err := callNs(t, ns, "stat", str("f.txt"))
	if err != nil || f.Kind != core.KindObject {
		t.Fatalf("stat file = %+v, %v", f, err)
	}
	info, _ := os.Stat(filepath.Join(dir, "f.txt"))
	if field(f, "type").Str != "file" || field(f, "size").Number != 5 || field(f, "mode").Number != 0o640 {
		t.Fatalf("unexpected file stat %+v", f)
	}
	if field(f, "mtimeMs").Number != float64(info.ModTime().UnixMilli()) {
		t.Fatalf("mtimeMs = %v, want %v", field(f, "mtimeMs").Number, info.ModTime().UnixMilli())
	}

	d, err := callNs(t, ns, "stat", str("d"))
	if err != nil || field(d, "type").Str != "directory" || field(d, "mode").Number != 0o755 {
		t.Fatalf("stat dir = %+v, %v", d, err)
	}

	// stat does not follow symlinks.
	l, err := callNs(t, ns, "stat", str("l"))
	if err != nil || field(l, "type").Str != "symlink" {
		t.Fatalf("stat symlink = %+v, %v", l, err)
	}

	m, err := callNs(t, ns, "stat", str("missing"))
	if err != nil || m.Kind != core.KindNull {
		t.Fatalf("stat missing = %+v, %v", m, err)
	}
}

func TestFsRemove(t *testing.T) {
	ns, dir, _ := newFsNamespace(t)
	exists := func(rel string) bool {
		_, err := os.Lstat(filepath.Join(dir, rel))
		return err == nil
	}

	mustWriteFile(t, filepath.Join(dir, "f.txt"), "x")
	if v, err := callNs(t, ns, "remove", str("f.txt")); err != nil || v.Kind != core.KindBool || !v.Bool {
		t.Fatalf("remove file = %+v, %v", v, err)
	}
	if exists("f.txt") {
		t.Fatal("file still exists")
	}

	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if v, err := callNs(t, ns, "remove", str("empty")); err != nil || !v.Bool {
		t.Fatalf("remove empty dir = %+v, %v", v, err)
	}
	if exists("empty") {
		t.Fatal("empty dir still exists")
	}

	mustWriteFile(t, filepath.Join(dir, "full", "sub", "x.txt"), "x")
	_, err := callNs(t, ns, "remove", str("full"))
	expectThrown(t, err, "Error", "fs.remove")
	if !exists("full/sub/x.txt") {
		t.Fatal("non-recursive remove must not delete contents")
	}
	_, err = callNs(t, ns, "remove", str("full"), objectOf(fieldPair("recursive", core.BoolValue(false))))
	expectThrown(t, err, "Error", "fs.remove")

	v, err := callNs(t, ns, "remove", str("full"), objectOf(fieldPair("recursive", core.BoolValue(true))))
	if err != nil || !v.Bool {
		t.Fatalf("recursive remove = %+v, %v", v, err)
	}
	if exists("full") {
		t.Fatal("recursive remove left the directory")
	}

	// Removing a symlink removes the link, never its target.
	mustWriteFile(t, filepath.Join(dir, "target.txt"), "keep")
	if err := os.Symlink("target.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if v, err := callNs(t, ns, "remove", str("link")); err != nil || !v.Bool {
		t.Fatalf("remove symlink = %+v, %v", v, err)
	}
	if exists("link") || !exists("target.txt") {
		t.Fatal("symlink removal touched the wrong path")
	}

	v, err = callNs(t, ns, "remove", str("missing"))
	if err != nil || v.Kind != core.KindBool || v.Bool {
		t.Fatalf("remove missing = %+v, %v", v, err)
	}
}

func TestFsPathValidation(t *testing.T) {
	ns, _, _ := newFsNamespace(t)
	for _, name := range []string{"read", "write", "list", "stat", "remove"} {
		for _, path := range []core.HostValue{str(""), core.NumberValue(1), core.Null()} {
			_, err := callNs(t, ns, name, path, str("data"))
			expectThrown(t, err, "TypeError", "path")
		}
		_, err := callNs(t, ns, name)
		expectThrown(t, err, "TypeError", "path")
	}
}

func TestFsRootsScopeDenials(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	mustWriteFile(t, filepath.Join(root, "inside.txt"), "in")
	mustWriteFile(t, filepath.Join(outside, "secret.txt"), "out")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	ns := FsNamespace(root, NewMemorySecrets(), RootsFs(root))

	// Paths inside the root work normally.
	if v, err := callNs(t, ns, "read", str("inside.txt"), str("utf8")); err != nil || v.Str != "in" {
		t.Fatalf("inside read = %+v, %v", v, err)
	}
	if _, err := callNs(t, ns, "write", str("sub/new.txt"), str("ok")); err != nil {
		t.Fatalf("inside write: %v", err)
	}

	denied := []struct {
		fn   string
		args []core.HostValue
	}{
		{"read", []core.HostValue{str("../outside/secret.txt")}},
		{"read", []core.HostValue{str(filepath.Join(outside, "secret.txt"))}},
		{"read", []core.HostValue{str("escape")}},
		{"write", []core.HostValue{str("../outside/new.txt"), str("x")}},
		{"write", []core.HostValue{str("escape"), str("x")}},
		{"write", []core.HostValue{str("."), str("x")}},
		{"list", []core.HostValue{str("..")}},
		{"list", []core.HostValue{str(outside)}},
		{"stat", []core.HostValue{str("../outside/secret.txt")}},
		{"remove", []core.HostValue{str("../outside/secret.txt")}},
		{"remove", []core.HostValue{str(".")}},
		{"read", []core.HostValue{str("bad\x00name")}},
	}
	for _, d := range denied {
		_, err := callNs(t, ns, d.fn, d.args...)
		expectThrown(t, err, "PermissionDenied", "scope")
	}

	// Denied operations leave the outside world untouched.
	if got, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(got) != "out" {
		t.Fatalf("outside file changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("outside write should not have created a file: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("root should still exist: %v", err)
	}

	// Removing a symlink that points outside is allowed: only the link goes.
	if v, err := callNs(t, ns, "remove", str("escape")); err != nil || !v.Bool {
		t.Fatalf("remove escaping link = %+v, %v", v, err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.txt")); err != nil {
		t.Fatalf("link target removed: %v", err)
	}

	// A scope with no roots denies everything.
	none := FsNamespace(root, NewMemorySecrets(), RootsFs())
	_, err := callNs(t, none, "read", str("inside.txt"))
	expectThrown(t, err, "PermissionDenied", "")
}

func TestUnixModeConversionAndFileKind(t *testing.T) {
	// Round-trip standard permissions and setuid/setgid/sticky bits.
	cases := []uint32{0o644, 0o755, 0o4755, 0o2755, 0o1777, 0o7777}
	for _, want := range cases {
		fm := unixToFileMode(want)
		if got := fileModeToUnix(fm); got != want {
			t.Fatalf("mode round-trip %#o: got %#o (FileMode=%v)", want, got, fm)
		}
	}

	// Verify fileKind classifies every file type including special nodes.
	if got := fileKind(0); got != "file" {
		t.Fatalf("regular fileKind = %q, want file", got)
	}
	if got := fileKind(fs.ModeDir); got != "directory" {
		t.Fatalf("dir fileKind = %q, want directory", got)
	}
	if got := fileKind(fs.ModeSymlink); got != "symlink" {
		t.Fatalf("symlink fileKind = %q, want symlink", got)
	}
	if got := fileKind(fs.ModeNamedPipe); got != "other" {
		t.Fatalf("pipe fileKind = %q, want other", got)
	}
}

// TestFsOpenTempAppliesModeAtCreation checks the temporary file starts with the requested permission bits before any
// byte is written, defers special bits, and still accepts a write when the mode is read-only.
func TestFsOpenTempAppliesModeAtCreation(t *testing.T) {
	dir := t.TempDir()
	modeOf := func(f *os.File) uint32 {
		t.Helper()
		info, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return fileModeToUnix(info.Mode())
	}
	u32 := func(v uint32) *uint32 { return &v }

	// A restricted mode leaks no group or other bits at creation.
	f, err := openTemp(filepath.Join(dir, "secret.tmp"), u32(0o600))
	if err != nil {
		t.Fatal(err)
	}
	if got := modeOf(f); got != 0o600 {
		t.Fatalf("created mode = %#o, want 0o600", got)
	}
	_ = f.Close()

	// Setuid waits for the chmod after the write.
	f, err = openTemp(filepath.Join(dir, "special.tmp"), u32(0o4755))
	if err != nil {
		t.Fatal(err)
	}
	if got := modeOf(f); got&0o7000 != 0 {
		t.Fatalf("created mode = %#o, want no special bits", got)
	}
	_ = f.Close()

	// A read-only mode still lets the open handle write and then renames into place with that mode.
	path := filepath.Join(dir, "readonly")
	if err := writeViaTemp(path, path+".tmp", []byte("secret"), u32(0o400)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "secret" {
		t.Fatalf("read = %q, %v", data, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileModeToUnix(info.Mode()); got != 0o400 {
		t.Fatalf("final mode = %#o, want 0o400", got)
	}
}

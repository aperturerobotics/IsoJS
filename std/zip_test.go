package std

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

// Byte offsets inside a single-entry archive produced by CreateZip.
const (
	localMethodOff  = 8
	centralSigOff   = 0
	centralMethod   = 10
	centralCRC      = 16
	centralPacked   = 20
	centralRaw      = 24
	centralOffset   = 42
	eocdSize        = 22
	eocdCountOff    = 10
	eocdDirOffOff   = 16
	localHeaderSize = 30
)

func mustCreateZip(t *testing.T, entries []Entry) []byte {
	t.Helper()
	archive, err := CreateZip(entries)
	if err != nil {
		t.Fatalf("CreateZip: %v", err)
	}
	return archive
}

func expectZipErr(t *testing.T, err error, kind ZipErrorKind) *ZipError {
	t.Helper()
	var zerr *ZipError
	if !errors.As(err, &zerr) {
		t.Fatalf("expected *ZipError kind %d, got %T %v", kind, err, err)
	}
	if zerr.Kind != kind {
		t.Fatalf("ZipError kind = %d (%v), want %d", zerr.Kind, zerr, kind)
	}
	return zerr
}

// layout returns the central directory and EOCD offsets of archive.
func layout(t *testing.T, archive []byte) (dir, eocd int) {
	t.Helper()
	eocd = len(archive) - eocdSize
	if binary.LittleEndian.Uint32(archive[eocd:]) != zipEndOfDirectory {
		t.Fatal("archive does not end with an EOCD record")
	}
	return int(binary.LittleEndian.Uint32(archive[eocd+eocdDirOffOff:])), eocd
}

// patched returns a copy of archive with a little-endian value written at off.
func patched(archive []byte, off int, v any) []byte {
	out := bytes.Clone(archive)
	switch x := v.(type) {
	case uint16:
		binary.LittleEndian.PutUint16(out[off:], x)
	case uint32:
		binary.LittleEndian.PutUint32(out[off:], x)
	}
	return out
}

func TestZipRoundTrip(t *testing.T) {
	compressible := bytes.Repeat([]byte("zip me please "), 500)
	entries := []Entry{
		{Name: "small.txt", Data: []byte("hi"), Mode: zipDefaultFileMode},
		{Name: "big.txt", Data: compressible, Mode: 0o100_600},
		{Name: "dir/", Mode: zipDefaultDirMode},
		{Name: "dir/script.sh", Data: []byte("#!/bin/sh\n"), Mode: 0o100_755},
		{Name: "empty", Data: nil, Mode: zipDefaultFileMode},
		{Name: "ünïcode/名前.txt", Data: []byte("utf8"), Mode: zipDefaultFileMode},
	}
	archive := mustCreateZip(t, entries)

	// The compressible entry is deflated and the tiny one is stored.
	if len(archive) > len(compressible) {
		t.Fatalf("archive (%d bytes) did not compress %d bytes", len(archive), len(compressible))
	}
	if m := binary.LittleEndian.Uint16(archive[localMethodOff:]); m != zipMethodStored {
		t.Fatalf("small entry method = %d, want stored", m)
	}

	got, err := ReadZip(archive)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(entries) {
		t.Fatalf("read %d entries, want %d", len(got), len(entries))
	}
	for i, want := range entries {
		if got[i].Name != want.Name || !bytes.Equal(got[i].Data, want.Data) || got[i].Mode != want.Mode {
			t.Fatalf("entry %d = {%q %d bytes %o}, want {%q %d bytes %o}",
				i, got[i].Name, len(got[i].Data), got[i].Mode, want.Name, len(want.Data), want.Mode)
		}
	}

	// The standard library reader agrees on names, contents, and modes.
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatalf("archive/zip rejects the archive: %v", err)
	}
	for i, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name != entries[i].Name || !bytes.Equal(data, entries[i].Data) {
			t.Fatalf("archive/zip entry %d = %q", i, f.Name)
		}
		if f.Mode().IsDir() != strings.HasSuffix(f.Name, "/") {
			t.Fatalf("archive/zip entry %q dir mismatch: %v", f.Name, f.Mode())
		}
	}
	if zr.File[1].Method != zip.Deflate || zr.File[0].Method != zip.Store {
		t.Fatalf("methods = %d, %d", zr.File[0].Method, zr.File[1].Method)
	}
}

func TestZipEmptyArchive(t *testing.T) {
	archive := mustCreateZip(t, nil)
	if len(archive) != eocdSize {
		t.Fatalf("empty archive is %d bytes, want %d", len(archive), eocdSize)
	}
	got, err := ReadZip(archive)
	if err != nil || len(got) != 0 {
		t.Fatalf("ReadZip(empty) = %v, %v", got, err)
	}
}

func TestZipDefaultModesOnRead(t *testing.T) {
	// Mode 0 in the archive reads back as the default file or directory mode.
	archive := mustCreateZip(t, []Entry{{Name: "f"}, {Name: "d/"}})
	got, err := ReadZip(archive)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Mode != zipDefaultFileMode || got[1].Mode != zipDefaultDirMode {
		t.Fatalf("modes = %o, %o", got[0].Mode, got[1].Mode)
	}
}

func TestZipDeterministic(t *testing.T) {
	entries := []Entry{
		{Name: "a", Data: bytes.Repeat([]byte("a"), 1000), Mode: zipDefaultFileMode},
		{Name: "b/", Mode: zipDefaultDirMode},
	}
	first := mustCreateZip(t, entries)
	for i := 0; i < 3; i++ {
		if again := mustCreateZip(t, entries); !bytes.Equal(first, again) {
			t.Fatal("CreateZip output differs between calls")
		}
	}
}

func TestZipErrorMessages(t *testing.T) {
	cases := []struct {
		err  ZipError
		want string
	}{
		{ZipError{Kind: ZipErrTooLarge}, "at most 65,535 entries"},
		{ZipError{Kind: ZipErrMalformed, Detail: "broken"}, "not a zip archive: broken"},
		{ZipError{Kind: ZipErrMethod, Detail: "x.bin"}, "entry x.bin uses a compression method"},
		{ZipError{Kind: ZipErrChecksum, Detail: "y.txt"}, "entry y.txt doesn't match its checksum"},
		{ZipError{Kind: ZipErrorKind(99), Detail: "raw detail"}, "raw detail"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); !strings.Contains(got, tc.want) {
			t.Fatalf("kind %d: %q does not contain %q", tc.err.Kind, got, tc.want)
		}
	}
}

func TestCreateZipTooManyEntries(t *testing.T) {
	_, err := CreateZip(make([]Entry, 65_536))
	expectZipErr(t, err, ZipErrTooLarge)
}

func TestReadZipMalformed(t *testing.T) {
	stored := mustCreateZip(t, []Entry{{Name: "a.txt", Data: []byte("hello"), Mode: zipDefaultFileMode}})
	dir, eocd := layout(t, stored)

	// A local signature followed by too few header bytes, appended after the EOCD.
	tailLocal := append(bytes.Clone(stored), 'P', 'K', 3, 4, 0, 0, 0, 0, 0)
	tailLocal = patched(tailLocal, dir+centralOffset, uint32(len(stored)))

	const (
		midRecord  = "it ends in the middle of a record"
		noEOCD     = "it has no end-of-directory record"
		noDirEntry = "a directory record is missing"
		noEntry    = "an entry is missing"
	)
	cases := []struct {
		name   string
		data   []byte
		detail string
	}{
		{"empty", nil, noEOCD},
		{"no EOCD", []byte("PK not really a zip"), noEOCD},
		{"truncated EOCD", stored[:eocd+10], midRecord},
		{"truncated central header", append(bytes.Clone(stored[:dir+20]), stored[eocd:]...), midRecord},
		{"bad central signature", patched(stored, dir+centralSigOff, uint32(0xdeadbeef)), noDirEntry},
		{"bad local signature", patched(stored, 0, uint32(0xdeadbeef)), noEntry},
		{"central dir offset past end", patched(stored, eocd+eocdDirOffOff, uint32(1<<30)), midRecord},
		{"local offset past end", patched(stored, dir+centralOffset, uint32(1<<30)), midRecord},
		{"truncated local header", tailLocal, midRecord},
		{"entry count too high", patched(stored, eocd+eocdCountOff, uint16(2)), noDirEntry},
		{"stored size mismatch", patched(stored, dir+centralRaw, uint32(4)), zipSizeMismatchMessage},
		{"packed size past end", patched(patched(stored, dir+centralPacked, uint32(1<<20)), dir+centralRaw, uint32(1<<20)), midRecord},
	}
	for _, tc := range cases {
		_, err := ReadZip(tc.data)
		zerr := expectZipErr(t, err, ZipErrMalformed)
		if zerr.Detail != tc.detail {
			t.Fatalf("%s: detail = %q, want %q", tc.name, zerr.Detail, tc.detail)
		}
	}
}

func TestReadZipMethodAndChecksum(t *testing.T) {
	stored := mustCreateZip(t, []Entry{{Name: "a.txt", Data: []byte("hello"), Mode: zipDefaultFileMode}})
	dir, _ := layout(t, stored)

	// An unsupported method names the entry.
	_, err := ReadZip(patched(stored, dir+centralMethod, uint16(12)))
	if zerr := expectZipErr(t, err, ZipErrMethod); zerr.Detail != "a.txt" {
		t.Fatalf("method error detail = %q", zerr.Detail)
	}

	// A wrong CRC-32 names the entry.
	_, err = ReadZip(patched(stored, dir+centralCRC, uint32(0x12345678)))
	if zerr := expectZipErr(t, err, ZipErrChecksum); zerr.Detail != "a.txt" {
		t.Fatalf("checksum error detail = %q", zerr.Detail)
	}

	// Flipping a stored data byte is also caught by the checksum.
	corrupt := bytes.Clone(stored)
	corrupt[localHeaderSize+len("a.txt")] ^= 0xff
	_, err = ReadZip(corrupt)
	expectZipErr(t, err, ZipErrChecksum)
}

func TestReadZipDeflatedErrors(t *testing.T) {
	data := bytes.Repeat([]byte("abcdefgh"), 512)
	deflated := mustCreateZip(t, []Entry{{Name: "d.txt", Data: data, Mode: zipDefaultFileMode}})
	if m := binary.LittleEndian.Uint16(deflated[localMethodOff:]); m != zipMethodDeflated {
		t.Fatalf("entry method = %d, want deflated", m)
	}
	dir, _ := layout(t, deflated)
	bodyStart := localHeaderSize + len("d.txt")

	// A declared size smaller or larger than the inflated data is malformed.
	for _, raw := range []uint32{uint32(len(data) - 1), uint32(len(data) + 1), 0} {
		_, err := ReadZip(patched(deflated, dir+centralRaw, raw))
		zerr := expectZipErr(t, err, ZipErrMalformed)
		if zerr.Detail != zipSizeMismatchMessage {
			t.Fatalf("raw size %d: detail = %q", raw, zerr.Detail)
		}
	}

	// Corrupt deflate data does not inflate.
	corrupt := bytes.Clone(deflated)
	for i := bodyStart; i < bodyStart+4; i++ {
		corrupt[i] = 0xff
	}
	_, err := ReadZip(corrupt)
	expectZipErr(t, err, ZipErrMalformed)

	// A deflate stream cut short does not inflate either.
	packed := binary.LittleEndian.Uint32(deflated[dir+centralPacked:])
	_, err = ReadZip(patched(deflated, dir+centralPacked, packed/2))
	expectZipErr(t, err, ZipErrMalformed)
}

func TestReadZipWithLimit(t *testing.T) {
	stored := mustCreateZip(t, []Entry{{Name: "s", Data: []byte("0123456789"), Mode: zipDefaultFileMode}})
	deflated := mustCreateZip(t, []Entry{{Name: "d", Data: bytes.Repeat([]byte("x"), 1000), Mode: zipDefaultFileMode}})

	// Exactly at the limit succeeds; one byte under fails as too large.
	if _, err := readZipWithLimit(stored, 10); err != nil {
		t.Fatalf("stored at limit: %v", err)
	}
	_, err := readZipWithLimit(stored, 9)
	expectZipErr(t, err, ZipErrTooLarge)
	if _, err := readZipWithLimit(deflated, 1000); err != nil {
		t.Fatalf("deflated at limit: %v", err)
	}
	_, err = readZipWithLimit(deflated, 999)
	expectZipErr(t, err, ZipErrTooLarge)

	// The budget is cumulative across entries.
	two := mustCreateZip(t, []Entry{
		{Name: "a", Data: bytes.Repeat([]byte("a"), 600)},
		{Name: "b", Data: bytes.Repeat([]byte("b"), 600)},
	})
	if _, err := readZipWithLimit(two, 1200); err != nil {
		t.Fatalf("two entries at limit: %v", err)
	}
	_, err = readZipWithLimit(two, 1000)
	expectZipErr(t, err, ZipErrTooLarge)
}

// zipEntryValue builds a namespace entry object.
func zipEntryValue(fields ...core.ObjectField) core.HostValue { return objectOf(fields...) }

func TestZipNamespace(t *testing.T) {
	ns := ZipNamespace()
	entries := core.ArrayValue([]core.HostValue{
		zipEntryValue(fieldPair("name", str("a.txt")), fieldPair("data", str("text data"))),
		zipEntryValue(fieldPair("name", str("b.bin")), fieldPair("data", core.BytesValue([]byte{0, 1, 2}))),
		zipEntryValue(fieldPair("name", str("dir/"))),
		zipEntryValue(fieldPair("name", str("exec")), fieldPair("mode", core.NumberValue(0o755))),
		zipEntryValue(fieldPair("name", str("sub/")), fieldPair("mode", core.NumberValue(0o700))),
		zipEntryValue(fieldPair("name", str("link")), fieldPair("mode", core.NumberValue(0o120_777))),
		zipEntryValue(fieldPair("name", str("nulldata")), fieldPair("data", core.Null())),
	})
	archive, err := callNs(t, ns, "create", entries)
	if err != nil || archive.Kind != core.KindBytes {
		t.Fatalf("create = %+v, %v", archive, err)
	}

	got, err := callNs(t, ns, "read", archive)
	if err != nil || got.Kind != core.KindArray {
		t.Fatalf("read = %+v, %v", got, err)
	}

	// Default modes apply, permission-only modes gain the file-type bits, and explicit types are kept.
	want := []struct {
		name string
		data string
		mode uint32
	}{
		{"a.txt", "text data", zipDefaultFileMode},
		{"b.bin", "\x00\x01\x02", zipDefaultFileMode},
		{"dir/", "", zipDefaultDirMode},
		{"exec", "", 0o100_755},
		{"sub/", "", 0o040_700},
		{"link", "", 0o120_777},
		{"nulldata", "", zipDefaultFileMode},
	}
	if len(got.Array) != len(want) {
		t.Fatalf("read %d entries, want %d", len(got.Array), len(want))
	}
	for i, w := range want {
		name, _ := got.Array[i].Field("name")
		data, _ := got.Array[i].Field("data")
		mode, _ := got.Array[i].Field("mode")
		if name.Str != w.name || string(data.Bytes) != w.data || uint32(mode.Number) != w.mode {
			t.Fatalf("entry %d = {%q %q %o}, want {%q %q %o}", i, name.Str, data.Bytes, uint32(mode.Number), w.name, w.data, w.mode)
		}
	}

	// An empty or missing entry list makes an empty archive.
	for _, args := range [][]core.HostValue{{core.ArrayValue(nil)}, nil} {
		empty, err := callNs(t, ns, "create", args...)
		if err != nil || len(empty.Bytes) != eocdSize {
			t.Fatalf("create(%v) = %d bytes, %v", args, len(empty.Bytes), err)
		}
	}
}

func TestZipNamespaceErrors(t *testing.T) {
	ns := ZipNamespace()

	// Entries need a non-empty string name.
	for _, entry := range []core.HostValue{
		zipEntryValue(fieldPair("data", str("x"))),
		zipEntryValue(fieldPair("name", str(""))),
		zipEntryValue(fieldPair("name", core.NumberValue(1))),
		str("not an object"),
	} {
		_, err := callNs(t, ns, "create", core.ArrayValue([]core.HostValue{entry}))
		expectThrown(t, err, "TypeError", "has a name")
	}

	// Entry data must be a string or bytes.
	for _, data := range []core.HostValue{core.NumberValue(1), core.BoolValue(true), objectOf()} {
		_, err := callNs(t, ns, "create", core.ArrayValue([]core.HostValue{zipEntryValue(fieldPair("name", str("f")), fieldPair("data", data))}))
		expectThrown(t, err, "TypeError", "data of zip entry f")
	}

	// zip.read needs bytes that form an archive.
	for _, arg := range []core.HostValue{core.NumberValue(1), core.Null(), objectOf()} {
		_, err := callNs(t, ns, "read", arg)
		expectThrown(t, err, "TypeError", "archive's bytes")
	}
	_, err := callNs(t, ns, "read")
	expectThrown(t, err, "TypeError", "archive's bytes")
	_, err = callNs(t, ns, "read", core.BytesValue([]byte("not a zip")))
	expectThrown(t, err, "TypeError", "not a zip archive")
	_, err = callNs(t, ns, "read", str("PK\x05\x06"))
	expectThrown(t, err, "TypeError", "not a zip archive")
}

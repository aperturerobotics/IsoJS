package std

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

var codecFormats = []string{"gzip", "deflate", "deflate-raw"}

// sampleData returns n deterministic, moderately compressible bytes.
func sampleData(n int) []byte {
	rng := rand.New(rand.NewSource(int64(n)))
	words := []string{"alpha ", "beta ", "gamma ", "delta ", "epsilon\n"}
	var buf bytes.Buffer
	for buf.Len() < n {
		buf.WriteString(words[rng.Intn(len(words))])
	}
	return buf.Bytes()[:n]
}

// compressWhole compresses data in one shot with the given format.
func compressWhole(t *testing.T, format string, data []byte) []byte {
	t.Helper()
	c, ok := OpenCodec(format, true)
	if !ok {
		t.Fatalf("OpenCodec(%q, compress) failed", format)
	}
	head, err := c.Write(data)
	if err != nil {
		t.Fatal(err)
	}
	tail, err := c.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return append(head, tail...)
}

// compressFlushed compresses each chunk followed by a sync flush, returning one
// independently decodable compressed segment per chunk plus the final trailer.
func compressFlushed(t *testing.T, format string, chunks [][]byte) ([][]byte, []byte) {
	t.Helper()
	c, ok := newCompressCodec(format)
	if !ok {
		t.Fatalf("newCompressCodec(%q) failed", format)
	}
	segments := make([][]byte, 0, len(chunks))
	for _, chunk := range chunks {
		if _, err := c.writer.Write(chunk); err != nil {
			t.Fatal(err)
		}
		if err := c.flush(); err != nil {
			t.Fatal(err)
		}
		out, err := c.Write(nil)
		if err != nil {
			t.Fatal(err)
		}
		segments = append(segments, out)
	}
	tail, err := c.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return segments, tail
}

// decompressAll feeds compressed data to a decoder in chunk-sized writes.
func decompressAll(format string, compressed []byte, chunk int, limit uint64) ([]byte, error) {
	d, ok := openCodecWithLimit(format, false, limit)
	if !ok {
		return nil, errTooLarge
	}
	defer d.Close()
	var out []byte
	for len(compressed) > 0 {
		n := min(chunk, len(compressed))
		got, err := d.Write(compressed[:n])
		if err != nil {
			return out, err
		}
		out = append(out, got...)
		compressed = compressed[n:]
	}
	tail, err := d.Finish()
	if err != nil {
		return out, err
	}
	return append(out, tail...), nil
}

func TestCodecRoundTrip(t *testing.T) {
	for _, format := range codecFormats {
		t.Run(format, func(t *testing.T) {
			// One-shot compression round-trips, including empty input.
			for _, size := range []int{0, 1, 100, 70_000} {
				data := sampleData(size)
				got, err := decompressAll(format, compressWhole(t, format, data), 1<<20, maxDecompressedBytes)
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("size %d: round trip mismatch (len %d), %v", size, len(got), err)
				}
			}

			// Compressing in 32-byte chunks and decompressing in 32-byte chunks round-trips.
			data := sampleData(10_000)
			c, _ := OpenCodec(format, true)
			var packed []byte
			for off := 0; off < len(data); off += 32 {
				out, err := c.Write(data[off:min(off+32, len(data))])
				if err != nil {
					t.Fatal(err)
				}
				packed = append(packed, out...)
			}
			tail, err := c.Finish()
			if err != nil {
				t.Fatal(err)
			}
			packed = append(packed, tail...)
			got, err := decompressAll(format, packed, 32, maxDecompressedBytes)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("chunked round trip mismatch (len %d), %v", len(got), err)
			}
		})
	}
}

func TestCodecStreamsFlushedSegments(t *testing.T) {
	for _, format := range codecFormats {
		t.Run(format, func(t *testing.T) {
			chunks := [][]byte{sampleData(300), []byte("second"), sampleData(1000)}
			segments, tail := compressFlushed(t, format, chunks)
			d, _ := OpenCodec(format, false)
			defer d.Close()

			// Each flushed segment decodes fully before the next one is written,
			// even when the segment itself is fed in 32-byte pieces.
			for i, seg := range segments {
				var got []byte
				for off := 0; off < len(seg); off += 32 {
					out, err := d.Write(seg[off:min(off+32, len(seg))])
					if err != nil {
						t.Fatalf("segment %d: %v", i, err)
					}
					got = append(got, out...)
				}
				if !bytes.Equal(got, chunks[i]) {
					t.Fatalf("segment %d decoded to %d bytes, want %d", i, len(got), len(chunks[i]))
				}
			}

			// The trailer adds no data and verifies cleanly.
			out, err := d.Write(tail)
			if err != nil || len(out) != 0 {
				t.Fatalf("trailer write = %q, %v", out, err)
			}
			if out, err := d.Finish(); err != nil || len(out) != 0 {
				t.Fatalf("finish = %q, %v", out, err)
			}
		})
	}
}

func TestOpenCodecRejectsUnknownFormat(t *testing.T) {
	for _, compress := range []bool{true, false} {
		if _, ok := OpenCodec("brotli", compress); ok {
			t.Fatalf("OpenCodec(brotli, %v) should fail", compress)
		}
		if _, ok := OpenCodec("", compress); ok {
			t.Fatalf("OpenCodec(\"\", %v) should fail", compress)
		}
	}
}

func TestDecompressLimitSingleChunk(t *testing.T) {
	for _, format := range codecFormats {
		packed := compressWhole(t, format, sampleData(5000))
		d, _ := openCodecWithLimit(format, false, 1000)
		_, err := d.Write(packed)
		if !isTooLarge(err) {
			t.Fatalf("%s: Write err = %v, want too large", format, err)
		}
		// The failure is sticky.
		if _, err := d.Finish(); !isTooLarge(err) {
			t.Fatalf("%s: Finish after overflow = %v", format, err)
		}
		d.Close()
	}
}

func TestDecompressLimitCumulative(t *testing.T) {
	for _, format := range codecFormats {
		// Three flushed 400-byte segments against a 1000-byte budget: the third overflows.
		chunks := [][]byte{sampleData(400), sampleData(400), sampleData(400)}
		segments, _ := compressFlushed(t, format, chunks)
		d, _ := openCodecWithLimit(format, false, 1000)
		for i := 0; i < 2; i++ {
			out, err := d.Write(segments[i])
			if err != nil || len(out) != 400 {
				t.Fatalf("%s: segment %d = %d bytes, %v", format, i, len(out), err)
			}
		}
		if _, err := d.Write(segments[2]); !isTooLarge(err) {
			t.Fatalf("%s: third segment err = %v, want too large", format, err)
		}
		d.Close()
	}
}

func TestDecompressLimitAtFinish(t *testing.T) {
	// Holding back the final bytes keeps the decoder from releasing its last output
	// until Finish signals EOF, so the overflow surfaces there.
	holdBack := map[string]int{"gzip": 8, "deflate": 4, "deflate-raw": 1}
	for _, format := range codecFormats {
		packed := compressWhole(t, format, sampleData(5000))
		d, _ := openCodecWithLimit(format, false, 1000)
		out, err := d.Write(packed[:len(packed)-holdBack[format]])
		if err != nil || len(out) != 0 {
			t.Fatalf("%s: Write = %d bytes, %v; want nothing yet", format, len(out), err)
		}
		if _, err := d.Finish(); !isTooLarge(err) {
			t.Fatalf("%s: Finish err = %v, want too large", format, err)
		}
		d.Close()
	}
}

func TestDecompressExactLimitSucceeds(t *testing.T) {
	for _, format := range codecFormats {
		data := sampleData(5000)
		got, err := decompressAll(format, compressWhole(t, format, data), 64, uint64(len(data)))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("%s: exact limit failed: %v", format, err)
		}
	}
}

func TestDecompressCorruptStreams(t *testing.T) {
	data := sampleData(5000)
	type corruption struct {
		name    string
		formats []string
		mangle  func([]byte) []byte
	}
	flip := func(at func(n int) int) func([]byte) []byte {
		return func(b []byte) []byte {
			out := bytes.Clone(b)
			out[at(len(out))] ^= 0xff
			return out
		}
	}
	cases := []corruption{
		{"truncated", codecFormats, func(b []byte) []byte { return b[:len(b)/2] }},
		{"trailing bytes", codecFormats, func(b []byte) []byte { return append(bytes.Clone(b), "junk"...) }},
		{"flipped gzip ISIZE", []string{"gzip"}, flip(func(n int) int { return n - 1 })},
		{"flipped gzip CRC-32", []string{"gzip"}, flip(func(n int) int { return n - 8 })},
		{"flipped zlib Adler-32", []string{"deflate"}, flip(func(n int) int { return n - 1 })},
		{"bad header", []string{"gzip", "deflate"}, flip(func(int) int { return 0 })},
		{"empty input", codecFormats, func([]byte) []byte { return nil }},
	}
	for _, tc := range cases {
		for _, format := range tc.formats {
			packed := tc.mangle(compressWhole(t, format, data))
			for _, chunk := range []int{7, 1 << 20} {
				_, err := decompressAll(format, packed, chunk, maxDecompressedBytes)
				if err == nil {
					t.Fatalf("%s/%s/chunk %d: expected an error", tc.name, format, chunk)
				}
				if isTooLarge(err) {
					t.Fatalf("%s/%s: format error misreported as too large: %v", tc.name, format, err)
				}
			}
		}
	}
}

func TestDecompressTrailingWriteAfterEnd(t *testing.T) {
	// Once the stream has ended, a later non-empty write is rejected as trailing data.
	for _, format := range codecFormats {
		d, _ := OpenCodec(format, false)
		if _, err := d.Write(compressWhole(t, format, []byte("hi"))); err != nil {
			t.Fatal(err)
		}
		// Give the worker its EOF check by writing extra bytes, which must fail.
		if _, err := d.Write([]byte("x")); err == nil || isTooLarge(err) {
			t.Fatalf("%s: trailing write err = %v", format, err)
		}
		d.Close()
	}
}

func TestDecompressCloseUnblocksWorker(t *testing.T) {
	// Closing mid-stream must not hang and later calls report an error.
	for _, format := range codecFormats {
		packed := compressWhole(t, format, sampleData(1000))
		d, _ := OpenCodec(format, false)
		if _, err := d.Write(packed[:len(packed)/2]); err != nil {
			t.Fatal(err)
		}
		d.Close()
		if _, err := d.Finish(); err == nil {
			t.Fatalf("%s: Finish after Close should fail", format)
		}
	}
}

func TestStreamErrorMapping(t *testing.T) {
	kind, msg := thrownKind(t, streamError(errTooLarge, "ctx"))
	if kind != "TypeError" || msg != tooLargeMessage {
		t.Fatalf("too large maps to %s %q", kind, msg)
	}
	kind, msg = thrownKind(t, streamError(bytes.ErrTooLarge, "ctx"))
	if kind != "TypeError" || !strings.HasPrefix(msg, "ctx: ") {
		t.Fatalf("generic error maps to %s %q", kind, msg)
	}
}

// openStream opens a compress namespace stream, failing the test on error.
func openStream(t *testing.T, args ...core.HostValue) core.HostValue {
	t.Helper()
	stream, err := callNs(t, CompressNamespace(), "open", args...)
	if err != nil {
		t.Fatalf("open(%v): %v", args, err)
	}
	return stream
}

// streamReleased reports whether the stream's suspend guard has been released.
func streamReleased(t *testing.T, stream core.HostValue) bool {
	t.Helper()
	fn, _ := stream.Field("write")
	guards := fn.Func.Guards()
	if len(guards) != 1 {
		t.Fatalf("expected one guard, got %d", len(guards))
	}
	return guards[0].Released()
}

func TestCompressNamespaceRoundTrip(t *testing.T) {
	data := sampleData(3000)
	for _, format := range codecFormats {
		// Compress through the namespace, writing strings and bytes.
		enc := openStream(t, str(format), str("compress"))
		if streamReleased(t, enc) {
			t.Fatal("a fresh stream should block suspension")
		}
		var packed []byte
		for i, part := range [][]byte{data[:1000], data[1000:]} {
			arg := core.BytesValue(part)
			if i == 0 {
				arg = str(string(part))
			}
			out, err := callNs(t, enc, "write", arg)
			if err != nil || out.Kind != core.KindBytes {
				t.Fatalf("%s: write = %+v, %v", format, out, err)
			}
			packed = append(packed, out.Bytes...)
		}
		fin, err := callNs(t, enc, "finish")
		if err != nil {
			t.Fatal(err)
		}
		packed = append(packed, fin.Bytes...)
		if !streamReleased(t, enc) {
			t.Fatal("finish should release the guard")
		}

		// Decompress with an explicit direction and with the default direction.
		for _, dirArgs := range [][]core.HostValue{{str(format), str("decompress")}, {str(format)}} {
			dec := openStream(t, dirArgs...)
			out, err := callNs(t, dec, "write", core.BytesValue(packed))
			if err != nil {
				t.Fatal(err)
			}
			fin, err := callNs(t, dec, "finish")
			if err != nil {
				t.Fatal(err)
			}
			if got := append(out.Bytes, fin.Bytes...); !bytes.Equal(got, data) {
				t.Fatalf("%s: namespace round trip mismatch", format)
			}
		}
	}
}

func TestCompressNamespaceErrors(t *testing.T) {
	ns := CompressNamespace()

	// Unknown and missing formats are TypeErrors.
	for _, args := range [][]core.HostValue{{str("zstd")}, {str("zstd"), str("compress")}, nil, {core.NumberValue(1)}} {
		_, err := callNs(t, ns, "open", args...)
		expectThrown(t, err, "TypeError", "compression formats")
	}

	// Non-bytes writes are TypeErrors that leave the stream usable.
	stream := openStream(t, str("gzip"), str("compress"))
	for _, bad := range []core.HostValue{core.NumberValue(1), core.Null(), objectOf()} {
		_, err := callNs(t, stream, "write", bad)
		expectThrown(t, err, "TypeError", "takes bytes")
	}
	if _, err := callNs(t, stream, "write", str("still open")); err != nil {
		t.Fatalf("stream should still accept bytes: %v", err)
	}

	// Close is idempotent; write and finish afterwards report the stream closed.
	for i := 0; i < 2; i++ {
		if v, err := callNs(t, stream, "close"); err != nil || v.Kind != core.KindUndefined {
			t.Fatalf("close #%d = %+v, %v", i, v, err)
		}
	}
	if !streamReleased(t, stream) {
		t.Fatal("close should release the guard")
	}
	_, err := callNs(t, stream, "write", str("x"))
	expectThrown(t, err, "TypeError", "closed")
	_, err = callNs(t, stream, "finish")
	expectThrown(t, err, "TypeError", "closed")

	// After finish, the stream is closed too.
	done := openStream(t, str("deflate"), str("compress"))
	if _, err := callNs(t, done, "finish"); err != nil {
		t.Fatal(err)
	}
	_, err = callNs(t, done, "write", str("x"))
	expectThrown(t, err, "TypeError", "closed")
	_, err = callNs(t, done, "finish")
	expectThrown(t, err, "TypeError", "closed")
	if _, err := callNs(t, done, "close"); err != nil {
		t.Fatalf("close after finish: %v", err)
	}
}

func TestCompressNamespaceDecompressFailureCloses(t *testing.T) {
	for _, format := range []string{"gzip", "deflate"} {
		stream := openStream(t, str(format), str("decompress"))
		_, err := callNs(t, stream, "write", str("definitely not compressed data"))
		expectThrown(t, err, "TypeError", "not valid for the format")
		if !streamReleased(t, stream) {
			t.Fatalf("%s: a failed write should release the guard", format)
		}
		_, err = callNs(t, stream, "write", str("more"))
		expectThrown(t, err, "TypeError", "closed")
		_, err = callNs(t, stream, "finish")
		expectThrown(t, err, "TypeError", "closed")
		if _, err := callNs(t, stream, "close"); err != nil {
			t.Fatalf("%s: close after failure: %v", format, err)
		}
	}

	// A truncated stream fails at finish with the format message.
	packed := compressWhole(t, "gzip", sampleData(2000))
	stream := openStream(t, str("gzip"))
	if _, err := callNs(t, stream, "write", core.BytesValue(packed[:len(packed)/2])); err != nil {
		t.Fatal(err)
	}
	_, err := callNs(t, stream, "finish")
	expectThrown(t, err, "TypeError", "ends before the format does")
	if !streamReleased(t, stream) {
		t.Fatal("finish failure should release the guard")
	}
}

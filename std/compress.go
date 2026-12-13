package std

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/aperturerobotics/isojs/core"
)

const (
	// maxDecompressedBytes caps total decompressed output per stream (1 GiB) to guard against bombs.
	maxDecompressedBytes uint64 = 1 << 30
	decompressChunkSize         = 32 * 1024
	tooLargeMessage             = "the decompressed stream exceeds the 1 GiB limit"
)

// errTooLarge is returned when a decompression stream exceeds its output budget.
var errTooLarge = errors.New(tooLargeMessage)

// isTooLarge reports whether err represents a decompression size-limit violation.
func isTooLarge(err error) bool {
	return errors.Is(err, errTooLarge)
}

func streamError(err error, context string) error {
	if isTooLarge(err) {
		return typeError(tooLargeMessage)
	}
	return typeError(fmt.Sprintf("%s: %v", context, err))
}

// compressCodec wraps a streaming encoder (gzip, zlib, or raw deflate).
type compressCodec struct {
	buf    bytes.Buffer
	writer io.WriteCloser
	flush  func() error
}

func newCompressCodec(format string) (*compressCodec, bool) {
	c := &compressCodec{}
	switch format {
	case "gzip":
		w := gzip.NewWriter(&c.buf)
		c.writer = w
		c.flush = w.Flush
	case "deflate":
		w := zlib.NewWriter(&c.buf)
		c.writer = w
		c.flush = w.Flush
	case "deflate-raw":
		w, err := flate.NewWriter(&c.buf, flate.DefaultCompression)
		if err != nil {
			return nil, false
		}
		c.writer = w
		c.flush = w.Flush
	default:
		return nil, false
	}
	return c, true
}

// Write compresses chunk and returns the compressed bytes produced so far.
func (c *compressCodec) Write(chunk []byte) ([]byte, error) {
	if len(chunk) > 0 {
		if _, err := c.writer.Write(chunk); err != nil {
			return nil, err
		}
	}
	out := append([]byte(nil), c.buf.Bytes()...)
	c.buf.Reset()
	return out, nil
}

// Finish ends the stream and returns the remaining compressed bytes.
func (c *compressCodec) Finish() ([]byte, error) {
	if err := c.writer.Close(); err != nil {
		return nil, err
	}
	out := append([]byte(nil), c.buf.Bytes()...)
	c.buf.Reset()
	return out, nil
}

// Close ends the stream and drops any output.
func (c *compressCodec) Close() {
	_ = c.writer.Close()
}

// feedReader bridges push-based Write/Finish calls to a pull-based streaming decoder.
// Implementing io.ByteReader prevents stdlib decoders from wrapping it in bufio.Reader,
// ensuring exact trailing-byte detection and immediate chunk progress.
type feedReader struct {
	mu      sync.Mutex
	cond    *sync.Cond
	in      []byte
	eof     bool
	closed  bool
	waiting bool
	out     []byte
	err     error
	done    bool
}

func newFeedReader() *feedReader {
	f := &feedReader{}
	f.cond = sync.NewCond(&f.mu)
	return f
}

// Read copies pending input into p, waiting for input, EOF or a close.
func (f *feedReader) Read(p []byte) (int, error) {
	// Wait until input bytes arrive, EOF is signaled, or the stream is closed.
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.in) == 0 && !f.eof && !f.closed {
		f.waiting = true
		f.cond.Broadcast()
		f.cond.Wait()
	}
	f.waiting = false

	// Fail when closed, report EOF when drained, else hand out the pending input.
	if f.closed {
		return 0, io.ErrClosedPipe
	}
	if len(f.in) == 0 {
		return 0, io.EOF
	}
	n := copy(p, f.in)
	f.in = f.in[n:]
	if len(f.in) == 0 {
		f.in = nil
	}
	return n, nil
}

// ReadByte reads a single byte.
func (f *feedReader) ReadByte() (byte, error) {
	var b [1]byte
	n, err := f.Read(b[:])
	if n == 1 {
		return b[0], nil
	}
	return 0, err
}

func (f *feedReader) pushOutput(data []byte) {
	f.mu.Lock()
	f.out = append(f.out, data...)
	f.mu.Unlock()
}

func (f *feedReader) finishWorker(err error) {
	// Record the worker's result and wake the waiters.
	f.mu.Lock()
	f.err = err
	f.done = true
	f.cond.Broadcast()
	f.mu.Unlock()
}

// decompressCodec runs a streaming decoder in a dedicated goroutine with a strict output cap.
type decompressCodec struct {
	feed *feedReader
}

func newDecompressCodec(format string, limit uint64) (*decompressCodec, bool) {
	if format != "gzip" && format != "deflate" && format != "deflate-raw" {
		return nil, false
	}
	feed := newFeedReader()
	go runDecompress(format, feed, limit)
	return &decompressCodec{feed: feed}, true
}

func runDecompress(format string, feed *feedReader, limit uint64) {
	// Open the format-specific reader; gzip and zlib read their header immediately.
	var reader io.ReadCloser
	var err error
	switch format {
	case "gzip":
		var gr *gzip.Reader
		gr, err = gzip.NewReader(feed)
		if err == nil {
			gr.Multistream(false)
			reader = gr
		}
	case "deflate":
		reader, err = zlib.NewReader(feed)
	case "deflate-raw":
		reader = flate.NewReader(feed)
	}
	if err != nil {
		feed.finishWorker(err)
		return
	}

	// Stream decompressed output in chunks while enforcing the cumulative byte budget.
	remaining := limit
	buf := make([]byte, decompressChunkSize)
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			if uint64(n) > remaining {
				_ = reader.Close()
				feed.finishWorker(errTooLarge)
				return
			}
			remaining -= uint64(n)
			feed.pushOutput(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = reader.Close()
			feed.finishWorker(readErr)
			return
		}
	}
	if err := reader.Close(); err != nil {
		feed.finishWorker(err)
		return
	}

	// Reject any trailing bytes after the end of the compressed stream.
	var extra [1]byte
	n, trailErr := feed.Read(extra[:])
	if n > 0 {
		feed.finishWorker(errors.New("trailing data after end of compressed stream"))
		return
	}
	if trailErr != nil && trailErr != io.EOF {
		feed.finishWorker(trailErr)
		return
	}
	feed.finishWorker(nil)
}

// Write feeds chunk to the decoder and returns the decompressed bytes produced so
// far.
func (d *decompressCodec) Write(chunk []byte) ([]byte, error) {
	// Feed the chunk and wait until the worker needs more input or terminates.
	d.feed.mu.Lock()
	defer d.feed.mu.Unlock()
	if d.feed.done {
		if d.feed.err != nil {
			return nil, d.feed.err
		}
		if len(chunk) > 0 {
			return nil, errors.New("trailing data after end of compressed stream")
		}
		out := d.feed.out
		d.feed.out = nil
		return out, nil
	}
	if len(chunk) > 0 {
		d.feed.in = append(d.feed.in, chunk...)
		d.feed.waiting = false
		d.feed.cond.Broadcast()
		for !d.feed.done && (!d.feed.waiting || len(d.feed.in) > 0) {
			d.feed.cond.Wait()
		}
	}
	if d.feed.err != nil {
		return nil, d.feed.err
	}
	out := d.feed.out
	d.feed.out = nil
	return out, nil
}

// Finish signals the end of input and returns the remaining decompressed bytes.
func (d *decompressCodec) Finish() ([]byte, error) {
	// Signal EOF and wait for the worker to verify trailers and exit.
	d.feed.mu.Lock()
	defer d.feed.mu.Unlock()
	d.feed.eof = true
	d.feed.cond.Broadcast()
	for !d.feed.done {
		d.feed.cond.Wait()
	}

	// Return the worker's error, else take the output it produced.
	if d.feed.err != nil {
		return nil, d.feed.err
	}
	out := d.feed.out
	d.feed.out = nil
	return out, nil
}

// Close stops the decoder and wakes the worker.
func (d *decompressCodec) Close() {
	d.feed.mu.Lock()
	d.feed.closed = true
	d.feed.cond.Broadcast()
	d.feed.mu.Unlock()
}

// Codec represents a streaming compression or decompression codec.
type Codec interface {
	// Write takes a chunk and returns the bytes it produced.
	Write(chunk []byte) ([]byte, error)
	// Finish ends the stream and returns the last bytes.
	Finish() ([]byte, error)
	// Close ends the stream without producing output.
	Close()
}

// OpenCodec opens a compression or decompression Codec for "gzip", "deflate", or "deflate-raw".
func OpenCodec(format string, compress bool) (Codec, bool) {
	return openCodecWithLimit(format, compress, maxDecompressedBytes)
}

func openCodecWithLimit(format string, compress bool, limit uint64) (Codec, bool) {
	if compress {
		return newCompressCodec(format)
	}
	return newDecompressCodec(format, limit)
}

// CompressNamespace constructs the host "compress" namespace with open(format, direction).
func CompressNamespace() core.HostValue {
	openFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Read the format and direction, then open the codec.
		format, _ := textFrom(argAt(args, 0))
		direction, ok := textFrom(argAt(args, 1))
		if !ok {
			direction = "decompress"
		}
		codec, ok := OpenCodec(format, direction == "compress")
		if !ok {
			return core.Undefined(), typeError(fmt.Sprintf(
				"the compression formats are gzip, deflate and deflate-raw, not %q", format,
			))
		}

		// Make the guard that blocks suspending while the stream is open, and the
		// codec the functions share.
		guard := core.NewSuspendGuard(fmt.Sprintf("open %s %s stream", format, direction))
		var mu sync.Mutex
		active := codec

		// Make write(chunk), which returns the bytes the chunk produces.
		writeFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
			// Take the bytes, then write them through the codec and close the
			// stream when that fails.
			chunk, ok := bytesFrom(argAt(args, 0))
			if !ok {
				return core.Undefined(), typeError("a compression stream takes bytes")
			}
			mu.Lock()
			defer mu.Unlock()
			if active == nil {
				return core.Undefined(), typeError("the compression stream is closed")
			}
			out, err := active.Write(chunk)
			if err != nil {
				active.Close()
				active = nil
				guard.Release()
				return core.Undefined(), streamError(err, "the data is not valid for the format")
			}
			return core.BytesValue(out), nil
		}).BlocksSuspend(guard)

		// Make finish(), which ends the stream and returns the last bytes.
		finishFn := core.NewSyncHostFunction(func(_ []core.HostValue) (core.HostValue, error) {
			// Take the open codec so the stream is closed.
			mu.Lock()
			taken := active
			active = nil
			mu.Unlock()
			guard.Release()

			// Finish the codec and return its last output.
			if taken == nil {
				return core.Undefined(), typeError("the compression stream is closed")
			}
			out, err := taken.Finish()
			if err != nil {
				return core.Undefined(), streamError(err, "the data ends before the format does")
			}
			return core.BytesValue(out), nil
		}).BlocksSuspend(guard)

		// Make close(), which ends the stream and drops any output.
		closeFn := core.NewSyncHostFunction(func(_ []core.HostValue) (core.HostValue, error) {
			// Take the open codec, if any, and close it.
			mu.Lock()
			taken := active
			active = nil
			mu.Unlock()
			if taken != nil {
				taken.Close()
			}
			guard.Release()
			return core.Undefined(), nil
		}).BlocksSuspend(guard)

		return objectOf(
			fieldPair("write", core.FuncValue(writeFn)),
			fieldPair("finish", core.FuncValue(finishFn)),
			fieldPair("close", core.FuncValue(closeFn)),
		), nil
	})

	return objectOf(fieldPair("open", core.FuncValue(openFn)))
}

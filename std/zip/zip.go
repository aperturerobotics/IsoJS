package zip

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
)

// ZipErrorKind categorizes zip archive creation and reading errors.
type ZipErrorKind uint8

const (
	// ZipErrInvalidArchive reports archive bytes that cannot be parsed.
	ZipErrInvalidArchive ZipErrorKind = iota
	// ZipErrWriteFailed reports a failure while building an archive.
	ZipErrWriteFailed
	// ZipErrReadFailed reports a failure while reading an entry.
	ZipErrReadFailed
)

// ZipError describes a failure creating or reading a zip archive.
type ZipError struct {
	// Kind classifies the failure.
	Kind ZipErrorKind
	// Message describes the failure.
	Message string
}

// Error implements the error interface.
func (e *ZipError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Create builds a zip archive in memory from entries.
func Create(entries []Entry) ([]byte, error) {
	// Write each entry into an in-memory zip writer and finalize the central directory.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		w, err := zw.Create(entry.Name)
		if err != nil {
			return nil, &ZipError{Kind: ZipErrWriteFailed, Message: fmt.Sprintf("create entry %q: %v", entry.Name, err)}
		}
		if _, err := w.Write(entry.Data); err != nil {
			return nil, &ZipError{Kind: ZipErrWriteFailed, Message: fmt.Sprintf("write entry %q: %v", entry.Name, err)}
		}
	}
	if err := zw.Close(); err != nil {
		return nil, &ZipError{Kind: ZipErrWriteFailed, Message: fmt.Sprintf("close zip archive: %v", err)}
	}
	return buf.Bytes(), nil
}

// Extract reads all entries from a zip archive in memory.
func Extract(archive []byte) ([]Entry, error) {
	// Open the zip reader and materialize each file entry.
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, &ZipError{Kind: ZipErrInvalidArchive, Message: err.Error()}
	}
	entries := make([]Entry, 0, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, &ZipError{Kind: ZipErrReadFailed, Message: fmt.Sprintf("open entry %q: %v", f.Name, err)}
		}
		data, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			return nil, &ZipError{Kind: ZipErrReadFailed, Message: fmt.Sprintf("read entry %q: %v", f.Name, readErr)}
		}
		entries = append(entries, Entry{Name: f.Name, Data: data})
	}
	return entries, nil
}

package zip

import (
	"bytes"
	"errors"
	"testing"
)

func TestZipCreateAndExtractRoundTrip(t *testing.T) {
	// Create an archive with two files and verify round-trip extraction.
	input := []Entry{
		{Name: "a.txt", Data: []byte("hello")},
		{Name: "dir/b.bin", Data: []byte{1, 2, 3, 4}},
	}
	archive, err := Create(input)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	got, err := Extract(archive)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if len(got) != len(input) {
		t.Fatalf("Extract len = %d, want %d", len(got), len(input))
	}
	for i := range input {
		if got[i].Name != input[i].Name || !bytes.Equal(got[i].Data, input[i].Data) {
			t.Fatalf("entry %d mismatch: got %+v, want %+v", i, got[i], input[i])
		}
	}

	// Corrupt bytes must return a ZipError with ZipErrInvalidArchive.
	_, err = Extract([]byte("not a zip"))
	var zErr *ZipError
	if !errors.As(err, &zErr) || zErr.Kind != ZipErrInvalidArchive {
		t.Fatalf("expected ZipErrInvalidArchive, got %v", err)
	}
}

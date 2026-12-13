package zip

// Entry represents one file stored inside a zip archive.
type Entry struct {
	// Name is the slash separated path of the entry inside the archive.
	Name string
	// Data is the uncompressed content of the entry.
	Data []byte
}

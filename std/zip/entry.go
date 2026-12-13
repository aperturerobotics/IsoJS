package zip

// Entry represents one file stored inside a zip archive.
type Entry struct {
	Name string
	Data []byte
}

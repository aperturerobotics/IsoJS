package std

import (
	"fmt"
)

// ZipError describes a failure while building or reading a ZIP archive.
type ZipError struct {
	Kind   ZipErrorKind
	Detail string
}

func (e *ZipError) Error() string {
	switch e.Kind {
	case ZipErrTooLarge:
		return "an archive holds at most 65,535 entries and 4 GiB, and read unpacks at most 1 GiB"
	case ZipErrMalformed:
		return fmt.Sprintf("the data is not a zip archive: %s", e.Detail)
	case ZipErrMethod:
		return fmt.Sprintf("the entry %s uses a compression method other than deflate", e.Detail)
	case ZipErrChecksum:
		return fmt.Sprintf("the entry %s doesn't match its checksum", e.Detail)
	default:
		return e.Detail
	}
}

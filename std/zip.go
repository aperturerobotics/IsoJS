package std

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"strings"

	"github.com/aperturerobotics/isojs/core"
)

const (
	zipLocalHeader         uint32 = 0x0403_4b50
	zipCentralHeader       uint32 = 0x0201_4b50
	zipEndOfDirectory      uint32 = 0x0605_4b50
	zipVersionNeeded       uint16 = 20
	zipVersionMadeBy       uint16 = (3 << 8) | zipVersionNeeded
	zipFlagUTF8            uint16 = 0x0800
	zipMethodStored        uint16 = 0
	zipMethodDeflated      uint16 = 8
	zipDosDate             uint16 = 0x0021 // 1980-01-01
	zipDefaultFileMode     uint32 = 0o100_644
	zipDefaultDirMode      uint32 = 0o040_755
	zipMinCentralHeader           = 46
	zipMaxArchiveBytes     uint64 = 1 << 30
	zipSizeMismatchMessage        = "an entry's size doesn't match its header"
)

// Entry represents one file or directory in a ZIP archive. Directory names end with "/".
type Entry struct {
	// Name is the path of the entry within the archive.
	Name string
	// Data is the uncompressed content of the entry.
	Data []byte
	// Mode holds the Unix file mode including file-type bits.
	Mode uint32
}

// ZipErrorKind classifies errors returned by CreateZip and ReadZip.
type ZipErrorKind uint8

const (
	// ZipErrTooLarge means the archive or its contents pass the size limits.
	ZipErrTooLarge ZipErrorKind = iota
	// ZipErrMalformed means the data is not a valid archive.
	ZipErrMalformed
	// ZipErrMethod means an entry uses an unsupported compression method.
	ZipErrMethod
	// ZipErrChecksum means an entry does not match its checksum.
	ZipErrChecksum
)

func deflateBytes(data []byte) []byte {
	// Deflate the data, returning nil when compression fails.
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		return nil
	}
	if _, err := w.Write(data); err != nil {
		return nil
	}
	if err := w.Close(); err != nil {
		return nil
	}
	return buf.Bytes()
}

func appendU16(dst []byte, v uint16) []byte {
	return binary.LittleEndian.AppendUint16(dst, v)
}

func appendU32(dst []byte, v uint32) []byte {
	return binary.LittleEndian.AppendUint32(dst, v)
}

// CreateZip builds a deterministic ZIP archive from entries in the given order.
func CreateZip(entries []Entry) ([]byte, error) {
	// Reject too many entries, then start the file and directory records.
	if len(entries) > math.MaxUint16 {
		return nil, &ZipError{Kind: ZipErrTooLarge}
	}
	var out []byte
	var directory []byte

	// Write each entry's local record and queue its central directory record.
	for _, entry := range entries {
		// Compress with deflate when smaller; otherwise store uncompressed.
		crc := crc32.ChecksumIEEE(entry.Data)
		packed := deflateBytes(entry.Data)
		method := zipMethodStored
		body := entry.Data
		if len(packed) > 0 && len(packed) < len(entry.Data) {
			method = zipMethodDeflated
			body = packed
		}

		if len(out) > math.MaxUint32 || len(body) > math.MaxUint32 || len(entry.Data) > math.MaxUint32 || len(entry.Name) > math.MaxUint16 {
			return nil, &ZipError{Kind: ZipErrTooLarge}
		}
		offset := uint32(len(out))
		packedSize := uint32(len(body))
		rawSize := uint32(len(entry.Data))
		nameLen := uint16(len(entry.Name))

		appendShared := func(dst []byte) []byte {
			// Write the version, flags, method and date.
			dst = appendU16(dst, zipVersionNeeded)
			dst = appendU16(dst, zipFlagUTF8)
			dst = appendU16(dst, method)
			dst = appendU16(dst, 0)
			dst = appendU16(dst, zipDosDate)

			// Write the checksum and the sizes.
			dst = appendU32(dst, crc)
			dst = appendU32(dst, packedSize)
			dst = appendU32(dst, rawSize)

			// Write the name length and an empty extra field.
			dst = appendU16(dst, nameLen)
			dst = appendU16(dst, 0) // extra field length
			return dst
		}

		out = appendU32(out, zipLocalHeader)
		out = appendShared(out)
		out = append(out, entry.Name...)
		out = append(out, body...)

		directory = appendU32(directory, zipCentralHeader)
		directory = appendU16(directory, zipVersionMadeBy)
		directory = appendShared(directory)
		directory = append(directory, 0, 0, 0, 0, 0, 0) // comment len, disk, internal attrs
		directory = appendU32(directory, entry.Mode<<16)
		directory = appendU32(directory, offset)
		directory = append(directory, entry.Name...)
	}

	// Reject an archive too large to address, then take the counts and offsets.
	if len(out) > math.MaxUint32 || len(directory) > math.MaxUint32 {
		return nil, &ZipError{Kind: ZipErrTooLarge}
	}
	count := uint16(len(entries))
	dirOffset := uint32(len(out))
	dirSize := uint32(len(directory))

	// Append the central directory and the start of the end record.
	out = append(out, directory...)
	out = appendU32(out, zipEndOfDirectory)
	out = append(out, 0, 0, 0, 0) // disk numbers

	// Write the entry counts, the directory size and offset, and an empty comment.
	out = appendU16(out, count)
	out = appendU16(out, count)
	out = appendU32(out, dirSize)
	out = appendU32(out, dirOffset)
	out = appendU16(out, 0) // archive comment length
	return out, nil
}

type zipCursor struct {
	data []byte
	at   int
}

func (c *zipCursor) take(n int) ([]byte, error) {
	if n < 0 || c.at > len(c.data)-n {
		return nil, &ZipError{Kind: ZipErrMalformed, Detail: "it ends in the middle of a record"}
	}
	s := c.data[c.at : c.at+n]
	c.at += n
	return s, nil
}

func (c *zipCursor) u16() (uint16, error) {
	b, err := c.take(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(b), nil
}

func (c *zipCursor) u32() (uint32, error) {
	b, err := c.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

// ReadZip unpacks every entry of a ZIP archive in central-directory order,
// capping total unpacked bytes at 1 GiB.
func ReadZip(data []byte) ([]Entry, error) {
	return readZipWithLimit(data, zipMaxArchiveBytes)
}

func readZipWithLimit(data []byte, maxBytes uint64) ([]Entry, error) {
	// Locate the last end-of-central-directory signature.
	var eocdSig [4]byte
	binary.LittleEndian.PutUint32(eocdSig[:], zipEndOfDirectory)
	end := bytes.LastIndex(data, eocdSig[:])
	if end < 0 {
		return nil, &ZipError{Kind: ZipErrMalformed, Detail: "it has no end-of-directory record"}
	}

	// Read the entry count and the directory offset from the end record.
	eocd := zipCursor{data: data, at: end + 8}
	if _, err := eocd.u16(); err != nil {
		return nil, err
	}
	count, err := eocd.u16()
	if err != nil {
		return nil, err
	}
	if _, err := eocd.u32(); err != nil {
		return nil, err
	}
	dirOffset, err := eocd.u32()
	if err != nil {
		return nil, err
	}

	// Size the entry list from the count, but to no more than the data could hold.
	capHint := int(count)
	if maxPossible := len(data) / zipMinCentralHeader; capHint > maxPossible {
		capHint = maxPossible
	}
	entries := make([]Entry, 0, capHint)
	cursor := zipCursor{data: data, at: int(dirOffset)}
	remaining := maxBytes

	// Read each central directory record and its entry.
	for range int(count) {
		sig, err := cursor.u32()
		if err != nil {
			return nil, err
		}
		if sig != zipCentralHeader {
			return nil, &ZipError{Kind: ZipErrMalformed, Detail: "a directory record is missing"}
		}
		if _, err := cursor.take(6); err != nil {
			return nil, err
		}
		method, err := cursor.u16()
		if err != nil {
			return nil, err
		}
		if _, err := cursor.take(4); err != nil {
			return nil, err
		}
		crc, err := cursor.u32()
		if err != nil {
			return nil, err
		}
		packedSize, err := cursor.u32()
		if err != nil {
			return nil, err
		}
		rawSize, err := cursor.u32()
		if err != nil {
			return nil, err
		}
		nameLen, err := cursor.u16()
		if err != nil {
			return nil, err
		}
		extraLen, err := cursor.u16()
		if err != nil {
			return nil, err
		}
		commentLen, err := cursor.u16()
		if err != nil {
			return nil, err
		}
		if _, err := cursor.take(4); err != nil {
			return nil, err
		}
		attrs, err := cursor.u32()
		if err != nil {
			return nil, err
		}
		localOffset, err := cursor.u32()
		if err != nil {
			return nil, err
		}
		nameBytes, err := cursor.take(int(nameLen))
		if err != nil {
			return nil, err
		}
		name := validUTF8OrLossy(nameBytes)
		if _, err := cursor.take(int(extraLen) + int(commentLen)); err != nil {
			return nil, err
		}

		// Read the corresponding local file header and entry payload.
		local := zipCursor{data: data, at: int(localOffset)}
		localSig, err := local.u32()
		if err != nil {
			return nil, err
		}
		if localSig != zipLocalHeader {
			return nil, &ZipError{Kind: ZipErrMalformed, Detail: "an entry is missing"}
		}
		if _, err := local.take(22); err != nil {
			return nil, err
		}
		localNameLen, err := local.u16()
		if err != nil {
			return nil, err
		}
		localExtraLen, err := local.u16()
		if err != nil {
			return nil, err
		}
		if _, err := local.take(int(localNameLen) + int(localExtraLen)); err != nil {
			return nil, err
		}
		body, err := local.take(int(packedSize))
		if err != nil {
			return nil, err
		}

		declared := uint64(rawSize)
		var content []byte
		switch method {
		case zipMethodStored:
			if uint64(packedSize) != declared {
				return nil, &ZipError{Kind: ZipErrMalformed, Detail: zipSizeMismatchMessage}
			}
			if declared > remaining {
				return nil, &ZipError{Kind: ZipErrTooLarge}
			}
			content = append([]byte(nil), body...)

		case zipMethodDeflated:
			if declared > remaining {
				return nil, &ZipError{Kind: ZipErrTooLarge}
			}
			r := flate.NewReader(bytes.NewReader(body))
			limited := io.LimitReader(r, int64(declared)+1)
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, limited); err != nil {
				_ = r.Close()
				return nil, &ZipError{Kind: ZipErrMalformed, Detail: "an entry doesn't inflate"}
			}
			if err := r.Close(); err != nil {
				return nil, &ZipError{Kind: ZipErrMalformed, Detail: "an entry doesn't inflate"}
			}
			content = buf.Bytes()
			if uint64(len(content)) != declared {
				return nil, &ZipError{Kind: ZipErrMalformed, Detail: zipSizeMismatchMessage}
			}

		default:
			return nil, &ZipError{Kind: ZipErrMethod, Detail: name}
		}

		if crc32.ChecksumIEEE(content) != crc {
			return nil, &ZipError{Kind: ZipErrChecksum, Detail: name}
		}
		remaining -= uint64(len(content))

		mode := attrs >> 16
		if mode == 0 {
			if strings.HasSuffix(name, "/") {
				mode = zipDefaultDirMode
			} else {
				mode = zipDefaultFileMode
			}
		}
		entries = append(entries, Entry{
			Name: name,
			Data: content,
			Mode: mode,
		})
	}
	return entries, nil
}

// ZipNamespace constructs the host "zip" namespace with create(entries) and read(bytes).
func ZipNamespace() core.HostValue {
	createFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Read each entry's name, data and mode, giving the mode a default file
		// type, then build the archive.
		var entries []Entry
		for _, item := range itemsOf(argAt(args, 0)) {
			name, ok := textFrom(fieldOf(&item, "name"))
			if !ok || name == "" {
				return core.Undefined(), typeError("a zip entry has a name")
			}
			var data []byte
			if dataField := fieldOf(&item, "data"); dataField != nil {
				b, ok := bytesFrom(dataField)
				if !ok {
					return core.Undefined(), typeError(fmt.Sprintf("the data of zip entry %s is a string or bytes", name))
				}
				data = b
			}
			defaultMode := zipDefaultFileMode
			if strings.HasSuffix(name, "/") {
				defaultMode = zipDefaultDirMode
			}
			mode := defaultMode
			if modeNum, ok := numberFrom(fieldOf(&item, "mode")); ok {
				m := uint32(modeNum)
				if m&0o170_000 == 0 {
					mode = m | (defaultMode & 0o170_000)
				} else {
					mode = m
				}
			}
			entries = append(entries, Entry{Name: name, Data: data, Mode: mode})
		}
		archive, err := CreateZip(entries)
		if err != nil {
			return core.Undefined(), typeError(err.Error())
		}
		return core.BytesValue(archive), nil
	})

	readFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Read the archive and describe each of its entries.
		data, ok := bytesFrom(argAt(args, 0))
		if !ok {
			return core.Undefined(), typeError("zip.read takes the archive's bytes")
		}
		entries, err := ReadZip(data)
		if err != nil {
			return core.Undefined(), typeError(err.Error())
		}
		out := make([]core.HostValue, len(entries))
		for i, entry := range entries {
			out[i] = objectOf(
				fieldPair("name", core.StringValue(entry.Name)),
				fieldPair("data", core.BytesValue(entry.Data)),
				fieldPair("mode", core.NumberValue(float64(entry.Mode))),
			)
		}
		return core.ArrayValue(out), nil
	})

	return objectOf(
		fieldPair("create", core.FuncValue(createFn)),
		fieldPair("read", core.FuncValue(readFn)),
	)
}

package std

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/core"
)

// tempSeq ensures unique temporary file names for concurrent atomic writes.
var tempSeq atomic.Uint64

func resolveFsPath(
	scope FsScope,
	cwd string,
	args []core.HostValue,
	through func(FsScope, string, string) (string, error),
) (string, error) {
	// Read the path argument and resolve it through the scope.
	raw, ok := textFrom(argAt(args, 0))
	if !ok || raw == "" {
		return "", typeError("a path is a non-empty string")
	}
	resolved, err := through(scope, cwd, raw)
	if err != nil {
		return "", ioError(err, raw)
	}
	return resolved, nil
}

func fileKind(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeSymlink != 0:
		return "symlink"
	case mode.IsDir():
		return "directory"
	case mode.IsRegular():
		return "file"
	default:
		return "other"
	}
}

// unixToFileMode converts Unix permission and special bits (0o7777) into io/fs.FileMode.
func unixToFileMode(mode uint32) fs.FileMode {
	// Map the lower nine permission bits directly, then translate Unix special bits.
	m := fs.FileMode(mode & 0o777)
	if mode&0o4000 != 0 {
		m |= fs.ModeSetuid
	}
	if mode&0o2000 != 0 {
		m |= fs.ModeSetgid
	}
	if mode&0o1000 != 0 {
		m |= fs.ModeSticky
	}
	return m
}

// fileModeToUnix converts io/fs.FileMode permission and special bits back into Unix 0o7777 bits.
func fileModeToUnix(m fs.FileMode) uint32 {
	// Start from standard rwx bits, then restore setuid, setgid, and sticky bits.
	bits := uint32(m.Perm())
	if m&fs.ModeSetuid != 0 {
		bits |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		bits |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		bits |= 0o1000
	}
	return bits
}

func writeAtomic(path string, data []byte, mode *uint32) error {
	// Ensure the parent directory exists before creating the temporary sibling file.
	parent := filepath.Dir(path)
	if parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	seq := tempSeq.Add(1)
	temp := fmt.Sprintf("%s.tmp%d-%d", path, os.Getpid(), seq)

	return writeViaTemp(path, temp, data, mode)
}

// openTemp exclusively creates temp with the requested permission bits already applied, so a restricted file is never
// readable by others while its bytes are written. Setuid, setgid, and sticky bits wait for the chmod after the write.
func openTemp(temp string, mode *uint32) (*os.File, error) {
	// Create with the lower nine bits of the requested mode, or the default 0o666 before the umask.
	perm := fs.FileMode(0o666)
	if mode != nil {
		perm = fs.FileMode(*mode & 0o777)
	}
	return os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
}

// writeViaTemp writes data to the new file temp, applies the full mode through the open handle, and renames it onto
// path. It removes temp on any failure after creating it.
func writeViaTemp(path, temp string, data []byte, mode *uint32) error {
	// Create the temporary file already restricted to the requested permissions.
	f, err := openTemp(temp, mode)
	if err != nil {
		return err
	}

	// Write the data, then apply the full mode including special bits through the handle.
	err = func() error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		if mode != nil {
			if err := f.Chmod(unixToFileMode(*mode)); err != nil {
				return err
			}
		}
		return f.Close()
	}()
	if err != nil {
		_ = f.Close()
		_ = os.Remove(temp)
		return err
	}

	// Rename into place so readers see the old or the new file, never half of one.
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func runAsync(work func() (core.HostValue, error)) core.Returned {
	ch := make(chan core.AsyncResult, 1)
	go func() {
		v, err := work()
		ch <- core.AsyncResult{Value: v, Err: err}
		close(ch)
	}()
	return core.Pending(ch)
}

func validUTF8OrLossy(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return string([]rune(string(b)))
}

// FsNamespace constructs the host "fs" namespace: read, write, list, stat, and remove.
func FsNamespace(cwd string, secrets Secrets, scope FsScope) core.HostValue {
	// Make read(path, options), which returns a file's contents.
	readFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		// Validate path and options synchronously before spawning disk I/O.
		path, err := resolveFsPath(scope, cwd, args, FsScope.ResolveRead)
		if err != nil {
			return core.Now(core.Undefined(), err)
		}
		options := argAt(args, 1)
		encoding, hasEnc := textFrom(options)
		if !hasEnc {
			encoding, hasEnc = textFrom(fieldOf(options, "encoding"))
		}
		secret := flagFrom(fieldOf(options, "secret"))

		return runAsync(func() (core.HostValue, error) {
			// Read the file, then seal it, return its bytes, or decode it as
			// UTF-8.
			data, err := os.ReadFile(path)
			if err != nil {
				return core.Undefined(), ioError(err, path)
			}
			if secret {
				handle := secrets.Seal(data)
				zeroBytes(data)
				return core.StringValue(handle), nil
			}
			if !hasEnc {
				return core.BytesValue(data), nil
			}
			if encoding == "utf8" || encoding == "utf-8" {
				return core.StringValue(validUTF8OrLossy(data)), nil
			}
			return core.Undefined(), typeError(fmt.Sprintf("fs.read knows the encoding utf8, not %s", encoding))
		})
	})

	// Make write(path, data, options), which writes a file atomically.
	writeFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		// Validate path, payload bytes, secret handles, and optional mode before writing.
		path, err := resolveFsPath(scope, cwd, args, FsScope.ResolveWrite)
		if err != nil {
			return core.Now(core.Undefined(), err)
		}
		rawData, ok := bytesFrom(argAt(args, 1))
		if !ok {
			return core.Now(core.Undefined(), typeError("fs.write takes a string, an ArrayBuffer or a view of one"))
		}
		revealed, err := secrets.Reveal(rawData)
		if err != nil {
			return core.Now(core.Undefined(), typeError(err.Error()))
		}
		var modePtr *uint32
		if modeNum, ok := numberFrom(fieldOf(argAt(args, 2), "mode")); ok {
			masked := scope.MaskMode(uint32(modeNum))
			modePtr = &masked
		}

		return runAsync(func() (core.HostValue, error) {
			defer zeroBytes(revealed.Bytes)
			if err := writeAtomic(path, revealed.Bytes, modePtr); err != nil {
				return core.Undefined(), ioError(err, path)
			}
			return core.Undefined(), nil
		})
	})

	// Make list(path), which names the entries in a directory.
	listFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		path, err := resolveFsPath(scope, cwd, args, FsScope.ResolveDir)
		if err != nil {
			return core.Now(core.Undefined(), err)
		}
		return runAsync(func() (core.HostValue, error) {
			// Read the directory.
			entries, err := os.ReadDir(path)
			if err != nil {
				return core.Undefined(), ioError(err, "fs.list")
			}

			// os.ReadDir already returns entries sorted by filename.
			out := make([]core.HostValue, len(entries))
			for i, e := range entries {
				out[i] = objectOf(
					fieldPair("name", core.StringValue(e.Name())),
					fieldPair("type", core.StringValue(fileKind(e.Type()))),
				)
			}
			return core.ArrayValue(out), nil
		})
	})

	// Make stat(path), which describes an entry or returns null when it is
	// missing.
	statFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		path, err := resolveFsPath(scope, cwd, args, FsScope.ResolveStat)
		if err != nil {
			return core.Now(core.Undefined(), err)
		}
		return runAsync(func() (core.HostValue, error) {
			// Stat the entry without following links and describe its type, size,
			// modification time and mode.
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				return core.Null(), nil
			}
			if err != nil {
				return core.Undefined(), ioError(err, "fs.stat")
			}
			mtimeMs := float64(info.ModTime().UnixMilli())
			modeBits := fileModeToUnix(info.Mode())
			return objectOf(
				fieldPair("type", core.StringValue(fileKind(info.Mode()))),
				fieldPair("size", core.NumberValue(float64(info.Size()))),
				fieldPair("mtimeMs", core.NumberValue(mtimeMs)),
				fieldPair("mode", core.NumberValue(float64(modeBits))),
			), nil
		})
	})

	// Make remove(path, options), which deletes a file or a directory.
	removeFn := core.NewAsyncHostFunction(func(args []core.HostValue) core.Returned {
		path, err := resolveFsPath(scope, cwd, args, FsScope.ResolveRemove)
		if err != nil {
			return core.Now(core.Undefined(), err)
		}
		recursive := flagFrom(fieldOf(argAt(args, 1), "recursive"))
		return runAsync(func() (core.HostValue, error) {
			// Return false when the entry is missing, else remove a file, or a
			// directory with its contents when recursive.
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				return core.BoolValue(false), nil
			}
			if err != nil {
				return core.Undefined(), ioError(err, "fs.remove")
			}
			if !info.IsDir() {
				err = os.Remove(path)
			} else if recursive {
				err = os.RemoveAll(path)
			} else {
				err = os.Remove(path)
			}
			if err != nil {
				return core.Undefined(), ioError(err, "fs.remove")
			}
			return core.BoolValue(true), nil
		})
	})

	return objectOf(
		fieldPair("read", core.FuncValue(readFn)),
		fieldPair("write", core.FuncValue(writeFn)),
		fieldPair("list", core.FuncValue(listFn)),
		fieldPair("stat", core.FuncValue(statFn)),
		fieldPair("remove", core.FuncValue(removeFn)),
	)
}

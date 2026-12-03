package app

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// lockClipboardRoot creates the lock file and keeps it open with no
// sharing, so no other handle can open it. Windows closes the handle when
// the process exits, even on a crash.
func lockClipboardRoot(name string) (*os.File, error) {
	return openExclusive(name, syscall.OPEN_ALWAYS)
}

// clipboardRootInUse reports whether a running process holds the lock file
// open. A missing lock file means no one does; any other doubt counts as
// in use.
func clipboardRootInUse(name string) bool {
	f, err := openExclusive(name, syscall.OPEN_EXISTING)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	f.Close()
	return false
}

func openExclusive(name string, mode uint32) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, mode, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		// A held lock fails with ERROR_SHARING_VIOLATION.
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(h), name), nil
}

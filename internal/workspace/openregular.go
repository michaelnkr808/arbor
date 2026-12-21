package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// ErrNotPlainFile is OpenRegular's answer for a folder, a device, a named pipe
// or a socket.
var ErrNotPlainFile = errors.New("it is not a plain file")

// OpenRegular opens a file for reading only when it is a plain file. A link
// is followed to where it points, but what it ends at is looked at before it
// is opened: a device or a named pipe is never opened (opening one can block,
// or take over a terminal), and the open itself follows no further link and
// can't block. A file that changes between the look and the open is refused.
// A missing file gives an error that is os.ErrNotExist.
func OpenRegular(path string) (*os.File, os.FileInfo, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, nil, err
	}
	before, err := os.Lstat(real)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, before, ErrNotPlainFile
	}
	f, err := os.OpenFile(real, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || !os.SameFile(before, fi) {
		f.Close()
		return nil, fi, ErrNotPlainFile
	}
	return f, fi, nil
}

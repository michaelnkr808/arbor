package outsidecheck

import (
	"errors"
	"io"
	"os"
	"syscall"
	"time"
)

// readPlain reads at most max bytes from the start of a regular file, opened
// so that a link in the last place is refused (O_NOFOLLOW) and the kind of
// file is checked on the open handle, not on the name, so the file cannot be
// swapped for a link between the check and the read. It also gives the file's
// modification time.
func readPlain(path string, max int64) (string, time.Time, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", time.Time{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", time.Time{}, err
	}
	if !info.Mode().IsRegular() {
		return "", time.Time{}, errors.New("not a plain file")
	}
	data, err := io.ReadAll(io.LimitReader(f, max))
	return string(data), info.ModTime(), err
}

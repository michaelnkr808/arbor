//go:build linux

package gitwork

import (
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplaceAt renames from to to, both in the folder dirfd, failing
// with fs.ErrExist when to exists (renameat2 with RENAME_NOREPLACE).
func renameNoReplaceAt(dirfd int, from, to string) error {
	if err := unix.Renameat2(dirfd, from, dirfd, to, unix.RENAME_NOREPLACE); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

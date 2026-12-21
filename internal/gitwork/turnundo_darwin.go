//go:build darwin

package gitwork

import (
	"os"

	"golang.org/x/sys/unix"
)

// renameNoReplaceAt renames from to to, both in the folder dirfd, failing
// with fs.ErrExist when to exists (renameatx_np with RENAME_EXCL).
func renameNoReplaceAt(dirfd int, from, to string) error {
	if err := unix.RenameatxNp(dirfd, from, dirfd, to, unix.RENAME_EXCL); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

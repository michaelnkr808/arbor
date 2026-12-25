package musecli

import "golang.org/x/sys/unix"

var onSharedDisk = func(dir string) bool {
	var st unix.Statfs_t
	return unix.Statfs(dir, &st) != nil || st.Flags&unix.MNT_LOCAL == 0
}

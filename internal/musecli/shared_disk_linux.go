package musecli

import (
	"slices"

	"golang.org/x/sys/unix"
)

const (
	gpfsMagic     = 0x47504653
	gfs2Magic     = 0x01161970
	lustreMagic   = 0x0bd00bd0
	vboxsfMagic   = 0x786f4256
	virtiofsMagic = 0x6a656a63
)

var sharedDisks = []uint32{
	unix.NFS_SUPER_MAGIC, unix.SMB_SUPER_MAGIC, unix.SMB2_SUPER_MAGIC, unix.CIFS_SUPER_MAGIC, unix.AFS_SUPER_MAGIC, unix.AFS_FS_MAGIC,
	unix.CODA_SUPER_MAGIC, unix.CEPH_SUPER_MAGIC, unix.OCFS2_SUPER_MAGIC, unix.V9FS_MAGIC, unix.FUSE_SUPER_MAGIC,
	gpfsMagic, gfs2Magic, lustreMagic, vboxsfMagic, virtiofsMagic,
}

var onSharedDisk = func(dir string) bool {
	var st unix.Statfs_t
	return unix.Statfs(dir, &st) != nil || slices.Contains(sharedDisks, uint32(st.Type))
}

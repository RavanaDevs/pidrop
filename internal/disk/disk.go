//go:build unix

// Package disk reports free space on the filesystem holding PiDrop's data.
package disk

import "golang.org/x/sys/unix"

// Usage returns the bytes available to unprivileged users and the total
// size of the filesystem holding path.
func Usage(path string) (free, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bsize := uint64(st.Bsize) //nolint:gosec,unconvert // block size is positive; its type differs by OS
	return st.Bavail * bsize, st.Blocks * bsize, nil
}

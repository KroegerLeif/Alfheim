//go:build unix

package preflight

import (
	"fmt"
	"syscall"
)

// FreeBytes reports the bytes available to unprivileged users on the file
// system that holds path. A missing path is returned as an error wrapping
// fs.ErrNotExist.
func FreeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", path, err)
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:gosec,unconvert // field widths differ per platform; both are positive
}

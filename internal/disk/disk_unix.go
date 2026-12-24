//go:build !windows

// Package disk consulta el espacio libre.
package disk

import "golang.org/x/sys/unix"

// Free devuelve los bytes disponibles para este usuario en el disco de path.
func Free(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return clamp(uint64(st.Bavail) * uint64(st.Bsize)), nil
}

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

// Space devuelve lo libre para este usuario y el tamaño del disco de path, en bytes.
func Space(path string) (free, total int64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	size := uint64(st.Bsize)
	return clamp(uint64(st.Bavail) * size), clamp(uint64(st.Blocks) * size), nil
}

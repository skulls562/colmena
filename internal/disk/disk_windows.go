// Package disk consulta el espacio libre.
package disk

import "golang.org/x/sys/windows"

// Free devuelve los bytes disponibles para este usuario en el disco de path.
func Free(path string) (int64, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(name, &free, nil, nil); err != nil {
		return 0, err
	}
	return clamp(free), nil
}

// Space devuelve lo libre para este usuario y el tamaño del disco de path, en bytes.
func Space(path string) (free, total int64, err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var available, size uint64
	if err := windows.GetDiskFreeSpaceEx(name, &available, &size, nil); err != nil {
		return 0, 0, err
	}
	return clamp(available), clamp(size), nil
}

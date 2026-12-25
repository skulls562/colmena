package host

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var getSystemTimes = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")

// cpuTimes usa GetSystemTimes; el tiempo de núcleo ya incluye el parado.
func cpuTimes() (idle, total uint64, ok bool) {
	var i, kernel, user windows.Filetime
	r, _, _ := getSystemTimes.Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if r == 0 {
		return 0, 0, false
	}
	ticks := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	return ticks(i), ticks(kernel) + ticks(user), true
}

//go:build !linux && !windows && !darwin

package host

func cpuTimes() (idle, total uint64, ok bool) { return 0, 0, false }

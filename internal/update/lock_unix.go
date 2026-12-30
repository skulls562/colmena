//go:build !windows

package update

import (
	"errors"
	"os"
	"syscall"
)

// lockUpdate evita que dos procesos actualicen el mismo ejecutable a la vez.
func lockUpdate(path string) (func(), error) {
	for range 2 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
		if err != nil {
			return nil, err
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, ErrBusy
			}
			return nil, err
		}
		a, errA := f.Stat()
		b, errB := os.Lstat(path)
		if errA == nil && errB == nil && a.Mode().IsRegular() && os.SameFile(a, b) {
			return func() {
				_ = os.Remove(path)
				_ = f.Close()
			}, nil
		}
		f.Close()
	}
	return nil, ErrBusy
}

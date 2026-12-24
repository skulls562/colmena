//go:build unix

package doctor

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Si el juego (o un plugin) pone una tubería donde va crash-reports, el doctor no se queda esperando.
func TestAFifoInPlaceOfCrashReportsDoesNotHang(t *testing.T) {
	w, inst := direct(t)
	if err := syscall.Mkfifo(filepath.Join(inst.dir, "crash-reports"), 0o600); err != nil {
		t.Skip(err)
	}
	if err := syscall.Mkfifo(filepath.Join(inst.dir, "logs"), 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	go func() {
		w.replay(nil, true)
		w.poll()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("el doctor se quedó esperando una tubería")
	}
}

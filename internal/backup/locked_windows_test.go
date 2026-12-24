package backup

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/skulls562/colmena/internal/fault"
)

// TestLockedFiles usa un archivo abierto en exclusiva, como hacen algunos juegos.
func TestLockedFiles(t *testing.T) {
	f := setup(t, "testgame")
	f.write("mundo/session.lock", "x")
	f.write("mundo/partida.txt", "y")
	name, _ := windows.UTF16PtrFromString(filepath.Join(f.inst.Dir(), "mundo", "session.lock"))
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	must(t, err)
	open := true
	unlock := func() {
		if open {
			open = false
			_ = windows.CloseHandle(h)
		}
	}
	defer unlock()
	// Apagada no debería haber nada bloqueado: es un fallo, no un aviso.
	tk, err := f.Create(ctx, f.id, Request{})
	wantKind(t, "apagada", f.wait(tk, err), fault.KindConflict)
	f.start()
	b := f.backup(Request{})
	if b.Status != StatusReady || len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], "session.lock") {
		t.Errorf("%+v", b)
	}
	// Mientras esté bloqueado no se puede cambiar la carpeta: la restauración se deshace entera.
	f.write("mundo/partida.txt", "actual")
	tk, err = f.Restore(ctx, f.id, b.ID, RestoreOptions{})
	if err := f.wait(tk, err); !fault.Is(err, fault.KindConflict) || f.read("mundo/partida.txt") != "actual" {
		t.Errorf("%v %q", err, f.read("mundo/partida.txt"))
	}
	unlock()
	must(t, f.wait(f.Restore(ctx, f.id, b.ID, RestoreOptions{})))
	if f.read("mundo/partida.txt") != "copia\n" || f.read("mundo/session.lock") != "x" {
		t.Errorf("%q %q", f.read("mundo/partida.txt"), f.read("mundo/session.lock"))
	}
}

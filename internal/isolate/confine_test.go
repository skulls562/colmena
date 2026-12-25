package isolate

import (
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/skulls562/colmena/internal/testgame"
)

// TestRequireRefusesToRunUnconfined: con la exigencia puesta, sin confinar no arranca nada, y al quitarla sí.
func TestRequireRefusesToRunUnconfined(t *testing.T) {
	require := new(atomic.Bool)
	require.Store(true)
	iso, err := New(Options{Require: require}) // sin Confine: apagado o no disponible
	if err != nil {
		t.Fatal(err)
	}
	if iso.Confinement().Active() {
		t.Fatalf("nivel %+v", iso.Confinement())
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	spec := Spec{ID: "exige00001", Command: exe, Args: []string{testgame.Subcommand}, Env: os.Environ(), Dir: dir, Root: dir}
	if _, err := iso.Start(spec); err == nil || !strings.Contains(err.Error(), "confinado") {
		t.Fatalf("arrancó o el error no se entiende: %v", err)
	}
	require.Store(false)
	p, err := iso.Start(spec)
	if err != nil {
		t.Fatal(err)
	}
	p.Output().Close()
	_ = p.Kill()
	p.Wait()
	if err := p.Close(); err != nil {
		t.Error(err)
	}
}

package app

import (
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
)

// TestGamesNeverSeeTheOwnKeys: lo que se le pide al aislador cubre los secretos de la carpeta y la clave del dueño.
func TestGamesNeverSeeTheOwnKeys(t *testing.T) {
	dir, key, require := t.TempDir(), filepath.Join(t.TempDir(), "panel.key"), new(atomic.Bool)
	o := isolateOptions(dir, Config{TLSKey: key}, require)
	if !o.Confine || o.Require != require {
		t.Errorf("%+v", o)
	}
	if !slices.Equal(o.Hidden, []string{dir, key}) {
		t.Errorf("oculto: %q", o.Hidden)
	}
	for _, path := range []string{key, filepath.Join(dir, "session.key"), filepath.Join(dir, "colmena.db"), filepath.Join(dir, httpsKeyFile), filepath.Join(dir, SetupCodeFile)} {
		if !slices.Contains(o.Secrets, path) {
			t.Errorf("falta %s", path)
		}
	}
	if o := isolateOptions(dir, Config{NoConfine: true}, require); o.Confine || !slices.Equal(o.Hidden, []string{dir}) {
		t.Errorf("sin confinar ni clave propia: %+v", o)
	}
}

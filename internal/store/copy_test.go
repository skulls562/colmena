package store

import (
	"os"
	"path/filepath"
	"testing"
)

// La copia de antes de instalar vuelve tal cual aunque la versión nueva haya cambiado la forma de la base.
func TestCopyBeforeInstallComesBack(t *testing.T) {
	path := oldBase(t, beforeOwnership, `INSERT INTO settings (key, value) VALUES ('nota', 'de antes')`)
	if err := SaveCopy(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path + BeforeInstall); err != nil || info.Size() == 0 {
		t.Fatalf("copia: %v", err)
	}
	s, err := Open(path) // la versión nueva: migra y escribe
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "nota", "de la nueva"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	// Como si se hubiera cortado de golpe: un -wal de la nueva no puede aplicarse sobre la base de antes.
	for _, tail := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(path+tail, []byte("restos"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := RestoreCopy(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	for _, tail := range []string{"-wal", "-shm", ".tmp"} {
		if _, err := os.Stat(path + tail); !os.IsNotExist(err) {
			t.Errorf("quedó %s: %v", tail, err)
		}
	}
	db, err := openRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	var note string
	if err := db.QueryRow("SELECT (SELECT user_version FROM pragma_user_version), (SELECT value FROM settings WHERE key = 'nota')").Scan(&version, &note); err != nil ||
		version != beforeOwnership || note != "de antes" {
		t.Errorf("versión %d, nota %q, %v", version, note, err)
	}
}

func TestCopyRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "colmena.db")
	if err := SaveCopy(t.Context(), path); err == nil {
		t.Error("copió una base que no existe")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("creó una base vacía")
	}
	if err := os.WriteFile(path, []byte("la de ahora"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreCopy(t.Context(), path); err == nil {
		t.Error("restauró sin copia")
	}
	// Una copia rota no pisa la base que hay.
	if err := os.WriteFile(path+BeforeInstall, []byte("no es una base de datos, de verdad que no"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreCopy(t.Context(), path); err == nil {
		t.Error("restauró una copia rota")
	}
	if data, _ := os.ReadFile(path); string(data) != "la de ahora" {
		t.Errorf("tocó la base: %q", data)
	}
}

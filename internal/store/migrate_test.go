package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// Los operadores que ya existían conservan el permiso de cambiar archivos, marcado como heredado hasta que un
// administrador lo confirme o lo quite.
func TestOldOperatorsKeepTheModifyPermission(t *testing.T) {
	const before = 5 // la versión de la base sin el permiso
	path := filepath.Join(t.TempDir(), "vieja.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range migrations[:before] {
		if _, err := old.Exec(step); err != nil {
			t.Fatal(err)
		}
	}
	for i, role := range []Role{RoleAdmin, RoleOperator, RoleViewer} {
		if _, err := old.Exec("INSERT INTO users (id, username, password_hash, role, created_at) VALUES (?, ?, 'h', ?, ?)", fmt.Sprint(i+1), string(role), role, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := old.Exec(fmt.Sprintf("PRAGMA user_version = %d", before)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	users, err := s.Users(ctx)
	if err != nil || len(users) != 3 {
		t.Fatalf("%+v, %v", users, err)
	}
	for _, u := range users {
		if u.CanModify() != (u.Role != RoleViewer) || u.ModifyInherited != (u.Role == RoleOperator) {
			t.Errorf("%+v", u)
		}
	}
	if err := s.CreateUser(ctx, user("9", RoleOperator)); err != nil {
		t.Fatal(err)
	}
	if u, err := s.UserByID(ctx, "9"); err != nil || u.CanModify() || u.ModifyInherited {
		t.Errorf("uno nuevo empieza sin él: %+v, %v", u, err)
	}
	// Elegirlo, sea sí o no, quita la marca.
	for _, choice := range []bool{true, false} {
		if err := s.UpdateUser(ctx, "2", UserChange{Modify: &choice}); err != nil {
			t.Fatal(err)
		}
		if u, err := s.UserByID(ctx, "2"); err != nil || u.CanModify() != choice || u.ModifyInherited {
			t.Errorf("%v: %+v, %v", choice, u, err)
		}
	}
}

// Una base que tenía el asistente de IA abre igual: se van sus conversaciones, sus ajustes (con la clave) y
// su contador, y lo demás se queda.
func TestAssistantDataIsDroppedOnUpgrade(t *testing.T) {
	const before = 7 // la última versión con el asistente
	path := filepath.Join(t.TempDir(), "vieja.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range migrations[:before] {
		if _, err := old.Exec(step); err != nil {
			t.Fatal(err)
		}
	}
	seed := `INSERT INTO settings (key, value) VALUES ('assistant.settings', '{"sealed_key":"x"}'), ('assistant.usage', '{}'), ('otro', 'sigue');`
	if _, err := old.Exec(seed + fmt.Sprintf("PRAGMA user_version = %d", before)); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for key, want := range map[string]string{"assistant.settings": "", "assistant.usage": "", "otro": "sigue"} {
		if got, err := s.Setting(ctx, key); err != nil || got != want {
			t.Errorf("%s: %q %v", key, got, err)
		}
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'assistant_chats'").Scan(&n); err != nil || n != 0 {
		t.Errorf("la tabla sigue: %d %v", n, err)
	}
}

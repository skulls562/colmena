package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// Las cuentas de una base 1.0 conservan todo lo que tenían: ver y usar cada servidor según su rol.
func TestOldAccountsKeepEveryArea(t *testing.T) {
	const before = 8 // la versión 1.0: la migración siguiente es la de las áreas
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
	accounts := []struct {
		role   Role
		modify bool
	}{{RoleAdmin, false}, {RoleOperator, false}, {RoleOperator, true}, {RoleViewer, false}}
	for i, a := range accounts {
		if _, err := old.Exec("INSERT INTO users (id, username, password_hash, role, created_at, can_modify) VALUES (?, ?, 'h', ?, ?, ?)",
			fmt.Sprint(i+1), fmt.Sprint("u", i), a.role, i, a.modify); err != nil {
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
	if err != nil || len(users) != len(accounts) {
		t.Fatalf("%+v, %v", users, err)
	}
	for i, u := range users {
		a := accounts[i]
		if u.Role != a.role || u.Modify != a.modify || u.CapsOn("cualquiera") != CapsAll {
			t.Errorf("%+v", u)
		}
	}
}

func TestPermissionsPerServer(t *testing.T) {
	s := open(t)
	for _, id := range []string{"a", "b", "copia"} {
		if err := s.SaveInstance(ctx, InstanceRecord{ID: id, Config: []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	u := user("1", RoleViewer)
	u.DefaultCaps, u.Grants = CapsAll, map[string]Caps{"a": 0, "b": CapConsole}
	if err := s.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	check := func(want map[string]Caps) {
		t.Helper()
		got, err := s.UserByID(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.CreateSession(ctx, "h", got, got.CreatedAt); err != nil && err != ErrDuplicate {
			t.Fatal(err)
		}
		se, err := s.SessionByToken(ctx, "h")
		if err != nil {
			t.Fatal(err)
		}
		for id, c := range want {
			if got.CapsOn(id) != c || se.User.CapsOn(id) != c {
				t.Errorf("%s: %v / %v, quería %v", id, got.CapsOn(id), se.User.CapsOn(id), c)
			}
		}
	}
	check(map[string]Caps{"a": 0, "b": CapView | CapConsole, "nuevo": CapsAll})
	if err := s.CopyGrants(ctx, "a", "copia"); err != nil {
		t.Fatal(err)
	}
	check(map[string]Caps{"copia": 0})
	if err := s.UpdateUser(ctx, "1", UserChange{Permissions: &Permissions{Default: CapView, Servers: map[string]Caps{"b": CapPower}}}); err != nil {
		t.Fatal(err)
	}
	check(map[string]Caps{"a": CapView, "b": CapView | CapPower, "copia": CapView})
	role := RoleOperator
	if err := s.UpdateUser(ctx, "1", UserChange{Role: &role}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserByID(ctx, "1"); got.CapsOn("b") != CapView|CapPower || got.CapsOn("a") != CapView {
		t.Errorf("cambiar de rol conserva las áreas: %+v", got)
	}
	if err := s.DeleteInstance(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserByID(ctx, "1"); len(got.Grants) != 0 {
		t.Errorf("las filas se van con el servidor: %+v", got.Grants)
	}
}

func TestParseCaps(t *testing.T) {
	if c, err := ParseCaps([]string{"files"}); err != nil || !slices.Equal(c.Names(), []string{"view", "files"}) {
		t.Errorf("%v, %v", c.Names(), err)
	}
	if c, err := ParseCaps(nil); err != nil || c != 0 {
		t.Errorf("%v, %v", c, err)
	}
	if _, err := ParseCaps([]string{"todo"}); err == nil {
		t.Error("un área desconocida no vale")
	}
}

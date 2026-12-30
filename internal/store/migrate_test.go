package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const (
	withAssistant   = 7  // la última versión con el asistente de IA
	beforeOwnership = 12 // la última en la que los servidores no tenían dueño
)

// oldBase crea una base tal como la dejaba la versión que tenía esas migraciones.
func oldBase(t *testing.T, version int, seed string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vieja.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	for _, step := range migrations[:version] {
		if _, err := old.Exec(step); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := old.Exec(seed + fmt.Sprintf(";PRAGMA user_version = %d", version)); err != nil {
		t.Fatal(err)
	}
	return path
}

func openAt(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// Una base que tenía el asistente de IA abre igual: se van sus conversaciones, sus ajustes (con la clave) y
// su contador, y lo demás se queda.
func TestAssistantDataIsDroppedOnUpgrade(t *testing.T) {
	s := openAt(t, oldBase(t, withAssistant,
		`INSERT INTO settings (key, value) VALUES ('assistant.settings', '{"sealed_key":"x"}'), ('assistant.usage', '{}'), ('otro', 'sigue')`))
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

const oldAccounts = `
INSERT INTO users (id, username, password_hash, role, created_at, can_modify, modify_inherited, default_caps) VALUES
	('segundo', 'segundo', 'h', 'admin', 20, 0, 0, 63),
	('primero', 'primero', 'h', 'admin', 10, 0, 0, 63),
	('ascendida', 'ascendida', 'h', 'admin', 30, 0, 0, 0),
	('todo', 'todo', 'h', 'operator', 40, 1, 1, 63),
	('mira', 'mira', 'h', 'viewer', 50, 0, 0, 63),
	('una', 'una', 'h', 'operator', 60, 0, 0, 0),
	('menos', 'menos', 'h', 'viewer', 70, 0, 0, 5),
	('nueva', 'nueva', 'h', 'viewer', 80, 0, 0, 0);
INSERT INTO instances (id, config, created_at, updated_at) VALUES ('a', '{"n":1}', 1, 1), ('b', '{"n":2}', 2, 2);
INSERT INTO user_grants (user_id, instance_id, caps) VALUES
	('una', 'b', 9), ('menos', 'a', 0), ('ascendida', 'a', 1), ('primero', 'a', 0);
INSERT INTO account_invites (id, token_hash, label, role, can_modify, default_caps, grants, created_by, created_at, expires_at, used_at) VALUES
	('pendiente', 'x', '', 'viewer', 0, 63, '{}', 'primero', 1, 99999999999999, NULL),
	('gastada', 'y', '', 'viewer', 0, 63, '{}', 'primero', 1, 99999999999999, 5);
INSERT INTO audit (ts, user, ip, action, target, detail, ok) VALUES (1, 'una', '', 'instance.start', 'b', '', 1), (2, 'una', '', 'instance.start', 'borrado', '', 1);
INSERT INTO webhooks (id, instance_id, data, created_at) VALUES ('w', NULL, '{"name":"Discord"}', 1)`

func TestServersPassToTheOldestAdminAndNobodyLosesAccess(t *testing.T) {
	path := oldBase(t, beforeOwnership, oldAccounts)
	s := openAt(t, path)
	all := Grant{Caps: CapsAll, Level: LevelOperator, Modify: true}
	want := map[string]struct {
		role   Role
		grants map[string]Grant
	}{
		"primero":   {RoleOwner, nil},
		"segundo":   {RoleMember, map[string]Grant{"a": all, "b": all}}, // ya no administra, pero sigue entrando
		"ascendida": {RoleMember, map[string]Grant{"a": all, "b": all}}, // sus filas de antes de ascender no contaban
		"todo":      {RoleMember, map[string]Grant{"a": all, "b": all}},
		"mira":      {RoleMember, map[string]Grant{"a": {Caps: CapsAll, Level: LevelViewer}, "b": {Caps: CapsAll, Level: LevelViewer}}},
		"una":       {RoleMember, map[string]Grant{"b": {Caps: CapView | CapFiles, Level: LevelOperator}}},
		"menos":     {RoleMember, map[string]Grant{"b": {Caps: CapView | CapConsole, Level: LevelViewer}}}, // «a» se le escondió a propósito
		"nueva":     {RoleMember, nil},
	}
	users, err := s.Users(ctx)
	if err != nil || len(users) != len(want) {
		t.Fatalf("%d cuentas, %v", len(users), err)
	}
	for _, u := range users {
		w := want[u.ID]
		if u.Role != w.role || len(u.Grants) != len(w.grants) || u.Owns("a") != (u.ID == "primero") || u.Owns("b") != (u.ID == "primero") {
			t.Errorf("%+v", u)
		}
		for id, g := range w.grants {
			if u.Grants[id] != g {
				t.Errorf("%s en %s: %+v, quería %+v", u.ID, id, u.Grants[id], g)
			}
		}
		if u.Removing {
			t.Errorf("%+v", u)
		}
	}
	list, err := s.Instances(ctx)
	if err != nil || len(list) != 2 || string(list[0].Config) != `{"n":1}` || list[1].Owner != "primero" {
		t.Errorf("%+v %v", list, err)
	}
	if entries, err := s.AuditOf(ctx, "b", 10); err != nil || len(entries) != 1 || entries[0].User != "una" {
		t.Errorf("%+v %v", entries, err)
	}
	if hook, err := s.Doc(ctx, Webhooks, "w"); err != nil || string(hook.Data) != `{"name":"Discord","owner":"primero"}` {
		t.Errorf("%s %v", hook.Data, err)
	}
	if v, err := s.Setting(ctx, "shares.review"); err != nil || v != "primero" {
		t.Errorf("falta avisar al dueño: %q %v", v, err)
	}
	var broken int
	if err := s.db.QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil || broken != 0 {
		t.Errorf("%d referencias rotas, %v", broken, err)
	}

	// La base de antes queda guardada entera y sirve para volver.
	kept, err := sql.Open("sqlite", path+BeforeUpgrade)
	if err != nil {
		t.Fatal(err)
	}
	defer kept.Close()
	var version, accounts int
	if err := kept.QueryRow("SELECT (SELECT user_version FROM pragma_user_version), (SELECT count(*) FROM users WHERE role = 'operator')").Scan(&version, &accounts); err != nil ||
		version != beforeOwnership || accounts != 2 {
		t.Errorf("versión %d con %d operadores, %v", version, accounts, err)
	}
}

func TestSingleAdminUpgradeHasNothingToReview(t *testing.T) {
	path := oldBase(t, beforeOwnership, `INSERT INTO users (id, username, password_hash, role, created_at, default_caps) VALUES ('1', 'yo', 'h', 'admin', 1, 63);
		INSERT INTO instances (id, config, created_at, updated_at) VALUES ('a', '{}', 1, 1)`)
	s := openAt(t, path)
	if v, err := s.Setting(ctx, "shares.review"); err != nil || v != "" {
		t.Errorf("%q %v", v, err)
	}
	if !byID(t, s, "1").Owns("a") {
		t.Error("su servidor debía seguir siendo suyo")
	}
	s.Close()
	before, err := os.Stat(path + BeforeUpgrade)
	if err != nil {
		t.Fatal(err)
	}
	openAt(t, path)
	if after, err := os.Stat(path + BeforeUpgrade); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("abrir sin nada que actualizar no debe pisar la copia: %v", err)
	}
}

// Sin cuentas los servidores quedan de nadie, y la primera los recoge.
func TestTheFirstAccountAdoptsServersOfNobody(t *testing.T) {
	s := openAt(t, oldBase(t, beforeOwnership, "INSERT INTO instances (id, config, created_at, updated_at) VALUES ('a', '{}', 1, 1)"))
	if n, err := s.Ownerless(ctx); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if err := s.CreateFirstUser(ctx, user("1", RoleOwner)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Ownerless(ctx); err != nil || n != 0 || !byID(t, s, "1").Owns("a") {
		t.Errorf("%d %v", n, err)
	}
}

// En la migración a cuentas iguales, una cuenta no administradora con un Drive viejo no roba la nube ni su clave,
// y una cuenta suspendida no conserva sesiones viejas.
func TestMigration14ClearsStaleDriveAndSuspendedSessions(t *testing.T) {
	const beforeNoAdmin = 13
	seed := `
INSERT INTO users (id, username, password_hash, role, created_at, suspended) VALUES
	('jefa', 'jefa', 'h', 'admin', 10, 0),
	('normal', 'normal', 'h', 'viewer', 20, 0),
	('suspendida', 'suspendida', 'h', 'viewer', 30, 1);
INSERT INTO sessions (token_hash, user_id, created_at, last_seen) VALUES ('tok', 'suspendida', 1, 1);
INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at) VALUES
	('normal', 'sub-normal', 'n@e.com', 'viejo', 'ok', 100);
INSERT INTO settings (key, value) VALUES ('cloud.key', 'cifrada');`
	s := openAt(t, oldBase(t, beforeNoAdmin, seed))
	if owner, err := s.Setting(ctx, "cloud.owner"); err != nil || owner != "jefa" {
		t.Fatalf("cloud.owner = %q %v; quería jefa", owner, err)
	}
	if g, err := s.GoogleByUser(ctx, "normal"); err != nil || g.DriveState != DriveOff || g.SealedRefresh != "" {
		t.Fatalf("Drive viejo no limpiado: %+v %v", g, err)
	}
	if _, err := s.SessionByToken(ctx, "tok"); err != ErrNotFound {
		t.Fatalf("sesión de suspendida sigue viva: %v", err)
	}

	// Sin clave ni Drive de administradores, un Drive viejo de una cuenta normal también se limpia (NULL en cloud.owner).
	seedNoCloud := `
INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('jefa', 'jefa', 'h', 'admin', 10), ('normal', 'normal', 'h', 'viewer', 20);
INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at) VALUES ('normal', 'sub-normal', 'n@e.com', 'viejo', 'ok', 100);`
	s2 := openAt(t, oldBase(t, beforeNoAdmin, seedNoCloud))
	if g, err := s2.GoogleByUser(ctx, "normal"); err != nil || g.DriveState != DriveOff || g.SealedRefresh != "" {
		t.Fatalf("Drive viejo sin cloud.owner no limpiado: %+v %v", g, err)
	}
	if owner, err := s2.Setting(ctx, "cloud.owner"); err != nil || owner != "" {
		t.Fatalf("cloud.owner = %q %v; quería vacío", owner, err)
	}
}

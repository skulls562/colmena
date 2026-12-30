package store

import "testing"

// beforeEquals es la última versión con administradores, topes e invitaciones.
const beforeEquals = 13

// La administradora más antigua queda como dueña del equipo, nadie pierde servidores ni lo compartido y la nube sigue
// siendo de quien la usaba.
func TestTheOldestAdminBecomesTheMachineOwner(t *testing.T) {
	s := openAt(t, oldBase(t, beforeEquals, `
		INSERT INTO users (id, username, password_hash, role, created_at, max_servers, suspended, unreviewed) VALUES
			('segundo', 'segundo', 'h', 'admin', 20, 2, 0, 0), ('primero', 'primero', 'h', 'admin', 10, 2, 0, 0),
			('ana', 'ana', 'h', 'viewer', 30, 0, 1, 1);
		INSERT INTO instances (id, config, created_at, updated_at, owner_id) VALUES ('a', '{}', 1, 1, 'segundo'), ('b', '{}', 2, 2, 'ana');
		INSERT INTO user_grants (user_id, instance_id, caps, level) VALUES ('ana', 'a', 1, 'viewer');
		INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at) VALUES
			('primero', 's1', 'a@x', 'viejo', 'ok', 1), ('segundo', 's2', 'b@x', 'nuevo', 'ok', 2);
		INSERT INTO settings (key, value) VALUES ('cloud.key', 'sellada')`))
	for id, role := range map[string]Role{"primero": RoleOwner, "segundo": RoleMember, "ana": RoleMember} {
		if u := byID(t, s, id); u.Role != role || u.Removing {
			t.Errorf("%s: %+v", id, u)
		}
	}
	if !byID(t, s, "segundo").Owns("a") || !byID(t, s, "ana").Owns("b") || byID(t, s, "ana").CapsOn("a") != CapView {
		t.Error("alguien perdió un servidor o lo que le compartían")
	}
	if id, err := s.Setting(ctx, "cloud.owner"); err != nil || id != "segundo" {
		t.Errorf("la nube: %q %v", id, err)
	}
	if g, err := s.GoogleByUser(ctx, "primero"); err != nil || g.DriveState != DriveOff || g.SealedRefresh != "" {
		t.Errorf("el permiso que sobraba: %+v %v", g, err)
	}
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'account_invites'").Scan(&n); err != nil || n != 0 {
		t.Errorf("la tabla de invitaciones sigue: %d %v", n, err)
	}
}

// Una clave de la nube sin dueña anotada no queda libre: la leería cualquiera.
func TestALooseCloudKeyGoesToTheMachineOwner(t *testing.T) {
	s := openAt(t, oldBase(t, beforeEquals, `
		INSERT INTO users (id, username, password_hash, role, created_at) VALUES ('1', 'yo', 'h', 'admin', 1);
		INSERT INTO settings (key, value) VALUES ('cloud.key', 'sellada')`))
	if id, err := s.Setting(ctx, "cloud.owner"); err != nil || id != "1" {
		t.Errorf("%q %v", id, err)
	}
}

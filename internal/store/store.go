// Package store guarda los datos de Colmena en SQLite: usuarios, sesiones, instancias,
// métricas y auditoría. Es la única capa que escribe SQL.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite" // registra el controlador "sqlite" (sin CGO)
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	// ErrNotFound indica que el registro no existe.
	ErrNotFound = errors.New("no existe")
	// ErrDuplicate indica que ya hay un registro con ese valor único.
	ErrDuplicate = errors.New("ya existe")
	// ErrMachineOwner protege a la cuenta dueña del equipo.
	ErrMachineOwner = errors.New("la cuenta dueña del equipo no se puede quitar")
	// ErrNotSetUp indica que todavía no hay ningún usuario.
	ErrNotSetUp = errors.New("todavía no hay ninguna cuenta; crea la primera")
	// ErrTooManyUsers frena el alta masiva.
	ErrTooManyUsers = errors.New("hoy ya se crearon demasiadas cuentas en este equipo; prueba mañana")
	// ErrOwnsServers impide borrar una cuenta que todavía tiene servidores.
	ErrOwnsServers = errors.New("esa cuenta todavía tiene servidores")
	// ErrGoogleLinked indica que esa cuenta de Google ya es de otro usuario.
	ErrGoogleLinked = errors.New("esa cuenta de Google ya tiene usuario")
	// ErrAlreadySetup indica que ya hay usuarios.
	ErrAlreadySetup = errors.New("ya hay usuarios")
)

// Store es el acceso a la base de datos. Se puede usar desde varias goroutines.
type Store struct{ db *sql.DB }

// Cada elemento lleva la base de la versión i a la i+1. Nunca se editan: se añaden.
var migrations = []string{`
CREATE TABLE users (
	id TEXT PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL CHECK (role IN ('admin','operator','viewer')),
	created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	last_seen INTEGER NOT NULL
) STRICT;
CREATE INDEX sessions_user ON sessions(user_id);
CREATE TABLE instances (
	id TEXT PRIMARY KEY,
	config TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
) STRICT;
CREATE TABLE metrics (
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	ts INTEGER NOT NULL,
	cpu REAL NOT NULL,
	ram_mb INTEGER NOT NULL,
	players INTEGER NOT NULL,
	PRIMARY KEY (instance_id, ts)
) STRICT, WITHOUT ROWID;
CREATE INDEX metrics_ts ON metrics(ts);
CREATE TABLE audit (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	user TEXT NOT NULL,
	ip TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT NOT NULL,
	detail TEXT NOT NULL,
	ok INTEGER NOT NULL
) STRICT;
CREATE INDEX audit_ts ON audit(ts);
`, `
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
) STRICT;
CREATE TABLE totp (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	secret TEXT NOT NULL,
	confirmed INTEGER NOT NULL,
	last_step INTEGER NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE recovery_codes (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	code_hash TEXT NOT NULL,
	PRIMARY KEY (user_id, code_hash)
) STRICT, WITHOUT ROWID;
CREATE TABLE backups (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX backups_instance ON backups(instance_id, created_at);
CREATE TABLE backup_settings (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE schedules (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX schedules_instance ON schedules(instance_id, created_at);
CREATE TABLE webhooks (
	id TEXT PRIMARY KEY,
	instance_id TEXT REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
CREATE TABLE schedule_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	schedule_id TEXT NOT NULL REFERENCES schedules(id) ON DELETE CASCADE,
	data TEXT NOT NULL
) STRICT;
CREATE INDEX schedule_runs_schedule ON schedule_runs(schedule_id, id);
`, `
CREATE TABLE access_allow (
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	ip TEXT NOT NULL,
	approved_by TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (instance_id, name, ip)
) STRICT, WITHOUT ROWID;
CREATE TABLE access_denied (
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	ip TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (instance_id, name, ip)
) STRICT, WITHOUT ROWID;
CREATE TABLE access_requests (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	ip TEXT NOT NULL,
	via TEXT NOT NULL,
	invite TEXT,
	attempts INTEGER NOT NULL,
	first_at INTEGER NOT NULL,
	last_at INTEGER NOT NULL,
	UNIQUE (instance_id, name, ip)
) STRICT;
CREATE TABLE access_sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	ip TEXT NOT NULL,
	via TEXT NOT NULL,
	started_at INTEGER NOT NULL,
	ended_at INTEGER
) STRICT;
CREATE INDEX access_sessions_instance ON access_sessions(instance_id, started_at);
CREATE TABLE access_invites (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	code_hash TEXT NOT NULL UNIQUE,
	label TEXT NOT NULL,
	created_by TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	used_at INTEGER
) STRICT;
CREATE INDEX access_invites_instance ON access_invites(instance_id, created_at);
CREATE TABLE instance_tunnels (
	instance_id TEXT PRIMARY KEY REFERENCES instances(id) ON DELETE CASCADE,
	subdomain TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL
) STRICT;
`, `
CREATE TABLE assistant_chats (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
`, `
CREATE TABLE minecraft_updates (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX minecraft_updates_instance ON minecraft_updates(instance_id, created_at);
CREATE TABLE minecraft_staging (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
`, `
-- Los operadores de antes ya podían cambiar archivos: lo conservan, marcado para que un administrador lo revise.
ALTER TABLE users ADD COLUMN can_modify INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN modify_inherited INTEGER NOT NULL DEFAULT 0;
UPDATE users SET can_modify = 1, modify_inherited = 1 WHERE role = 'operator';
`, `
CREATE TABLE push_subscriptions (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	sealed TEXT NOT NULL,
	seen_at INTEGER NOT NULL
) STRICT;
CREATE INDEX push_subscriptions_user ON push_subscriptions(user_id);
`, `
-- La 1.0 sale sin asistente de IA: se borran sus conversaciones, sus ajustes (con la clave cifrada) y su contador.
DROP TABLE assistant_chats;
DELETE FROM settings WHERE key IN ('assistant.settings', 'assistant.usage');
`, `
-- Áreas por servidor. Las cuentas de antes conservan todo lo que tenían (63 = las seis áreas).
ALTER TABLE users ADD COLUMN default_caps INTEGER NOT NULL DEFAULT 0;
UPDATE users SET default_caps = 63;
CREATE TABLE user_grants (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	caps INTEGER NOT NULL CHECK (caps BETWEEN 0 AND 63),
	PRIMARY KEY (user_id, instance_id)
) STRICT, WITHOUT ROWID;
`, `
-- Invitaciones para crear una cuenta de Colmena. access_invites es otra cosa: la portería del juego.
CREATE TABLE account_invites (
	id TEXT PRIMARY KEY,
	token_hash TEXT NOT NULL UNIQUE,
	label TEXT NOT NULL,
	role TEXT NOT NULL CHECK (role IN ('operator','viewer')),
	can_modify INTEGER NOT NULL,
	default_caps INTEGER NOT NULL,
	grants TEXT NOT NULL,
	created_by TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	used_at INTEGER
) STRICT;
`, `
-- Perfil: solo adorno y preferencias. Sin fila, los valores de siempre.
CREATE TABLE profiles (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	display_name TEXT NOT NULL DEFAULT '',
	accent TEXT NOT NULL DEFAULT '',
	lang TEXT NOT NULL DEFAULT '',
	home TEXT NOT NULL DEFAULT '',
	avatar_at INTEGER NOT NULL DEFAULT 0
) STRICT;
`, `
-- Cuenta de Google vinculada. Solo se guarda el token de renovación si trae Drive, y cifrado.
CREATE TABLE google_accounts (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	sub TEXT NOT NULL UNIQUE,
	email TEXT NOT NULL,
	sealed_refresh TEXT NOT NULL DEFAULT '',
	drive_state TEXT NOT NULL DEFAULT 'off' CHECK (drive_state IN ('off','ok','broken')),
	linked_at INTEGER NOT NULL
) STRICT;
`, `
-- Cada servidor tiene dueño y las filas de user_grants son lo que él comparte. Todo lo que había pasa al
-- administrador más antiguo y nadie deja de ver lo que veía: lo que cada cuenta alcanzaba por su rol, sus áreas por
-- defecto o ser administradora queda escrito como una fila en cada servidor que ya existe.
ALTER TABLE instances ADD COLUMN owner_id TEXT REFERENCES users(id) ON DELETE RESTRICT;
CREATE INDEX instances_owner ON instances(owner_id);
UPDATE instances SET owner_id = (SELECT id FROM users WHERE role = 'admin' ORDER BY created_at, rowid LIMIT 1);

ALTER TABLE users ADD COLUMN can_create INTEGER NOT NULL DEFAULT 1;
ALTER TABLE users ADD COLUMN max_servers INTEGER NOT NULL DEFAULT 2;
ALTER TABLE users ADD COLUMN max_ram_mb INTEGER NOT NULL DEFAULT 4096;
ALTER TABLE users ADD COLUMN suspended INTEGER NOT NULL DEFAULT 0;
-- unreviewed: se registró sola y ningún administrador la ha mirado. Las que no veían nada seguían esperando.
ALTER TABLE users ADD COLUMN unreviewed INTEGER NOT NULL DEFAULT 0;
UPDATE users SET unreviewed = 1 WHERE role <> 'admin' AND default_caps & 1 = 0
	AND NOT EXISTS (SELECT 1 FROM user_grants g WHERE g.user_id = users.id AND g.caps & 1 <> 0);

ALTER TABLE user_grants ADD COLUMN level TEXT NOT NULL DEFAULT 'viewer' CHECK (level IN ('viewer','operator'));
ALTER TABLE user_grants ADD COLUMN can_modify INTEGER NOT NULL DEFAULT 0;
-- Las filas de un administrador no contaban: lo veía todo.
DELETE FROM user_grants WHERE user_id IN (SELECT id FROM users WHERE role = 'admin');
INSERT INTO user_grants (user_id, instance_id, caps)
	SELECT u.id, i.id, CASE u.role WHEN 'admin' THEN 63 ELSE u.default_caps END FROM users u, instances i
	WHERE (u.role = 'admin' OR u.default_caps & 1 <> 0) AND u.id IS NOT i.owner_id
	AND NOT EXISTS (SELECT 1 FROM user_grants g WHERE g.user_id = u.id AND g.instance_id = i.id);
DELETE FROM user_grants WHERE caps & 1 = 0;
UPDATE user_grants SET
	level = CASE WHEN (SELECT role FROM users WHERE id = user_id) = 'viewer' THEN 'viewer' ELSE 'operator' END,
	can_modify = (SELECT role = 'admin' OR (role = 'operator' AND can_modify = 1) FROM users WHERE id = user_id);
-- El dueño ve a quién le quedó acceso hasta que lo revise.
INSERT INTO settings (key, value) SELECT 'shares.review', owner_id FROM instances
	WHERE owner_id IS NOT NULL AND EXISTS (SELECT 1 FROM user_grants) LIMIT 1;

-- Desde aquí el rol solo separa a quien administra el equipo; 'viewer' es cualquier otra cuenta.
UPDATE users SET role = 'viewer' WHERE role = 'operator';
UPDATE users SET default_caps = 0, can_modify = 0, modify_inherited = 0;
-- Las invitaciones pendientes prometían servidores que ahora solo comparte su dueño.
DELETE FROM account_invites WHERE used_at IS NULL;

ALTER TABLE audit ADD COLUMN instance_id TEXT;
UPDATE audit SET instance_id = target WHERE target IN (SELECT id FROM instances)
	AND action NOT IN ('setup','register','login','logout','password.change','totp.begin','totp.enable','totp.disable','totp.codes','totp.reset',
		'google.link','google.link.begin','google.unlink','user.create','user.update','user.delete','invite.create','invite.revoke','invite.use',
		'settings.curseforge','settings.folders','settings.google','settings.security','settings.textures','settings.updates','update.apply',
		'firewall.allow','tunnel.pair','tunnel.pause','tunnel.unpair','cloud.disconnect','cloud.key.create','cloud.key.import','cloud.key.show',
		'push.enable','push.disable');
CREATE INDEX audit_instance ON audit(instance_id, id);

UPDATE webhooks SET data = json_set(data, '$.owner',
	(SELECT id FROM users WHERE role = 'admin' ORDER BY created_at, rowid LIMIT 1));
`, `
-- No hay administradores: todas las cuentas son iguales. La más antigua de las que administraban es la dueña del
-- equipo, y nadie pierde servidores ni lo que le comparten.
-- La nube sigue siendo de quien la usaba o, si solo quedaba la clave, de la dueña del equipo: libre, cualquiera podría
-- leerla. Solo cuentan cuentas que administraban: las demás nunca podían usar Drive.
INSERT INTO settings (key, value)
	SELECT 'cloud.owner', coalesce(
		(SELECT user_id FROM google_accounts WHERE drive_state <> 'off' AND user_id IN (SELECT id FROM users WHERE role = 'admin') ORDER BY drive_state <> 'ok', linked_at DESC LIMIT 1),
		(SELECT id FROM users WHERE role = 'admin' ORDER BY created_at, rowid LIMIT 1))
	WHERE EXISTS (SELECT 1 FROM users WHERE role = 'admin') AND (
		EXISTS (SELECT 1 FROM google_accounts WHERE drive_state <> 'off' AND user_id IN (SELECT id FROM users WHERE role = 'admin')) OR EXISTS (SELECT 1 FROM settings WHERE key = 'cloud.key' AND value <> ''))
	ON CONFLICT (key) DO UPDATE SET value = CASE WHEN settings.value = '' THEN excluded.value ELSE settings.value END;
UPDATE google_accounts SET sealed_refresh = '', drive_state = 'off'
	WHERE user_id IS NOT (SELECT value FROM settings WHERE key = 'cloud.owner' AND value <> '');
UPDATE users SET role = 'viewer'
	WHERE role = 'admin' AND id <> (SELECT id FROM users WHERE role = 'admin' ORDER BY created_at, rowid LIMIT 1);
CREATE UNIQUE INDEX users_machine_owner ON users(role) WHERE role = 'admin';
DROP TABLE account_invites;
ALTER TABLE users DROP COLUMN can_create;
ALTER TABLE users DROP COLUMN max_servers;
ALTER TABLE users DROP COLUMN max_ram_mb;
ALTER TABLE users DROP COLUMN unreviewed;
ALTER TABLE users RENAME COLUMN suspended TO removing;
DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE removing = 1);
UPDATE users SET removing = 0;
`, `
-- Cuentas cuyo nombre es un correo que se comprobó (con un código o por Google): solo esas se recuperan por correo.
CREATE TABLE verified_emails (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
`, `
-- Lo que sabe este equipo de cada servidor que se sincroniza con otros de la misma persona (paquete tandem).
CREATE TABLE sync_servers (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
`, `
-- Prestar un servidor a otra persona (paquete loan). La identidad de cada cuenta va cifrada con la clave de Colmena; de los
-- amigos solo se guardan sus claves públicas. loans dice de cada servidor si está prestado y qué falta por revisar.
CREATE TABLE friend_keys (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	sealed TEXT NOT NULL
) STRICT, WITHOUT ROWID;
CREATE TABLE friends (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	name TEXT NOT NULL,
	code TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, id)
) STRICT, WITHOUT ROWID;
CREATE TABLE loans (
	id TEXT PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
	data TEXT NOT NULL,
	created_at INTEGER NOT NULL
) STRICT;
`, `
-- Conjuntos de mods y plugins de cada cuenta (paquete mc/sets). items es la lista en JSON, en su orden; rev sube con cada
-- cambio, para que dos pestañas no se pisen.
CREATE TABLE mod_sets (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	software TEXT NOT NULL,
	mc_version TEXT NOT NULL,
	items TEXT NOT NULL,
	rev INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX mod_sets_user ON mod_sets (user_id, updated_at);
`, `
-- Copias en Dropbox u OneDrive. Google Drive sigue en google_accounts: quien lo usa no nota nada. Una cuenta usa una
-- sola nube (store.SaveCloudLink y LinkGoogle). El token de renovación va cifrado.
CREATE TABLE cloud_links (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	provider TEXT NOT NULL CHECK (provider IN ('dropbox','onedrive')),
	account TEXT NOT NULL,
	sealed TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('ok','broken')),
	drive_id TEXT NOT NULL DEFAULT '',
	drive_type TEXT NOT NULL DEFAULT '',
	root_id TEXT NOT NULL DEFAULT '',
	linked_at INTEGER NOT NULL
) STRICT;
`}

// firstNote son datos que una migración borra y que hace falta apuntar justo antes de aplicarla. La clave es su índice.
// Las bases que ya la habían pasado no los tienen: no se inventan.
var firstNote = map[int]string{
	// La 14 deja a las demás administradoras como cuentas normales, con acceso total a los servidores de antes. Si a quien
	// administraba se le exigía la verificación en dos pasos, se sigue exigiendo: ahora, a todas las cuentas.
	// Y las que no administraban pasan a poder crear servidores: la dueña del equipo lo ve hasta que lo revise.
	13: `
UPDATE settings SET value = value || ',member' WHERE key = 'totp_required_roles' AND instr(',' || value || ',', ',admin,') > 0
	AND (SELECT count(*) FROM users WHERE role = 'admin') > 1;
INSERT OR IGNORE INTO settings (key, value)
	SELECT 'accounts.review', json_group_array(id) FROM users
	WHERE role <> 'admin' AND EXISTS (SELECT 1 FROM users WHERE role = 'admin') HAVING count(*) > 0;
`,
}

// Open abre (o crea) la base de datos en path y aplica las migraciones pendientes.
func Open(path string) (*Store, error) {
	db, err := openRaw(path)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(path); err != nil {
		db.Close()
		return nil, fmt.Errorf("preparar la base de datos: %w", err)
	}
	return s, nil
}

// openRaw abre la base sin tocar su forma.
func openRaw(path string) (*sql.DB, error) {
	pragmas := url.Values{"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)", "foreign_keys(1)", "synchronous(NORMAL)"},
		"_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", dsn(path, pragmas.Encode()))
	if err != nil {
		return nil, fmt.Errorf("abrir la base de datos: %w", err)
	}
	// Una sola conexión evita bloqueos entre escrituras; la carga de un panel es pequeña.
	db.SetMaxOpenConns(1)
	return db, nil
}

func dsn(path, query string) string {
	return (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath(), RawQuery: query}).String()
}

func (s *Store) migrate(path string) error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 0 {
		return fmt.Errorf("la base está dañada: dice ser de la versión %d", version)
	}
	if version > len(migrations) {
		return fmt.Errorf("la base es de una versión más nueva de Colmena (%d)", version)
	}
	if version > 0 && version < len(migrations) {
		if err := copyTo(context.Background(), s.db, path+BeforeUpgrade); err != nil {
			return fmt.Errorf("copiar la base antes de actualizarla: %w", err)
		}
	}
	for i := version; i < len(migrations); i++ {
		err := s.tx(context.Background(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(firstNote[i] + migrations[i]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("migración %d: %w", i+1, err)
		}
	}
	return nil
}

// Compact reescribe el archivo entero. SQLite no borra lo que se cambia o se elimina: lo deja en huecos
// del archivo, donde se puede leer hasta que algo caiga encima. Necesita sitio libre para otra copia.
func (s *Store) Compact(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("reescribir la base de datos: %w", err)
	}
	// Lo nuevo está aún en el archivo -wal, junto a lo que se quería quitar.
	return s.Sync(ctx)
}

// Sync asegura en el disco todo lo guardado hasta ahora. En lo normal un apagón puede deshacer lo de los últimos
// segundos; hace falta antes de borrar algo que solo la base de datos sabe dónde está.
func (s *Store) Sync(ctx context.Context) error {
	var busy, pages, moved int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &pages, &moved); err != nil {
		return fmt.Errorf("vaciar el registro de la base de datos: %w", err)
	}
	if busy != 0 {
		return errors.New("otro programa está usando la base de datos")
	}
	return nil
}

// Close cierra la base de datos.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // tras Commit no hace nada
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// mapError traduce los errores de SQLite a los de este paquete.
func mapError(err error) error {
	var se *sqlite.Error
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case errors.As(err, &se) && (se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || se.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY):
		return ErrDuplicate
	}
	return err
}

func needRow(res sql.Result, err error) error {
	if err != nil {
		return mapError(err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

func toTime(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

// Purge borra métricas, auditoría y sesiones vencidas.
func (s *Store) Purge(ctx context.Context, metricsBefore, auditBefore, sessionsIdleSince, sessionsCreatedBefore time.Time) error {
	steps := []struct {
		query string
		args  []any
	}{
		{"DELETE FROM metrics WHERE ts < ?", []any{metricsBefore.UnixMilli()}},
		{"DELETE FROM audit WHERE ts < ?", []any{auditBefore.UnixMilli()}},
		{"DELETE FROM sessions WHERE last_seen < ? OR created_at < ?", []any{sessionsIdleSince.UnixMilli(), sessionsCreatedBefore.UnixMilli()}},
	}
	var errs []error
	for _, st := range steps {
		if _, err := s.db.ExecContext(ctx, st.query, st.args...); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", strings.Fields(st.query)[2], err))
		}
	}
	return errors.Join(errs...)
}

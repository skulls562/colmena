package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Role separa a quien administra el equipo de las demás cuentas. No da nada en los servidores: eso lo dicen su dueño
// y lo que comparte.
type Role string

// Roles.
const (
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
)

// storedMember es como se guarda RoleMember: la columna solo admite los nombres de antes de que hubiera dueños.
const storedMember = "viewer"

// Valid indica si el rol existe.
func (r Role) Valid() bool { return r == RoleMember || r == RoleAdmin }

// Value implementa driver.Valuer.
func (r Role) Value() (driver.Value, error) {
	switch r {
	case RoleMember:
		return storedMember, nil
	case RoleAdmin:
		return string(r), nil
	}
	return nil, fmt.Errorf("el rol %q no existe", string(r))
}

// Scan implementa sql.Scanner. Lo que no sea administrador es una cuenta cualquiera.
func (r *Role) Scan(src any) error {
	name, ok := src.(string)
	if !ok {
		return fmt.Errorf("leer un rol de %T", src)
	}
	*r = RoleMember
	if name == string(RoleAdmin) {
		*r = RoleAdmin
	}
	return nil
}

// Límites con los que nace una cuenta.
const (
	DefaultMaxServers = 2
	DefaultMaxRAMMB   = 4096
)

// User es una cuenta. PasswordHash nunca sale de la capa de autenticación.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	Role         Role
	CreatedAt    time.Time
	// CanCreate deja crear servidores, hasta MaxServers y con MaxRAMMB repartida entre todos. A quien administra el
	// equipo no le cuentan los límites.
	CanCreate  bool
	MaxServers int
	MaxRAMMB   int
	// Suspended no puede entrar ni tener servidores en marcha.
	Suspended bool
	// Unreviewed se registró sola y ningún administrador la ha mirado.
	Unreviewed bool
	// Owned son sus servidores y Grants, lo que le comparten de los de otros. Para saber qué alcanza, CapsOn y ReachOn.
	Owned  map[string]bool
	Grants map[string]Grant
}

// Creates indica si la cuenta puede crear servidores.
func (u User) Creates() bool { return !u.Suspended && (u.CanCreate || u.Role == RoleAdmin) }

const userColumns = "id, username, password_hash, role, created_at, can_create, max_servers, max_ram_mb, suspended, unreviewed"

// selectUser es lo que se lee de una cuenta, con sus servidores y lo que le comparten. table es el nombre de users en
// la consulta.
func selectUser(table string) string {
	columns := strings.Split(userColumns, ", ")
	for i := range columns {
		columns[i] = table + "." + columns[i]
	}
	return strings.Join(columns, ", ") + `,
		(SELECT json_group_object(id, json('true')) FROM instances WHERE owner_id = ` + table + `.id),
		(SELECT json_group_object(instance_id, json_object('caps', caps, 'level', level, 'modify', json(iif(can_modify, 'true', 'false'))))
			FROM user_grants WHERE user_id = ` + table + ".id)"
}

type scanner interface{ Scan(...any) error }

// scanUser lee las columnas de selectUser y, detrás, las que pida quien llama.
func scanUser(row scanner, more ...any) (User, error) {
	var u User
	var created int64
	var owned, grants string
	into := append([]any{&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created, &u.CanCreate, &u.MaxServers, &u.MaxRAMMB,
		&u.Suspended, &u.Unreviewed, &owned, &grants}, more...)
	if err := row.Scan(into...); err != nil {
		return User{}, mapError(err)
	}
	u.CreatedAt = toTime(created)
	if err := errors.Join(json.Unmarshal([]byte(owned), &u.Owned), json.Unmarshal([]byte(grants), &u.Grants)); err != nil {
		return User{}, fmt.Errorf("leer los permisos de %s: %w", u.ID, err)
	}
	return u, nil
}

const insertUser = "INSERT INTO users (" + userColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

func (u User) values() []any {
	return []any{u.ID, u.Username, u.PasswordHash, u.Role, u.CreatedAt.UnixMilli(), u.CanCreate, u.MaxServers, u.MaxRAMMB, u.Suspended, u.Unreviewed}
}

// HasUsers indica si ya se hizo la configuración inicial.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT 1 FROM users LIMIT 1)").Scan(&n)
	return n > 0, err
}

// CreateFirstUser crea la primera cuenta solo si no hay ninguna, de forma atómica. Los servidores que no fueran de
// nadie pasan a ser suyos.
func (s *Store) CreateFirstUser(ctx context.Context, u User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrAlreadySetup
		}
		if _, err := tx.ExecContext(ctx, insertUser, u.values()...); err != nil {
			return mapError(err)
		}
		_, err := tx.ExecContext(ctx, "UPDATE instances SET owner_id = ? WHERE owner_id IS NULL", u.ID)
		return err
	})
}

const unreviewedQuery = "SELECT count(*) FROM users WHERE unreviewed = 1"

// UnreviewedUsers cuenta las cuentas que se registraron solas y que ningún administrador ha mirado. Tener servidores no
// las saca de la cuenta: si no, bastaría con crear uno para saltarse el tope.
func (s *Store) UnreviewedUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, unreviewedQuery).Scan(&n)
	return n, err
}

// CreateRegisteredUser guarda una cuenta creada por quien la va a usar, sin revisar y, si g no es nil, ya vinculada con Google. Todo o nada: da ErrNotSetUp sin ningún usuario (no puede ocupar el sitio del primer
// administrador), ErrGoogleLinked si esa cuenta de Google ya es de alguien, ErrTooManyUsers si ya hay maxWaiting
// cuentas sin revisar y ErrDuplicate si el nombre está cogido.
func (s *Store) CreateRegisteredUser(ctx context.Context, u User, g *GoogleAccount, maxWaiting int) error {
	u.Unreviewed = true
	return s.tx(ctx, func(tx *sql.Tx) error {
		var users, waiting, linked int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
			return err
		}
		if users == 0 {
			return ErrNotSetUp
		}
		if g != nil {
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM google_accounts WHERE sub = ?", g.Subject).Scan(&linked); err != nil {
				return err
			}
			if linked > 0 {
				return ErrGoogleLinked
			}
		}
		if maxWaiting > 0 {
			if err := tx.QueryRowContext(ctx, unreviewedQuery).Scan(&waiting); err != nil {
				return err
			}
			if waiting >= maxWaiting {
				return ErrTooManyUsers
			}
		}
		if _, err := tx.ExecContext(ctx, insertUser, u.values()...); err != nil {
			return mapError(err)
		}
		if g == nil {
			return nil
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at)
			VALUES (?, ?, ?, '', ?, ?)`, u.ID, g.Subject, g.Email, DriveOff, g.LinkedAt.UnixMilli())
		return mapError(err)
	})
}

// CreateUser añade una cuenta con lo que se le comparte.
func (s *Store) CreateUser(ctx context.Context, u User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, insertUser, u.values()...); err != nil {
			return mapError(err)
		}
		for instanceID, g := range u.Grants {
			if err := saveGrant(ctx, tx, u.ID, instanceID, g); err != nil {
				return err
			}
		}
		return nil
	})
}

// UserByName busca una cuenta por su nombre.
func (s *Store) UserByName(ctx context.Context, name string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+selectUser("users")+" FROM users WHERE username = ?", name))
}

// UserByID busca una cuenta por id.
func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+selectUser("users")+" FROM users WHERE id = ?", id))
}

// Users devuelve todas las cuentas por orden de creación.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+selectUser("users")+" FROM users ORDER BY created_at, rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UserChange es lo que cambia de una cuenta; nil no se toca.
type UserChange struct {
	Role         *Role
	PasswordHash *string
	CanCreate    *bool
	MaxServers   *int
	MaxRAMMB     *int
	Suspended    *bool
	// Reviewed la saca de las cuentas nuevas sin mirar.
	Reviewed bool
}

// UpdateUser cambia una cuenta. Con otro rol, otra contraseña o al suspenderla cierra sus sesiones.
func (s *Store) UpdateUser(ctx context.Context, id string, c UserChange) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if c.Role != nil && *c.Role != RoleAdmin {
			if err := keepAnAdmin(ctx, tx, id); err != nil {
				return err
			}
		}
		var u User
		err := tx.QueryRowContext(ctx, `UPDATE users SET
			role = coalesce(?1, role), password_hash = coalesce(?2, password_hash), can_create = coalesce(?3, can_create),
			max_servers = coalesce(?4, max_servers), max_ram_mb = coalesce(?5, max_ram_mb), suspended = coalesce(?6, suspended),
			unreviewed = CASE WHEN ?7 THEN 0 ELSE unreviewed END
			WHERE id = ?8 RETURNING role, suspended`, c.Role, c.PasswordHash, c.CanCreate, c.MaxServers, c.MaxRAMMB, c.Suspended,
			c.Reviewed, id).Scan(&u.Role, &u.Suspended)
		if err != nil {
			return mapError(err)
		}
		if u.Suspended && u.Role == RoleAdmin {
			return ErrSuspendedAdmin
		}
		// Quien deja de ser administrador no deja enlaces que revivan si vuelve a serlo.
		if c.Role != nil && *c.Role != RoleAdmin {
			if _, err := tx.ExecContext(ctx, "DELETE FROM account_invites WHERE created_by = ? AND used_at IS NULL", id); err != nil {
				return err
			}
			if err := dropDrive(ctx, tx, id); err != nil {
				return err
			}
		}
		if c.Role == nil && c.PasswordHash == nil && (c.Suspended == nil || !*c.Suspended) {
			return nil // lo demás se mira en cada petición
		}
		return closeSessions(ctx, tx, id, "")
	})
}

// DeleteUser borra una cuenta, sus sesiones y sus avisos. Da ErrOwnsServers si le queda algún servidor.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := keepAnAdmin(ctx, tx, id); err != nil {
			return err
		}
		var servers int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM instances WHERE owner_id = ?", id).Scan(&servers); err != nil {
			return err
		}
		if servers > 0 {
			return ErrOwnsServers
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM webhooks WHERE json_extract(data, '$.owner') = ?", id); err != nil {
			return err
		}
		var ownsCloud int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM settings WHERE key = ? AND value = ?", SettingCloudOwner, id).Scan(&ownsCloud); err != nil {
			return err
		}
		if ownsCloud == 0 {
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM google_accounts WHERE user_id = ? AND drive_state != ?", id, DriveOff).Scan(&ownsCloud); err != nil {
				return err
			}
		}
		if ownsCloud > 0 {
			if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key IN ('cloud.key', ?)", SettingCloudOwner); err != nil {
				return err
			}
		}
		return needRow(tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id))
	})
}

// keepAnAdmin falla si id es el único administrador.
func keepAnAdmin(ctx context.Context, tx *sql.Tx, id string) error {
	var isAdmin, others int
	err := tx.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM users WHERE role = 'admin' AND id = ?),
		(SELECT count(*) FROM users WHERE role = 'admin' AND id <> ?)`, id, id).Scan(&isAdmin, &others)
	if err != nil {
		return err
	}
	if isAdmin == 1 && others == 0 {
		return ErrLastAdmin
	}
	return nil
}

// Session es una sesión abierta. Solo se guarda la huella del token.
type Session struct {
	TokenHash string
	User      User
	CreatedAt time.Time
	LastSeen  time.Time
}

// CreateSession guarda una sesión nueva. Da ErrNotFound si la contraseña de u ya no es la
// que se comprobó, o si se suspendió: un cambio simultáneo no debe dejar viva una sesión de antes.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, u User, now time.Time) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen)
		SELECT ?, id, ?, ? FROM users WHERE id = ? AND password_hash = ? AND suspended = 0`,
		tokenHash, now.UnixMilli(), now.UnixMilli(), u.ID, u.PasswordHash))
}

// SessionByToken busca una sesión y su usuario por la huella del token.
func (s *Store) SessionByToken(ctx context.Context, tokenHash string) (Session, error) {
	se := Session{TokenHash: tokenHash}
	var created, seen int64
	var err error
	se.User, err = scanUser(s.db.QueryRowContext(ctx, "SELECT "+selectUser("u")+`, s.created_at, s.last_seen
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND u.suspended = 0`, tokenHash), &created, &seen)
	se.CreatedAt, se.LastSeen = toTime(created), toTime(seen)
	return se, err
}

// TouchSession anota actividad en una sesión.
func (s *Store) TouchSession(ctx context.Context, tokenHash string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sessions SET last_seen = ? WHERE token_hash = ?", now.UnixMilli(), tokenHash)
	return err
}

// DeleteSession cierra una sesión.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

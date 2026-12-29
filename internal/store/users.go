package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Role es el nivel de permiso de un usuario.
type Role string

// Roles, de menos a más permisos.
const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
)

var roleRank = map[Role]int{RoleViewer: 1, RoleOperator: 2, RoleAdmin: 3}

// Valid indica si el rol existe.
func (r Role) Valid() bool { return roleRank[r] > 0 }

// AtLeast indica si el rol alcanza al mínimo pedido. Un rol desconocido nunca alcanza.
func (r Role) AtLeast(minimum Role) bool { return r.Valid() && roleRank[r] >= roleRank[minimum] }

// User es una cuenta. PasswordHash nunca sale de la capa de autenticación.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	Role         Role
	CreatedAt    time.Time
	// Modify deja a un operador instalar contenido y cambiar archivos, que es ejecutar programas en el
	// equipo. Para saber si alguien puede, CanModify.
	Modify bool
	// ModifyInherited marca a los operadores que lo tienen por venir de una versión que no lo separaba.
	ModifyInherited bool
	// DefaultCaps y Grants son las áreas por servidor. Para saber las de uno, CapsOn.
	DefaultCaps Caps
	Grants      map[string]Caps
}

// CanModify indica si la cuenta puede instalar contenido y cambiar archivos de las instancias.
func (u User) CanModify() bool { return u.Role == RoleAdmin || (u.Role == RoleOperator && u.Modify) }

const userColumns = "id, username, password_hash, role, created_at, can_modify, modify_inherited, default_caps"

// selectUser es lo que se lee de una cuenta, con sus filas por servidor. table es el nombre de users en la consulta.
func selectUser(table string) string {
	columns := strings.Split(userColumns, ", ")
	for i := range columns {
		columns[i] = table + "." + columns[i]
	}
	return strings.Join(columns, ", ") +
		", (SELECT json_group_object(instance_id, caps) FROM user_grants WHERE user_id = " + table + ".id)"
}

type scanner interface{ Scan(...any) error }

// scanUser lee las columnas de selectUser y, detrás, las que pida quien llama.
func scanUser(row scanner, more ...any) (User, error) {
	var u User
	var created int64
	var grants string
	into := append([]any{&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created, &u.Modify, &u.ModifyInherited, &u.DefaultCaps, &grants}, more...)
	if err := row.Scan(into...); err != nil {
		return User{}, mapError(err)
	}
	u.CreatedAt = toTime(created)
	if err := json.Unmarshal([]byte(grants), &u.Grants); err != nil {
		return User{}, fmt.Errorf("leer los permisos de %s: %w", u.ID, err)
	}
	return u, nil
}

const insertUser = "INSERT INTO users (" + userColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?)"

func (u User) values() []any {
	return []any{u.ID, u.Username, u.PasswordHash, u.Role, u.CreatedAt.UnixMilli(), u.Modify, u.ModifyInherited, u.DefaultCaps.withView()}
}

// HasUsers indica si ya se hizo la configuración inicial.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT 1 FROM users LIMIT 1)").Scan(&n)
	return n > 0, err
}

// CreateFirstUser crea la primera cuenta solo si no hay ninguna, de forma atómica.
func (s *Store) CreateFirstUser(ctx context.Context, u User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrAlreadySetup
		}
		_, err := tx.ExecContext(ctx, insertUser, u.values()...)
		return mapError(err)
	})
}

const waitingUsersQuery = `SELECT count(*) FROM users
	WHERE role != ? AND (default_caps & ?) = 0
	AND NOT EXISTS (SELECT 1 FROM user_grants g WHERE g.user_id = users.id AND (g.caps & ?) != 0)`

// WaitingUsers cuenta las cuentas sin permisos en ningún servidor, a la espera de aprobación.
func (s *Store) WaitingUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, waitingUsersQuery, RoleAdmin, CapView, CapView).Scan(&n)
	return n, err
}

// CreateRegisteredUser guarda una cuenta creada por quien la va a usar, sin filas por servidor y, si g no es nil,
// ya vinculada con Google. Todo o nada: da ErrNotSetUp sin ningún usuario (no puede ocupar el sitio del primer
// administrador), ErrGoogleLinked si esa cuenta de Google ya es de alguien, ErrTooManyUsers si ya hay maxWaiting
// cuentas pendientes de aprobación y ErrDuplicate si el nombre está cogido.
func (s *Store) CreateRegisteredUser(ctx context.Context, u User, g *GoogleAccount, maxWaiting int) error {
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
			if err := tx.QueryRowContext(ctx, waitingUsersQuery, RoleAdmin, CapView, CapView).Scan(&waiting); err != nil {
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

// CreateUser añade una cuenta con sus filas por servidor.
func (s *Store) CreateUser(ctx context.Context, u User) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, insertUser, u.values()...); err != nil {
			return mapError(err)
		}
		return insertGrants(ctx, tx, u.ID, u.Grants)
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
	Modify       *bool
	// Permissions reemplaza todas las áreas.
	Permissions *Permissions
}

// UpdateUser cambia una cuenta. Con otro rol u otra contraseña cierra sus sesiones; con otro rol, además, se
// pierde el permiso de cambiar archivos si no se dice nada de él.
func (s *Store) UpdateUser(ctx context.Context, id string, c UserChange) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if c.Role != nil && *c.Role != RoleAdmin {
			if err := keepAnAdmin(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := needRow(tx.ExecContext(ctx, `UPDATE users SET
			role = coalesce(?1, role), password_hash = coalesce(?2, password_hash),
			can_modify = CASE WHEN ?3 IS NOT NULL THEN ?3 WHEN coalesce(?1, role) <> role THEN 0 ELSE can_modify END,
			modify_inherited = CASE WHEN ?3 IS NOT NULL OR coalesce(?1, role) <> role THEN 0 ELSE modify_inherited END
			WHERE id = ?4`, c.Role, c.PasswordHash, c.Modify, id)); err != nil {
			return err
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
		if p := c.Permissions; p != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE users SET default_caps = ? WHERE id = ?", p.Default.withView(), id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM user_grants WHERE user_id = ?", id); err != nil {
				return err
			}
			if err := insertGrants(ctx, tx, id, p.Servers); err != nil {
				return err
			}
		}
		if c.Role == nil && c.PasswordHash == nil {
			return nil // los permisos se miran en cada petición
		}
		return closeSessions(ctx, tx, id, "")
	})
}

// DeleteUser borra una cuenta y sus sesiones.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := keepAnAdmin(ctx, tx, id); err != nil {
			return err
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
// que se comprobó: un cambio simultáneo no debe dejar viva una sesión con la vieja.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, u User, now time.Time) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen)
		SELECT ?, id, ?, ? FROM users WHERE id = ? AND password_hash = ?`,
		tokenHash, now.UnixMilli(), now.UnixMilli(), u.ID, u.PasswordHash))
}

// SessionByToken busca una sesión y su usuario por la huella del token.
func (s *Store) SessionByToken(ctx context.Context, tokenHash string) (Session, error) {
	se := Session{TokenHash: tokenHash}
	var created, seen int64
	var err error
	se.User, err = scanUser(s.db.QueryRowContext(ctx, "SELECT "+selectUser("u")+`, s.created_at, s.last_seen
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, tokenHash), &created, &seen)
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

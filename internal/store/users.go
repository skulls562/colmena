package store

import (
	"context"
	"database/sql"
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
}

// CanModify indica si la cuenta puede instalar contenido y cambiar archivos de las instancias.
func (u User) CanModify() bool { return u.Role == RoleAdmin || (u.Role == RoleOperator && u.Modify) }

const userColumns = "id, username, password_hash, role, created_at, can_modify, modify_inherited"

type scanner interface{ Scan(...any) error }

func scanUser(row scanner) (User, error) {
	var u User
	var created int64
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created, &u.Modify, &u.ModifyInherited)
	u.CreatedAt = toTime(created)
	return u, mapError(err)
}

const insertUser = "INSERT INTO users (" + userColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?)"

func (u User) values() []any {
	return []any{u.ID, u.Username, u.PasswordHash, u.Role, u.CreatedAt.UnixMilli(), u.Modify, u.ModifyInherited}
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

// CreateUser añade una cuenta.
func (s *Store) CreateUser(ctx context.Context, u User) error {
	_, err := s.db.ExecContext(ctx, insertUser, u.values()...)
	return mapError(err)
}

// UserByName busca una cuenta por su nombre.
func (s *Store) UserByName(ctx context.Context, name string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE username = ?", name))
}

// UserByID busca una cuenta por id.
func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id = ?", id))
}

// Users devuelve todas las cuentas por orden de creación.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userColumns+" FROM users ORDER BY created_at, rowid")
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
		if c.Role == nil && c.PasswordHash == nil {
			return nil // el permiso se mira en cada petición
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", id)
		return err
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
	var userCreated, created, seen int64
	err := s.db.QueryRowContext(ctx, `SELECT u.id, u.username, u.password_hash, u.role, u.created_at, u.can_modify, u.modify_inherited, s.created_at, s.last_seen
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, tokenHash).
		Scan(&se.User.ID, &se.User.Username, &se.User.PasswordHash, &se.User.Role, &userCreated, &se.User.Modify, &se.User.ModifyInherited, &created, &seen)
	se.User.CreatedAt, se.CreatedAt, se.LastSeen = toTime(userCreated), toTime(created), toTime(seen)
	return se, mapError(err)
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

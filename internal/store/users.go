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

// Role dice si la cuenta es la dueña del equipo: la primera. Eso suma los ajustes de la máquina y quitar cuentas; en
// los servidores no da nada, que los dicen su dueño y lo que comparte. Las demás cosas son iguales para todas.
type Role string

// Roles.
const (
	RoleMember Role = "member"
	RoleOwner  Role = "owner"
)

// Así se guardan: la columna solo admite los nombres de antes de que hubiera dueños.
const (
	storedMember = "viewer"
	storedOwner  = "admin"
)

// Valid indica si el rol existe.
func (r Role) Valid() bool { return r == RoleMember || r == RoleOwner }

// Value implementa driver.Valuer.
func (r Role) Value() (driver.Value, error) {
	switch r {
	case RoleMember:
		return storedMember, nil
	case RoleOwner:
		return storedOwner, nil
	}
	return nil, fmt.Errorf("el rol %q no existe", string(r))
}

// Scan implementa sql.Scanner. Lo que no sea la dueña del equipo es una cuenta cualquiera.
func (r *Role) Scan(src any) error {
	name, ok := src.(string)
	if !ok {
		return fmt.Errorf("leer un rol de %T", src)
	}
	*r = RoleMember
	if name == storedOwner {
		*r = RoleOwner
	}
	return nil
}

// User es una cuenta. PasswordHash nunca sale de la capa de autenticación.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	Role         Role
	CreatedAt    time.Time
	// Removing es que se está quitando: ya no entra, ni crea ni enciende mientras se borran sus servidores.
	Removing bool
	// Owned son sus servidores y Grants, lo que le comparten de los de otros. Para saber qué alcanza, CapsOn y ReachOn.
	Owned  map[string]bool
	Grants map[string]Grant
}

const userColumns = "id, username, password_hash, role, created_at, removing"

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
	into := append([]any{&u.ID, &u.Username, &u.PasswordHash, &u.Role, &created, &u.Removing, &owned, &grants}, more...)
	if err := row.Scan(into...); err != nil {
		return User{}, mapError(err)
	}
	u.CreatedAt = toTime(created)
	if err := errors.Join(json.Unmarshal([]byte(owned), &u.Owned), json.Unmarshal([]byte(grants), &u.Grants)); err != nil {
		return User{}, fmt.Errorf("leer los permisos de %s: %w", u.ID, err)
	}
	return u, nil
}

const insertUser = "INSERT INTO users (" + userColumns + ") VALUES (?, ?, ?, ?, ?, ?)"

func (u User) values() []any {
	return []any{u.ID, u.Username, u.PasswordHash, u.Role, u.CreatedAt.UnixMilli(), u.Removing}
}

// HasUsers indica si ya se hizo la configuración inicial.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT 1 FROM users LIMIT 1)").Scan(&n)
	return n > 0, err
}

// CreateFirstUser crea la primera cuenta solo si no hay ninguna, de forma atómica. Los servidores que no fueran de
// nadie pasan a ser suyos. Con g, ya vinculada con Google.
func (s *Store) CreateFirstUser(ctx context.Context, u User, g ...*GoogleAccount) error {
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
		if _, err := tx.ExecContext(ctx, "UPDATE instances SET owner_id = ? WHERE owner_id IS NULL", u.ID); err != nil {
			return err
		}
		if len(g) == 0 || g[0] == nil {
			return nil
		}
		return insertGoogle(ctx, tx, u.ID, *g[0])
	})
}

// insertGoogle vincula una cuenta recién creada. Si trae Drive y la nube ya es de otra, se vincula sin él.
func insertGoogle(ctx context.Context, tx *sql.Tx, userID string, g GoogleAccount) error {
	if g.DriveState == DriveOK {
		switch err := claimCloudTx(ctx, tx, userID); {
		case errors.Is(err, ErrDriveTaken):
			g.SealedRefresh, g.DriveState = "", DriveOff
		case err != nil:
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at)
		VALUES (?, ?, ?, ?, ?, ?)`, userID, g.Subject, g.Email, g.SealedRefresh, g.DriveState, g.LinkedAt.UnixMilli())
	return mapError(err)
}

// SetEmailVerified anota que el nombre de la cuenta es un correo comprobado.
func (s *Store) SetEmailVerified(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO verified_emails (user_id) VALUES (?)", userID)
	return err
}

// EmailVerified indica si se comprobó el correo de la cuenta.
func (s *Store) EmailVerified(ctx context.Context, userID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM verified_emails WHERE user_id = ?", userID).Scan(&n)
	return n > 0, err
}

const recentQuery = "SELECT count(*) FROM users WHERE role <> 'admin' AND created_at > ?"

// RecentAccounts cuenta las cuentas creadas desde since, sin la dueña del equipo.
func (s *Store) RecentAccounts(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, recentQuery, since.UnixMilli()).Scan(&n)
	return n, err
}

// CreateRegisteredUser guarda una cuenta creada por quien la va a usar y, si g no es nil, ya vinculada con Google.
// Todo o nada: da ErrNotSetUp sin ningún usuario (no puede ocupar el sitio de la primera cuenta), ErrGoogleLinked si
// esa cuenta de Google ya es de alguien, ErrTooManyUsers si en el último día ya se crearon maxPerDay y ErrDuplicate
// si el nombre está cogido.
func (s *Store) CreateRegisteredUser(ctx context.Context, u User, g *GoogleAccount, maxPerDay int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var users, recent, linked int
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
		if maxPerDay > 0 {
			if err := tx.QueryRowContext(ctx, recentQuery, u.CreatedAt.Add(-24*time.Hour).UnixMilli()).Scan(&recent); err != nil {
				return err
			}
			if recent >= maxPerDay {
				return ErrTooManyUsers
			}
		}
		if _, err := tx.ExecContext(ctx, insertUser, u.values()...); err != nil {
			return mapError(err)
		}
		if g == nil {
			return nil
		}
		return insertGoogle(ctx, tx, u.ID, *g)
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

// SetPassword cambia la huella de la contraseña de una cuenta y cierra sus sesiones.
func (s *Store) SetPassword(ctx context.Context, id, hash string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := needRow(tx.ExecContext(ctx, "UPDATE users SET password_hash = ? WHERE id = ?", hash, id)); err != nil {
			return err
		}
		return closeSessions(ctx, tx, id, "")
	})
}

// SetRemoving marca o desmarca una cuenta que se va a quitar; al marcarla cierra sus sesiones. La dueña del equipo no
// se puede quitar.
func (s *Store) SetRemoving(ctx context.Context, id string, removing bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := keepTheOwner(ctx, tx, id); err != nil {
			return err
		}
		if err := needRow(tx.ExecContext(ctx, "UPDATE users SET removing = ? WHERE id = ?", removing, id)); err != nil {
			return err
		}
		if !removing {
			return nil
		}
		return closeSessions(ctx, tx, id, "")
	})
}

// DeleteUser borra una cuenta, sus sesiones y sus avisos. Da ErrOwnsServers si le queda algún servidor.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := keepTheOwner(ctx, tx, id); err != nil {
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

// keepTheOwner falla si id es la cuenta dueña del equipo.
func keepTheOwner(ctx context.Context, tx *sql.Tx, id string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role = 'admin' AND id = ?", id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrMachineOwner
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
// que se comprobó, o si la cuenta se está quitando: un cambio simultáneo no debe dejar viva una sesión de antes.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, u User, now time.Time) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen)
		SELECT ?, id, ?, ? FROM users WHERE id = ? AND password_hash = ? AND removing = 0`,
		tokenHash, now.UnixMilli(), now.UnixMilli(), u.ID, u.PasswordHash))
}

// SessionByToken busca una sesión y su usuario por la huella del token.
func (s *Store) SessionByToken(ctx context.Context, tokenHash string) (Session, error) {
	se := Session{TokenHash: tokenHash}
	var created, seen int64
	var err error
	se.User, err = scanUser(s.db.QueryRowContext(ctx, "SELECT "+selectUser("u")+`, s.created_at, s.last_seen
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND u.removing = 0`, tokenHash), &created, &seen)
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

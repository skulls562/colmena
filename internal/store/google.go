package store

import (
	"context"
	"database/sql"
	"time"
)

// Estados de las copias en Drive de una cuenta vinculada.
const (
	DriveOff    = "off"
	DriveOK     = "ok"
	DriveBroken = "broken" // hay que volver a conectar
)

// GoogleAccount es la cuenta de Google vinculada a una de Colmena. Se busca por Subject, nunca por el correo.
type GoogleAccount struct {
	UserID  string
	Subject string
	Email   string
	// SealedRefresh es el token de renovación cifrado; solo se guarda si trae Drive.
	SealedRefresh string
	DriveState    string
	LinkedAt      time.Time
}

const selectGoogle = "SELECT user_id, sub, email, sealed_refresh, drive_state, linked_at FROM google_accounts WHERE "

func scanGoogle(row scanner) (GoogleAccount, error) {
	var g GoogleAccount
	var linked int64
	err := row.Scan(&g.UserID, &g.Subject, &g.Email, &g.SealedRefresh, &g.DriveState, &linked)
	g.LinkedAt = toTime(linked)
	return g, mapError(err)
}

// GoogleByUser devuelve el vínculo de una cuenta, o ErrNotFound.
func (s *Store) GoogleByUser(ctx context.Context, userID string) (GoogleAccount, error) {
	return scanGoogle(s.db.QueryRowContext(ctx, selectGoogle+"user_id = ?", userID))
}

// GoogleBySubject devuelve el vínculo de una cuenta de Google, o ErrNotFound.
func (s *Store) GoogleBySubject(ctx context.Context, subject string) (GoogleAccount, error) {
	return scanGoogle(s.db.QueryRowContext(ctx, selectGoogle+"sub = ?", subject))
}

// LinkGoogle vincula o cambia el vínculo de una cuenta. Da ErrDuplicate si esa cuenta de Google ya es de otra.
// Solo conserva el token de Drive si la cuenta sigue siendo administradora dentro de la misma transacción.
func (s *Store) LinkGoogle(ctx context.Context, g GoogleAccount) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var role Role
		if err := tx.QueryRowContext(ctx, "SELECT role FROM users WHERE id = ?", g.UserID).Scan(&role); err != nil {
			return mapError(err)
		}
		if role != RoleAdmin {
			g.SealedRefresh, g.DriveState = "", DriveOff
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (user_id) DO UPDATE SET sub = excluded.sub, email = excluded.email,
			sealed_refresh = excluded.sealed_refresh, drive_state = excluded.drive_state, linked_at = excluded.linked_at`,
			g.UserID, g.Subject, g.Email, g.SealedRefresh, g.DriveState, g.LinkedAt.UnixMilli())
		return mapError(err)
	})
}

// UnlinkGoogle olvida el vínculo de una cuenta e indica si existía; si no tenía, no es un fallo.
func (s *Store) UnlinkGoogle(ctx context.Context, userID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM google_accounts WHERE user_id = ?", userID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// BreakDrive marca para volver a conectar los permisos de Drive guardados: con otro cliente ya no valen.
func (s *Store) BreakDrive(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "UPDATE google_accounts SET sealed_refresh = '', drive_state = ? WHERE drive_state = ?", DriveBroken, DriveOK)
	return err
}

// dropDrive quita el Drive de quien deja de ser administrador: las copias son cosa de administradores.
func dropDrive(ctx context.Context, tx *sql.Tx, userID string) error {
	_, err := tx.ExecContext(ctx, "UPDATE google_accounts SET sealed_refresh = '', drive_state = ? WHERE user_id = ?", DriveOff, userID)
	return err
}

// DriveAccount es la cuenta de la que se usa el Drive: la administradora que lo conectó más tarde. Si ninguna
// lo tiene bien pero alguna hay que volver a conectarla, devuelve esa. ErrNotFound si no hay ninguna.
func (s *Store) DriveAccount(ctx context.Context) (GoogleAccount, error) {
	return scanGoogle(s.db.QueryRowContext(ctx, selectGoogle+
		"drive_state != ? AND user_id IN (SELECT id FROM users WHERE role = ?) ORDER BY drive_state != ?, linked_at DESC LIMIT 1",
		DriveOff, RoleAdmin, DriveOK))
}

// DisconnectDrive olvida todos los permisos de Drive guardados. Los vínculos para entrar siguen.
func (s *Store) DisconnectDrive(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "UPDATE google_accounts SET sealed_refresh = '', drive_state = ?", DriveOff)
	return err
}

// BreakDriveOf marca para volver a conectar el permiso sealed de una cuenta; si mientras tanto se cambió, no
// toca el nuevo.
func (s *Store) BreakDriveOf(ctx context.Context, userID, sealed string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE google_accounts SET sealed_refresh = '', drive_state = ? WHERE user_id = ? AND sealed_refresh = ?",
		DriveBroken, userID, sealed)
	return err
}

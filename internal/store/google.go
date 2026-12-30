package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SettingCloudOwner guarda qué cuenta posee la nube del equipo (Drive y clave de cifrado).
const SettingCloudOwner = "cloud.owner"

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

// LinkGoogle vincula o cambia el vínculo de una cuenta. Da ErrDuplicate si esa cuenta de Google ya es de otra,
// y ErrDriveTaken si intenta conectar Drive cuando otra cuenta ya usa la nube del equipo.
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
		if g.DriveState != DriveOff {
			if err := claimCloudTx(ctx, tx, g.UserID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO google_accounts (user_id, sub, email, sealed_refresh, drive_state, linked_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (user_id) DO UPDATE SET sub = excluded.sub, email = excluded.email,
			sealed_refresh = excluded.sealed_refresh, drive_state = excluded.drive_state, linked_at = excluded.linked_at`,
			g.UserID, g.Subject, g.Email, g.SealedRefresh, g.DriveState, g.LinkedAt.UnixMilli())
		return mapError(err)
	})
}

// UnlinkGoogle olvida el vínculo de una cuenta e indica si existía; si no tenía, no es un fallo.
// Si tenía Drive conectado junto a una clave de nube, conserva cloud.owner para que otra cuenta no la lea.
func (s *Store) UnlinkGoogle(ctx context.Context, userID string) (bool, error) {
	var removed bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := preserveCloudOwnerTx(ctx, tx, userID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM google_accounts WHERE user_id = ?", userID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		removed = n > 0
		return releaseCloudTx(ctx, tx, userID)
	})
	return removed, err
}

// BreakDrive marca para volver a conectar los permisos de Drive guardados: con otro cliente ya no valen.
func (s *Store) BreakDrive(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "UPDATE google_accounts SET sealed_refresh = '', drive_state = ? WHERE drive_state = ?", DriveBroken, DriveOK)
	return err
}

// dropDrive quita el Drive de quien deja de ser administrador: las copias son cosa de administradores.
func dropDrive(ctx context.Context, tx *sql.Tx, userID string) error {
	if err := preserveCloudOwnerTx(ctx, tx, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE google_accounts SET sealed_refresh = '', drive_state = ? WHERE user_id = ?", DriveOff, userID); err != nil {
		return err
	}
	return releaseCloudTx(ctx, tx, userID)
}

func claimCloudTx(ctx context.Context, tx *sql.Tx, userID string) error {
	var others int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM google_accounts WHERE drive_state != ? AND user_id <> ? AND user_id IN (SELECT id FROM users WHERE role = ?)",
		DriveOff, userID, RoleAdmin).Scan(&others); err != nil {
		return err
	}
	if others > 0 {
		return ErrDriveTaken
	}
	var owner string
	err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", SettingCloudOwner).Scan(&owner)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if owner != "" && owner != userID {
		return ErrDriveTaken
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value",
		SettingCloudOwner, userID)
	return err
}

func preserveCloudOwnerTx(ctx context.Context, tx *sql.Tx, userID string) error {
	var hasDrive int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM google_accounts WHERE user_id = ? AND drive_state != ?", userID, DriveOff).Scan(&hasDrive); err != nil {
		return err
	}
	if hasDrive == 0 {
		return nil
	}
	var key string
	err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'cloud.key'").Scan(&key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if key == "" {
		return nil
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO NOTHING", SettingCloudOwner, userID)
	return err
}

func releaseCloudTx(ctx context.Context, tx *sql.Tx, userID string) error {
	var key string
	err := tx.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'cloud.key'").Scan(&key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if key != "" {
		return nil
	}
	var hasDrive int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM google_accounts WHERE user_id = ? AND drive_state != ?", userID, DriveOff).Scan(&hasDrive); err != nil {
		return err
	}
	if hasDrive > 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ? AND value = ?", SettingCloudOwner, userID)
	return err
}

// ClaimCloud reserva la nube del equipo para userID, o devuelve ErrDriveTaken si ya es de otra cuenta.
func (s *Store) ClaimCloud(ctx context.Context, userID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return claimCloudTx(ctx, tx, userID) })
}

// ReleaseCloud libera la nube del equipo si pertenece a userID y ya no tiene Drive ni clave guardada.
func (s *Store) ReleaseCloud(ctx context.Context, userID string) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return releaseCloudTx(ctx, tx, userID) })
}

// CloudOwner devuelve la cuenta dueña de la nube (por Drive conectado o por clave), o "" si está libre.
func (s *Store) CloudOwner(ctx context.Context) (string, error) {
	if g, err := s.DriveAccount(ctx); err == nil {
		return g.UserID, nil
	} else if !errors.Is(err, ErrNotFound) {
		return "", err
	}
	return s.Setting(ctx, SettingCloudOwner)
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

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CloudLink es la conexión de una cuenta con una nube que no es Google Drive (esa vive en GoogleAccount). Una cuenta
// usa una sola a la vez. State es DriveOK o DriveBroken.
type CloudLink struct {
	UserID   string
	Provider string // «dropbox» u «onedrive»
	Account  string
	// Sealed es el token de renovación cifrado.
	Sealed string
	State  string
	// DriveID, DriveType y RootID son, en OneDrive, el disco y la carpeta de la aplicación.
	DriveID, DriveType, RootID string
	LinkedAt                   time.Time
}

// ErrOtherCloud indica que la cuenta ya usa Google Drive para las copias.
var ErrOtherCloud = errors.New("la cuenta ya usa Google Drive: desconéctalo antes")

// CloudLinkByUser devuelve la conexión de una cuenta, o ErrNotFound.
func (s *Store) CloudLinkByUser(ctx context.Context, userID string) (CloudLink, error) {
	var l CloudLink
	var linked int64
	err := s.db.QueryRowContext(ctx, `SELECT user_id, provider, account, sealed, state, drive_id, drive_type, root_id, linked_at
		FROM cloud_links WHERE user_id = ?`, userID).
		Scan(&l.UserID, &l.Provider, &l.Account, &l.Sealed, &l.State, &l.DriveID, &l.DriveType, &l.RootID, &linked)
	l.LinkedAt = toTime(linked)
	return l, mapError(err)
}

// SaveCloudLink guarda o cambia la conexión de una cuenta. Da ErrOtherCloud si usa Drive y ErrNotFound si la cuenta ya
// no existe o se está quitando.
func (s *Store) SaveCloudLink(ctx context.Context, l CloudLink) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var drive int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM google_accounts WHERE user_id = ? AND drive_state <> ?",
			l.UserID, DriveOff).Scan(&drive); err != nil {
			return err
		}
		if drive > 0 {
			return ErrOtherCloud
		}
		return needRow(tx.ExecContext(ctx, `INSERT INTO cloud_links
			(user_id, provider, account, sealed, state, drive_id, drive_type, root_id, linked_at)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM users WHERE id = ? AND removing = 0)
			ON CONFLICT (user_id) DO UPDATE SET provider = excluded.provider, account = excluded.account,
			sealed = excluded.sealed, state = excluded.state, drive_id = excluded.drive_id, drive_type = excluded.drive_type,
			root_id = excluded.root_id, linked_at = excluded.linked_at`,
			l.UserID, l.Provider, l.Account, l.Sealed, l.State, l.DriveID, l.DriveType, l.RootID, l.LinkedAt.UnixMilli(), l.UserID))
	})
}

// RotateCloudLink cambia el token de renovación old por sealed; si ya no es old, no toca nada.
func (s *Store) RotateCloudLink(ctx context.Context, userID, old, sealed string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE cloud_links SET sealed = ? WHERE user_id = ? AND sealed = ?", sealed, userID, old)
	return err
}

// BreakCloudLink marca para volver a conectar el permiso sealed de una cuenta; si mientras tanto se cambió, no toca el
// nuevo.
func (s *Store) BreakCloudLink(ctx context.Context, userID, sealed string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE cloud_links SET sealed = '', state = ? WHERE user_id = ? AND sealed = ?",
		DriveBroken, userID, sealed)
	return err
}

// BreakCloudLinks marca las conexiones de un proveedor: con otra app ya no valen.
func (s *Store) BreakCloudLinks(ctx context.Context, provider string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE cloud_links SET sealed = '', state = ? WHERE provider = ?", DriveBroken, provider)
	return err
}

// DeleteCloudLink olvida la conexión de una cuenta; si no tenía, no es un fallo.
func (s *Store) DeleteCloudLink(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM cloud_links WHERE user_id = ?", userID)
	return err
}

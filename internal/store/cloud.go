package store

import (
	"context"
	"database/sql"
	"errors"
)

// Cada cuenta tiene su clave de la nube, cifrada, en los ajustes. Antes había una sola por equipo (legacyCloudKey),
// de la cuenta anotada en legacyCloudOwner.
const (
	legacyCloudKey   = "cloud.key"
	legacyCloudOwner = "cloud.owner"
)

// CloudKeySetting es el ajuste con la clave de la nube de una cuenta; con ese nombre va cifrada.
func CloudKeySetting(userID string) string { return legacyCloudKey + "." + userID }

// SyncDeviceSetting es el ajuste con quién es este equipo en la nube de una cuenta.
func SyncDeviceSetting(userID string) string { return "sync.device." + userID }

// SaveCloudKey guarda la clave de una cuenta. Da ErrNotFound si ya no existe o se está quitando.
func (s *Store) SaveCloudKey(ctx context.Context, userID, sealed string) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO settings (key, value) SELECT ?, ? WHERE EXISTS
		(SELECT 1 FROM users WHERE id = ? AND removing = 0) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		CloudKeySetting(userID), sealed, userID))
}

// LegacyCloudKey devuelve la clave única de antes y la cuenta que la tenía: la anotada o, sin anotar, la que tiene
// Drive o la dueña del equipo. Las dos vacías si no hay clave o su cuenta ya no está: no pasa a ninguna otra.
func (s *Store) LegacyCloudKey(ctx context.Context) (userID, sealed string, err error) {
	if sealed, err = s.Setting(ctx, legacyCloudKey); err != nil || sealed == "" {
		return "", "", err
	}
	err = s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE id = coalesce(
		(SELECT nullif(value, '') FROM settings WHERE key = ?),
		(SELECT user_id FROM google_accounts WHERE drive_state <> ? ORDER BY drive_state <> ?, linked_at DESC LIMIT 1),
		(SELECT id FROM users WHERE role = 'admin'))`, legacyCloudOwner, DriveOff, DriveOK).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return userID, sealed, nil
}

// MoveLegacyCloudKey guarda como de userID la clave única de antes y borra la vieja, todo o nada. No pisa una que
// la cuenta ya tuviera.
func (s *Store) MoveLegacyCloudKey(ctx context.Context, userID, sealed string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value WHERE settings.value = ''`,
			CloudKeySetting(userID), sealed); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key IN (?, ?)", legacyCloudKey, legacyCloudOwner)
		return err
	})
}

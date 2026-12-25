package store

import (
	"context"
	"database/sql"
	"time"
)

// PushSubscription es un navegador que recibe avisos. Sealed es su dirección y sus claves, cifradas: con ellas
// cualquiera podría escribirle.
type PushSubscription struct {
	ID, UserID, Sealed string
	SeenAt             time.Time
}

// PutPushSubscription guarda un navegador, o lo pasa a esta cuenta si era de otra. created es false si ya lo tenía. La
// cuenta conserva los keep últimos.
func (s *Store) PutPushSubscription(ctx context.Context, p PushSubscription, keep int) (created bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var known bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM push_subscriptions WHERE id = ? AND user_id = ?)", p.ID, p.UserID).Scan(&known); err != nil {
			return err
		}
		created = !known
		if err := needRow(tx.ExecContext(ctx, `INSERT INTO push_subscriptions (id, user_id, sealed, seen_at)
			SELECT ?, id, ?, ? FROM users WHERE id = ?
			ON CONFLICT (id) DO UPDATE SET user_id = excluded.user_id, sealed = excluded.sealed, seen_at = excluded.seen_at`,
			p.ID, p.Sealed, p.SeenAt.UnixMilli(), p.UserID)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ?1 AND id NOT IN
			(SELECT id FROM push_subscriptions WHERE user_id = ?1 ORDER BY id = ?2 DESC, seen_at DESC LIMIT ?3)`, p.UserID, p.ID, keep)
		return err
	})
	return created && err == nil, err
}

// PushSubscriptions devuelve todos los navegadores, por cuenta.
func (s *Store) PushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, user_id, sealed, seen_at FROM push_subscriptions ORDER BY user_id, seen_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var p PushSubscription
		var seen int64
		if err := rows.Scan(&p.ID, &p.UserID, &p.Sealed, &seen); err != nil {
			return nil, err
		}
		p.SeenAt = toTime(seen)
		out = append(out, p)
	}
	return out, rows.Err()
}

// PushSubscription busca un navegador de una cuenta.
func (s *Store) PushSubscription(ctx context.Context, userID, id string) (PushSubscription, error) {
	p := PushSubscription{ID: id, UserID: userID}
	var seen int64
	err := s.db.QueryRowContext(ctx, "SELECT sealed, seen_at FROM push_subscriptions WHERE id = ? AND user_id = ?", id, userID).Scan(&p.Sealed, &seen)
	p.SeenAt = toTime(seen)
	return p, mapError(err)
}

// DeletePushSubscription olvida un navegador de una cuenta.
func (s *Store) DeletePushSubscription(ctx context.Context, userID, id string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE id = ? AND user_id = ?", id, userID))
}

// DeletePushSubscriptions olvida todos.
func (s *Store) DeletePushSubscriptions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM push_subscriptions")
	return err
}

// closeSessions cierra las sesiones de una cuenta menos keepToken y deja de avisar a sus navegadores: si es por un
// teléfono perdido, tampoco debe seguir enseñando avisos. El que siga con sesión se vuelve a apuntar solo.
func closeSessions(ctx context.Context, tx *sql.Tx, userID, keepToken string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE user_id = ?", userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?", userID, keepToken)
	return err
}

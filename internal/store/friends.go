package store

import (
	"context"
	"time"
)

// Friend es alguien a quien una cuenta puede prestar servidores. Code son sus claves públicas.
type Friend struct {
	ID, Name, Code string
	CreatedAt      time.Time
}

// FriendKey guarda la identidad cifrada de una cuenta si aún no tenía y devuelve la que queda. Con sealed vacío solo mira:
// da ErrNotFound si no hay.
func (s *Store) FriendKey(ctx context.Context, userID, sealed string) (string, error) {
	if sealed != "" {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO friend_keys (user_id, sealed) VALUES (?, ?) ON CONFLICT (user_id) DO NOTHING", userID, sealed); err != nil {
			return "", mapError(err)
		}
	}
	var out string
	err := s.db.QueryRowContext(ctx, "SELECT sealed FROM friend_keys WHERE user_id = ?", userID).Scan(&out)
	return out, mapError(err)
}

// Friends son los amigos de una cuenta, por orden de llegada.
func (s *Store) Friends(ctx context.Context, userID string) ([]Friend, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, code, created_at FROM friends WHERE user_id = ? ORDER BY created_at, id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Friend{}
	for rows.Next() {
		var f Friend
		var created int64
		if err := rows.Scan(&f.ID, &f.Name, &f.Code, &created); err != nil {
			return nil, err
		}
		f.CreatedAt = toTime(created)
		out = append(out, f)
	}
	return out, rows.Err()
}

// PutFriend añade un amigo o le cambia el nombre.
func (s *Store) PutFriend(ctx context.Context, userID string, f Friend) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO friends (user_id, id, name, code, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, id) DO UPDATE SET name = excluded.name`, userID, f.ID, f.Name, f.Code, f.CreatedAt.UnixMilli())
	return mapError(err)
}

// DeleteFriend quita un amigo. Da ErrNotFound si no estaba.
func (s *Store) DeleteFriend(ctx context.Context, userID, id string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM friends WHERE user_id = ? AND id = ?", userID, id))
}

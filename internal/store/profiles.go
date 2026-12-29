package store

import (
	"context"
	"database/sql"
	"errors"
)

// Profile son los adornos y preferencias de una cuenta. Sin fila, todo vacío: lo de siempre.
type Profile struct {
	DisplayName string
	Accent      string
	Lang        string
	Home        string
	// AvatarAt es cuándo se subió la foto, en milisegundos; 0, sin foto.
	AvatarAt int64
}

// Profile devuelve el perfil de una cuenta.
func (s *Store) Profile(ctx context.Context, userID string) (Profile, error) {
	var p Profile
	err := s.db.QueryRowContext(ctx, "SELECT display_name, accent, lang, home, avatar_at FROM profiles WHERE user_id = ?", userID).
		Scan(&p.DisplayName, &p.Accent, &p.Lang, &p.Home, &p.AvatarAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Profile{}, nil
	}
	return p, err
}

// SaveProfile guarda el perfil. La foto se anota aparte, con SetAvatar.
func (s *Store) SaveProfile(ctx context.Context, userID string, p Profile) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO profiles (user_id, display_name, accent, lang, home) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET display_name = excluded.display_name, accent = excluded.accent,
		lang = excluded.lang, home = excluded.home`, userID, p.DisplayName, p.Accent, p.Lang, p.Home)
	return mapError(err)
}

// SetAvatar anota cuándo se puso la foto; 0 es que no hay.
func (s *Store) SetAvatar(ctx context.Context, userID string, at int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO profiles (user_id, avatar_at) VALUES (?, ?)
		ON CONFLICT (user_id) DO UPDATE SET avatar_at = excluded.avatar_at`, userID, at)
	return mapError(err)
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrTooManySets indica que una cuenta ya tiene todos los conjuntos que puede.
var ErrTooManySets = errors.New("ya tienes demasiados conjuntos; borra alguno")

// ErrStale indica que algo cambió desde que se leyó.
var ErrStale = errors.New("cambió desde que lo abriste; vuelve a cargarlo")

// ModSet es un conjunto de mods o plugins de una cuenta. Items es su lista en JSON, que aquí no se mira.
type ModSet struct {
	ID, Name, Software, MCVersion, Items string
	// Rev sube con cada cambio.
	Rev                  int64
	CreatedAt, UpdatedAt time.Time
}

const modSetColumns = "id, name, software, mc_version, items, rev, created_at, updated_at"

func scanModSet(row interface{ Scan(...any) error }) (ModSet, error) {
	var m ModSet
	var created, updated int64
	err := row.Scan(&m.ID, &m.Name, &m.Software, &m.MCVersion, &m.Items, &m.Rev, &created, &updated)
	m.CreatedAt, m.UpdatedAt = toTime(created), toTime(updated)
	return m, mapError(err)
}

// ModSets son los conjuntos de una cuenta, el tocado más tarde primero.
func (s *Store) ModSets(ctx context.Context, userID string) ([]ModSet, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+modSetColumns+" FROM mod_sets WHERE user_id = ? ORDER BY updated_at DESC, id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ModSet{}
	for rows.Next() {
		m, err := scanModSet(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ModSet lee un conjunto de esa cuenta. El de otra no existe: ErrNotFound.
func (s *Store) ModSet(ctx context.Context, userID, id string) (ModSet, error) {
	return scanModSet(s.db.QueryRowContext(ctx, "SELECT "+modSetColumns+" FROM mod_sets WHERE user_id = ? AND id = ?", userID, id))
}

// CreateModSet guarda uno nuevo si la cuenta tiene menos de limit; si no, ErrTooManySets.
func (s *Store) CreateModSet(ctx context.Context, userID string, m ModSet, limit int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM mod_sets WHERE user_id = ?", userID).Scan(&n); err != nil {
			return err
		}
		if n >= limit {
			return ErrTooManySets
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO mod_sets (user_id, "+modSetColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			userID, m.ID, m.Name, m.Software, m.MCVersion, m.Items, m.Rev, m.CreatedAt.UnixMilli(), m.UpdatedAt.UnixMilli())
		return mapError(err)
	})
}

// UpdateModSet guarda m, que se leyó con m.Rev, y devuelve su Rev nueva. Si otro lo cambió mientras tanto, ErrStale.
func (s *Store) UpdateModSet(ctx context.Context, userID string, m ModSet) (int64, error) {
	err := needRow(s.db.ExecContext(ctx, `UPDATE mod_sets SET name = ?, software = ?, mc_version = ?, items = ?, updated_at = ?, rev = rev + 1
		WHERE user_id = ? AND id = ? AND rev = ?`, m.Name, m.Software, m.MCVersion, m.Items, m.UpdatedAt.UnixMilli(), userID, m.ID, m.Rev))
	if errors.Is(err, ErrNotFound) {
		if _, gone := s.ModSet(ctx, userID, m.ID); gone != nil {
			return 0, gone
		}
		return 0, ErrStale
	}
	return m.Rev + 1, err
}

// DeleteModSet borra uno. Da ErrNotFound si no es de esa cuenta.
func (s *Store) DeleteModSet(ctx context.Context, userID, id string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM mod_sets WHERE user_id = ? AND id = ?", userID, id))
}

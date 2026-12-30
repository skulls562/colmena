package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrTooManyInvites indica que ya hay demasiadas invitaciones de cuenta sin usar.
var ErrTooManyInvites = errors.New("hay demasiadas invitaciones pendientes; revoca alguna antes de crear otra")

// AccountInvite es un enlace para crear una cuenta. El token no se guarda: solo su huella. No tiene que ver
// con las invitaciones de la portería del juego. No lleva servidores: esos los comparte cada dueño.
type AccountInvite struct {
	ID        string
	Label     string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
}

const inviteColumns = "id, label, created_by, created_at, expires_at"

// liveInvite es una invitación que todavía vale: sin usar, sin caducar y de quien sigue siendo administrador.
const liveInvite = `token_hash = ? AND used_at IS NULL AND expires_at > ?
	AND EXISTS (SELECT 1 FROM users WHERE users.id = account_invites.created_by AND users.role = 'admin')`

func scanInvite(row scanner) (AccountInvite, error) {
	var v AccountInvite
	var created, expires int64
	if err := row.Scan(&v.ID, &v.Label, &v.CreatedBy, &created, &expires); err != nil {
		return AccountInvite{}, mapError(err)
	}
	v.CreatedAt, v.ExpiresAt = toTime(created), toTime(expires)
	return v, nil
}

// CreateInvite guarda una invitación si quedan menos de maxPending sin usar.
func (s *Store) CreateInvite(ctx context.Context, v AccountInvite, tokenHash string, maxPending int) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var pending int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM account_invites WHERE used_at IS NULL AND expires_at > ?",
			v.CreatedAt.UnixMilli()).Scan(&pending); err != nil {
			return err
		}
		if pending >= maxPending {
			return ErrTooManyInvites
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO account_invites (token_hash, "+inviteColumns+
			", role, can_modify, default_caps, grants) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, '{}')", tokenHash, v.ID, v.Label, v.CreatedBy,
			v.CreatedAt.UnixMilli(), v.ExpiresAt.UnixMilli(), RoleMember)
		return mapError(err)
	})
}

// PendingInvites devuelve las invitaciones sin usar ni caducar, por orden de creación.
func (s *Store) PendingInvites(ctx context.Context, now time.Time) ([]AccountInvite, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+inviteColumns+
		" FROM account_invites WHERE used_at IS NULL AND expires_at > ? ORDER BY created_at, rowid", now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccountInvite{}
	for rows.Next() {
		v, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// InviteByToken busca una invitación que todavía valga por la huella de su token.
func (s *Store) InviteByToken(ctx context.Context, tokenHash string, now time.Time) (AccountInvite, error) {
	return scanInvite(s.db.QueryRowContext(ctx, "SELECT "+inviteColumns+" FROM account_invites WHERE "+liveInvite,
		tokenHash, now.UnixMilli()))
}

// DeleteInvite revoca una invitación sin usar.
func (s *Store) DeleteInvite(ctx context.Context, id string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM account_invites WHERE id = ? AND used_at IS NULL", id))
}

// AcceptInvite gasta una invitación y crea la cuenta u, todo o nada: si ya no vale da ErrNotFound, y si el nombre está
// cogido, ErrDuplicate y la invitación sigue viva. Devuelve qué invitación era.
func (s *Store) AcceptInvite(ctx context.Context, tokenHash string, u User, now time.Time) (string, error) {
	var id string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		v, err := scanInvite(tx.QueryRowContext(ctx, "UPDATE account_invites SET used_at = ? WHERE "+liveInvite+
			" RETURNING "+inviteColumns, now.UnixMilli(), tokenHash, now.UnixMilli()))
		if err != nil {
			return err
		}
		id = v.ID
		_, err = tx.ExecContext(ctx, insertUser, u.values()...)
		return mapError(err)
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// PurgeInvites olvida las invitaciones que caducaron antes de before.
func (s *Store) PurgeInvites(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM account_invites WHERE expires_at < ?", before.UnixMilli())
	return err
}

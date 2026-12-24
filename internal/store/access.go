package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"strings"
	"time"
)

// AccessEntry es un nombre aprobado o rechazado desde una dirección.
type AccessEntry struct {
	Name string
	IP   string
	// By es quién lo aprobó; vacío en los rechazados.
	By        string
	CreatedAt time.Time
}

// AccessRequest es alguien que quiso entrar y todavía no está aprobado.
type AccessRequest struct {
	ID   string
	Name string
	IP   string
	// Via dice por dónde llegó: la dirección pública o el túnel.
	Via string
	// Invite es la etiqueta del código con el que vino, vacía si no trajo ninguno válido, e
	// Invited, si lo trajo (la etiqueta puede estar vacía).
	Invite   string
	Invited  bool
	Attempts int
	FirstAt  time.Time
	LastAt   time.Time
}

// AccessLimits acota lo que un desconocido puede hacer guardar.
type AccessLimits struct {
	// Pending son las solicitudes de una instancia y PerIP, las de una dirección.
	Pending, PerIP int
	// Refresh es lo mínimo entre dos escrituras por reintentos de la misma solicitud.
	Refresh time.Duration
}

// AddAccessRequest guarda una solicitud. Repetirla solo suma un intento: no la mueve de sitio.
// created es false si ya estaba, si está rechazada o si no cabe. Al pasarse de Pending se olvida
// una de la red que más tiene, para que quien inunda no eche a los demás; las que vinieron con
// invitación no se olvidan.
func (s *Store) AddAccessRequest(ctx context.Context, instanceID string, r AccessRequest, l AccessLimits) (created bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var blocked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM access_denied WHERE instance_id = ?1 AND name = ?2 AND ip = ?3)
			OR EXISTS (SELECT 1 FROM access_allow WHERE instance_id = ?1 AND name = ?2 AND ip = ?3)`, instanceID, r.Name, r.IP).Scan(&blocked); err != nil || blocked {
			return err
		}
		var invite any
		if r.Invited {
			invite = r.Invite
		}
		var last int64
		err := tx.QueryRowContext(ctx, "SELECT last_at FROM access_requests WHERE instance_id = ? AND name = ? AND ip = ?", instanceID, r.Name, r.IP).Scan(&last)
		if err == nil {
			if !r.Invited && r.LastAt.Sub(toTime(last)) < l.Refresh {
				return nil
			}
			_, err = tx.ExecContext(ctx, `UPDATE access_requests SET attempts = attempts + 1, last_at = ?, invite = coalesce(?, invite)
				WHERE instance_id = ? AND name = ? AND ip = ?`, r.LastAt.UnixMilli(), invite, instanceID, r.Name, r.IP)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var fromIP, total int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FILTER (WHERE ip = ?2), count(*) FROM access_requests WHERE instance_id = ?1", instanceID, r.IP).Scan(&fromIP, &total); err != nil {
			return err
		}
		if fromIP >= l.PerIP && !r.Invited {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO access_requests (id, instance_id, name, ip, via, invite, attempts, first_at, last_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`, r.ID, instanceID, r.Name, r.IP, r.Via, invite, r.FirstAt.UnixMilli(), r.LastAt.UnixMilli()); err != nil {
			return mapError(err)
		}
		created = true
		if total < l.Pending {
			return nil
		}
		victim, err := crowdedRequest(ctx, tx, instanceID)
		if err != nil {
			return err
		}
		victim = cmp.Or(victim, r.ID) // todas con invitación: cede la nueva
		created = victim != r.ID
		_, err = tx.ExecContext(ctx, "DELETE FROM access_requests WHERE id = ?", victim)
		return err
	})
	return created && err == nil, err
}

// crowdedRequest elige qué solicitud olvidar: de la red que más tiene, la que menos ha insistido y,
// entre esas, la más vieja. Vacío si todas vinieron con invitación. Se cuenta por redes amplias
// (/24 y /48) porque cambiar de dirección dentro de una no cuesta nada.
func crowdedRequest(ctx context.Context, tx *sql.Tx, instanceID string) (string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id, ip, attempts FROM access_requests WHERE instance_id = ? AND invite IS NULL ORDER BY attempts, first_at, rowid", instanceID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type request struct{ id, network string }
	var list []request
	crowd := map[string]int{}
	for rows.Next() {
		var r request
		var ip string
		var attempts int
		if err := rows.Scan(&r.id, &ip, &attempts); err != nil {
			return "", err
		}
		r.network = network(ip)
		crowd[r.network]++
		list = append(list, r)
	}
	victim, most := "", 0
	for _, r := range list {
		if crowd[r.network] > most {
			victim, most = r.id, crowd[r.network]
		}
	}
	return victim, rows.Err()
}

// network es la red amplia de una dirección, o de una red /64 de IPv6.
func network(ip string) string {
	text, _, _ := strings.Cut(ip, "/")
	a, err := netip.ParseAddr(text)
	if err != nil {
		return ip
	}
	bits := 48
	if a.Is4() {
		bits = 24
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ip
	}
	return p.String()
}

// AccessRequests devuelve las solicitudes pendientes, la más nueva primero.
func (s *Store) AccessRequests(ctx context.Context, instanceID string) ([]AccessRequest, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, ip, via, invite, attempts, first_at, last_at FROM access_requests
		WHERE instance_id = ? ORDER BY first_at DESC, rowid DESC`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessRequest{}
	for rows.Next() {
		var r AccessRequest
		var invite sql.NullString
		var first, last int64
		if err := rows.Scan(&r.ID, &r.Name, &r.IP, &r.Via, &invite, &r.Attempts, &first, &last); err != nil {
			return nil, err
		}
		r.Invite, r.Invited, r.FirstAt, r.LastAt = invite.String, invite.Valid, toTime(first), toTime(last)
		out = append(out, r)
	}
	return out, rows.Err()
}

// takeRequest saca una solicitud de la lista.
func takeRequest(ctx context.Context, tx *sql.Tx, instanceID, id string) (e AccessEntry, err error) {
	err = tx.QueryRowContext(ctx, "DELETE FROM access_requests WHERE instance_id = ? AND id = ? RETURNING name, ip", instanceID, id).Scan(&e.Name, &e.IP)
	return e, mapError(err)
}

// ApproveAccess aprueba una solicitud: ese nombre, solo desde esa dirección. Un nombre conserva sus
// últimas maxIPs direcciones.
func (s *Store) ApproveAccess(ctx context.Context, instanceID, requestID, by string, now time.Time, maxIPs int) (e AccessEntry, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if e, err = takeRequest(ctx, tx, instanceID, requestID); err != nil {
			return err
		}
		e.By, e.CreatedAt = by, now
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO access_allow (instance_id, name, ip, approved_by, created_at) VALUES (?, ?, ?, ?, ?)",
			instanceID, e.Name, e.IP, by, now.UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM access_allow WHERE instance_id = ?1 AND name = ?2 AND ip NOT IN
			(SELECT ip FROM access_allow WHERE instance_id = ?1 AND name = ?2 ORDER BY ip = ?3 DESC, created_at DESC LIMIT ?4)`, instanceID, e.Name, e.IP, maxIPs)
		return err
	})
	return e, err
}

// RejectAccess rechaza una solicitud: esa pareja de nombre y dirección no vuelve a aparecer. Se
// recuerdan los últimos keep rechazos.
func (s *Store) RejectAccess(ctx context.Context, instanceID, requestID string, now time.Time, keep int) (e AccessEntry, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if e, err = takeRequest(ctx, tx, instanceID, requestID); err != nil {
			return err
		}
		e.CreatedAt = now
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO access_denied (instance_id, name, ip, created_at) VALUES (?, ?, ?, ?)",
			instanceID, e.Name, e.IP, now.UnixMilli()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM access_denied WHERE instance_id = ?1 AND (name, ip) NOT IN
			(SELECT name, ip FROM access_denied WHERE instance_id = ?1 ORDER BY created_at DESC LIMIT ?2)`, instanceID, keep)
		return err
	})
	return e, err
}

// AllowedAccess devuelve los aprobados, por nombre y con la dirección más reciente primero.
func (s *Store) AllowedAccess(ctx context.Context, instanceID string) ([]AccessEntry, error) {
	return s.accessEntries(ctx, "SELECT name, ip, approved_by, created_at FROM access_allow WHERE instance_id = ? ORDER BY name, created_at DESC", instanceID)
}

// DeniedAccess devuelve los rechazados, el último primero.
func (s *Store) DeniedAccess(ctx context.Context, instanceID string) ([]AccessEntry, error) {
	return s.accessEntries(ctx, "SELECT name, ip, '', created_at FROM access_denied WHERE instance_id = ? ORDER BY created_at DESC, name", instanceID)
}

func (s *Store) accessEntries(ctx context.Context, query, instanceID string) ([]AccessEntry, error) {
	rows, err := s.db.QueryContext(ctx, query, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessEntry{}
	for rows.Next() {
		var e AccessEntry
		var at int64
		if err := rows.Scan(&e.Name, &e.IP, &e.By, &at); err != nil {
			return nil, err
		}
		e.CreatedAt = toTime(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// RevokeAccess quita a un aprobado, con todas sus direcciones.
func (s *Store) RevokeAccess(ctx context.Context, instanceID, name string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM access_allow WHERE instance_id = ? AND name = ?", instanceID, name))
}

// ForgiveAccess olvida los rechazos de un nombre: podrá volver a pedir entrada.
func (s *Store) ForgiveAccess(ctx context.Context, instanceID, name string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM access_denied WHERE instance_id = ? AND name = ?", instanceID, name))
}

// AccessSession es una visita de un jugador que pasó por la portería.
type AccessSession struct {
	ID        int64
	Name      string
	IP        string
	Via       string
	StartedAt time.Time
	// EndedAt falta mientras sigue dentro o si Colmena se cerró de golpe y no se pudo medir.
	EndedAt *time.Time
}

// StartAccessSession anota una visita y olvida las más viejas que keep.
func (s *Store) StartAccessSession(ctx context.Context, instanceID string, v AccessSession, keep int) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO access_sessions (instance_id, name, ip, via, started_at) SELECT id, ?, ?, ?, ? FROM instances WHERE id = ?`,
			v.Name, v.IP, v.Via, v.StartedAt.UnixMilli(), instanceID)
		if err := needRow(res, err); err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM access_sessions WHERE instance_id = ?1 AND id <=
			(SELECT id FROM access_sessions WHERE instance_id = ?1 ORDER BY id DESC LIMIT 1 OFFSET ?2)`, instanceID, keep)
		return err
	})
	return id, err
}

// EndAccessSession anota el final de una visita.
func (s *Store) EndAccessSession(ctx context.Context, id int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE access_sessions SET ended_at = ? WHERE id = ?", at.UnixMilli(), id)
	return err
}

// AccessSessions devuelve las visitas, la última primero.
func (s *Store) AccessSessions(ctx context.Context, instanceID string, limit int) ([]AccessSession, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, ip, via, started_at, ended_at FROM access_sessions WHERE instance_id = ? ORDER BY id DESC LIMIT ?", instanceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessSession{}
	for rows.Next() {
		var v AccessSession
		var started int64
		var ended sql.NullInt64
		if err := rows.Scan(&v.ID, &v.Name, &v.IP, &v.Via, &started, &ended); err != nil {
			return nil, err
		}
		v.StartedAt = toTime(started)
		if ended.Valid {
			at := toTime(ended.Int64)
			v.EndedAt = &at
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AccessInvite es un código que deja pedir entrada con recomendación. Del código solo se guarda
// su huella.
type AccessInvite struct {
	ID        string
	CodeHash  string
	Label     string
	By        string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// AddAccessInvite guarda una invitación. ErrNotFound: la instancia no existe o ya tiene limit sin usar.
func (s *Store) AddAccessInvite(ctx context.Context, instanceID string, v AccessInvite, limit int) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO access_invites (id, instance_id, code_hash, label, created_by, created_at, expires_at)
		SELECT ?1, id, ?3, ?4, ?5, ?6, ?7 FROM instances WHERE id = ?2 AND
		(SELECT count(*) FROM access_invites WHERE instance_id = ?2 AND used_at IS NULL AND expires_at > ?6) < ?8`,
		v.ID, instanceID, v.CodeHash, v.Label, v.By, v.CreatedAt.UnixMilli(), v.ExpiresAt.UnixMilli(), limit))
}

// UseAccessInvite gasta una invitación y devuelve su etiqueta. ErrNotFound si no existe, venció o
// ya se usó.
func (s *Store) UseAccessInvite(ctx context.Context, instanceID, codeHash string, now time.Time) (label string, err error) {
	err = s.db.QueryRowContext(ctx, `UPDATE access_invites SET used_at = ?1 WHERE instance_id = ?2 AND code_hash = ?3 AND used_at IS NULL AND expires_at > ?1
		RETURNING label`, now.UnixMilli(), instanceID, codeHash).Scan(&label)
	return label, mapError(err)
}

// AccessInvites devuelve las invitaciones que todavía sirven.
func (s *Store) AccessInvites(ctx context.Context, instanceID string, now time.Time) ([]AccessInvite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, label, created_by, created_at, expires_at FROM access_invites
		WHERE instance_id = ? AND used_at IS NULL AND expires_at > ? ORDER BY created_at DESC`, instanceID, now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccessInvite{}
	for rows.Next() {
		var v AccessInvite
		var created, expires int64
		if err := rows.Scan(&v.ID, &v.Label, &v.By, &created, &expires); err != nil {
			return nil, err
		}
		v.CreatedAt, v.ExpiresAt = toTime(created), toTime(expires)
		out = append(out, v)
	}
	return out, rows.Err()
}

// PurgeAccess olvida visitas y solicitudes anteriores a before y las invitaciones que ya no sirven.
func (s *Store) PurgeAccess(ctx context.Context, before, now time.Time) error {
	_, sessions := s.db.ExecContext(ctx, "DELETE FROM access_sessions WHERE started_at < ?", before.UnixMilli())
	_, requests := s.db.ExecContext(ctx, "DELETE FROM access_requests WHERE last_at < ?", before.UnixMilli())
	_, invites := s.db.ExecContext(ctx, "DELETE FROM access_invites WHERE used_at IS NOT NULL OR expires_at < ?", now.UnixMilli())
	return errors.Join(sessions, requests, invites)
}

// InstanceTunnel dice con qué nombre se publica una instancia por el túnel.
type InstanceTunnel struct {
	InstanceID string
	Subdomain  string
	Enabled    bool
}

// InstanceTunnels devuelve lo publicado de todas las instancias.
func (s *Store) InstanceTunnels(ctx context.Context) ([]InstanceTunnel, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT instance_id, subdomain, enabled FROM instance_tunnels ORDER BY subdomain")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InstanceTunnel{}
	for rows.Next() {
		var t InstanceTunnel
		if err := rows.Scan(&t.InstanceID, &t.Subdomain, &t.Enabled); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetInstanceTunnel publica una instancia o deja de hacerlo. ErrDuplicate: otra usa ese nombre;
// ErrNotFound: la instancia no existe.
func (s *Store) SetInstanceTunnel(ctx context.Context, t InstanceTunnel) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO instance_tunnels (instance_id, subdomain, enabled) SELECT id, ?2, ?3 FROM instances WHERE id = ?1
		ON CONFLICT (instance_id) DO UPDATE SET subdomain = excluded.subdomain, enabled = excluded.enabled`, t.InstanceID, t.Subdomain, t.Enabled))
}

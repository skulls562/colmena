package store

import (
	"context"
	"encoding/json"
	"time"
)

// InstanceRecord es una instancia guardada. Config es JSON; su forma la define el
// paquete instance.
type InstanceRecord struct {
	ID string
	// Owner es la cuenta dueña. Vacío: de nadie, y entonces no lo ve nadie.
	Owner     string
	Config    []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Instances devuelve todas las instancias por orden de creación.
func (s *Store) Instances(ctx context.Context) ([]InstanceRecord, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, coalesce(owner_id, ''), config, created_at, updated_at FROM instances ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InstanceRecord
	for rows.Next() {
		var r InstanceRecord
		var config string
		var created, updated int64
		if err := rows.Scan(&r.ID, &r.Owner, &config, &created, &updated); err != nil {
			return nil, err
		}
		r.Config, r.CreatedAt, r.UpdatedAt = []byte(config), toTime(created), toTime(updated)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveInstance crea o actualiza una instancia. El dueño solo se guarda al crearla.
func (s *Store) SaveInstance(ctx context.Context, r InstanceRecord) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO instances (id, owner_id, config, created_at, updated_at) VALUES (?, nullif(?, ''), ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET config = excluded.config, updated_at = excluded.updated_at`,
		r.ID, r.Owner, string(r.Config), r.CreatedAt.UnixMilli(), r.UpdatedAt.UnixMilli())
	return err
}

// DeleteInstance borra una instancia y sus métricas.
func (s *Store) DeleteInstance(ctx context.Context, id string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM instances WHERE id = ?", id))
}

// MetricPoint es una muestra de consumo.
type MetricPoint struct {
	TS      int64   `json:"ts"`
	CPU     float64 `json:"cpu"`
	RAMMB   int     `json:"ram_mb"`
	Players int     `json:"players"`
}

// AddMetric guarda una muestra. Repetir el mismo instante la reemplaza.
func (s *Store) AddMetric(ctx context.Context, instanceID string, p MetricPoint) error {
	_, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO metrics (instance_id, ts, cpu, ram_mb, players) VALUES (?, ?, ?, ?, ?)",
		instanceID, p.TS, p.CPU, p.RAMMB, p.Players)
	return err
}

// Metrics devuelve las muestras desde un instante, promediadas en tramos de step.
func (s *Store) Metrics(ctx context.Context, instanceID string, since time.Time, step time.Duration) ([]MetricPoint, error) {
	ms := step.Milliseconds()
	rows, err := s.db.QueryContext(ctx, `SELECT (ts / ?1) * ?1 AS bucket, round(avg(cpu), 1),
		CAST(round(avg(ram_mb)) AS INTEGER), CAST(round(avg(players)) AS INTEGER)
		FROM metrics WHERE instance_id = ?2 AND ts >= ?3 GROUP BY bucket ORDER BY bucket`, ms, instanceID, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	points := []MetricPoint{}
	for rows.Next() {
		var p MetricPoint
		if err := rows.Scan(&p.TS, &p.CPU, &p.RAMMB, &p.Players); err != nil {
			return nil, err
		}
		points = append(points, p)
	}
	return points, rows.Err()
}

// AuditEntry es una acción registrada. Quien la crea debe quitar antes los secretos.
type AuditEntry struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	User   string `json:"user"`
	IP     string `json:"ip"`
	Action string `json:"action"`
	Target string `json:"target"`
	Detail string `json:"detail"`
	OK     bool   `json:"ok"`
	// Machine marca una acción del equipo o de cuentas: nunca se asocia a un servidor aunque Target coincida con un id.
	Machine bool `json:"-"`
}

// AddAudit registra una acción. Si no es de equipo y el objetivo es un servidor que existe, queda como suya: así la ve su dueño.
func (s *Store) AddAudit(ctx context.Context, e AuditEntry) error {
	if e.Machine {
		_, err := s.db.ExecContext(ctx, `INSERT INTO audit (ts, user, ip, action, target, detail, ok, instance_id)
			VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, NULL)`,
			e.TS, e.User, e.IP, e.Action, e.Target, e.Detail, e.OK)
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO audit (ts, user, ip, action, target, detail, ok, instance_id)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, (SELECT id FROM instances WHERE id = ?5))`,
		e.TS, e.User, e.IP, e.Action, e.Target, e.Detail, e.OK)
	return err
}

// AuditOf devuelve las últimas acciones de un servidor, la más nueva primero.
func (s *Store) AuditOf(ctx context.Context, instanceID string, limit int) ([]AuditEntry, error) {
	return s.audit(ctx, "instance_id = ?", instanceID, limit)
}

// Audit devuelve las últimas acciones de esos tipos que no son de ningún servidor, la más nueva primero.
func (s *Store) Audit(ctx context.Context, actions []string, limit int) ([]AuditEntry, error) {
	list, err := json.Marshal(actions)
	if err != nil {
		return nil, err
	}
	return s.audit(ctx, "instance_id IS NULL AND action IN (SELECT value FROM json_each(?))", string(list), limit)
}

func (s *Store) audit(ctx context.Context, where, arg string, limit int) ([]AuditEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, ts, user, ip, action, target, detail, ok FROM audit WHERE "+where+
		" ORDER BY id DESC LIMIT ?", arg, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.TS, &e.User, &e.IP, &e.Action, &e.Target, &e.Detail, &e.OK); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// Ownerless cuenta los servidores sin dueño: no los ve nadie y hay que avisar en el registro.
func (s *Store) Ownerless(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM instances WHERE owner_id IS NULL").Scan(&n)
	return n, err
}

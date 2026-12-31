package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Table es una tabla de documentos JSON de una instancia. Su forma la define el paquete
// que los usa.
type Table struct{ name string }

// Tablas de documentos.
var (
	Backups        = Table{"backups"}
	BackupSettings = Table{"backup_settings"}
	Schedules      = Table{"schedules"}
	Webhooks       = Table{"webhooks"} // sin instancia: valen para todas
	// MinecraftUpdates es el historial de actualizaciones de cada servidor.
	MinecraftUpdates = Table{"minecraft_updates"}
	// MinecraftStaging son las instancias de pruebas: cada ficha es de la propia copia, con su mismo id.
	MinecraftStaging = Table{"minecraft_staging"}
	// SyncServers son los servidores que se sincronizan con otros equipos: cada ficha es de la instancia con su mismo id.
	SyncServers = Table{"sync_servers"}
	// Loans son los servidores prestados o que trajo otra persona: cada ficha es de la instancia con su mismo id.
	Loans = Table{"loans"}
)

// Doc es un documento guardado.
type Doc struct {
	ID         string
	InstanceID string
	Data       []byte
	CreatedAt  time.Time
}

// Docs devuelve los documentos de una instancia ("" los de todas), por orden de creación.
func (s *Store) Docs(ctx context.Context, t Table, instanceID string) ([]Doc, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, coalesce(instance_id, ''), data, created_at FROM "+t.name+
		" WHERE ?1 = '' OR instance_id = ?1 ORDER BY created_at, rowid", instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Doc
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func scanDoc(row scanner) (Doc, error) {
	var d Doc
	var data string
	var created int64
	err := row.Scan(&d.ID, &d.InstanceID, &data, &created)
	d.Data, d.CreatedAt = []byte(data), toTime(created)
	return d, mapError(err)
}

// Doc busca un documento.
func (s *Store) Doc(ctx context.Context, t Table, id string) (Doc, error) {
	return scanDoc(s.db.QueryRowContext(ctx, "SELECT id, coalesce(instance_id, ''), data, created_at FROM "+t.name+" WHERE id = ?", id))
}

// PutDoc crea o reemplaza un documento. Da ErrNotFound si su instancia ya no existe.
func (s *Store) PutDoc(ctx context.Context, t Table, d Doc) error {
	return needRow(s.db.ExecContext(ctx, `INSERT INTO `+t.name+` (id, instance_id, data, created_at)
		SELECT ?1, nullif(?2, ''), ?3, ?4 WHERE ?2 = '' OR EXISTS (SELECT 1 FROM instances WHERE id = ?2)
		ON CONFLICT (id) DO UPDATE SET data = excluded.data`, d.ID, d.InstanceID, string(d.Data), d.CreatedAt.UnixMilli()))
}

// UpdateDoc reemplaza un documento que ya existe; no lo vuelve a crear si se borró.
func (s *Store) UpdateDoc(ctx context.Context, t Table, id string, data []byte) error {
	return needRow(s.db.ExecContext(ctx, "UPDATE "+t.name+" SET data = ? WHERE id = ?", string(data), id))
}

// DeleteDoc borra un documento.
func (s *Store) DeleteDoc(ctx context.Context, t Table, id string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM "+t.name+" WHERE id = ?", id))
}

// AddRun anota una ejecución de una tarea programada y olvida las más viejas que keep.
func (s *Store) AddRun(ctx context.Context, scheduleID string, data []byte, keep int) (id int64, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO schedule_runs (schedule_id, data) SELECT id, ? FROM schedules WHERE id = ?", string(data), scheduleID)
		if err := needRow(res, err); err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM schedule_runs WHERE schedule_id = ?1 AND id <=
			(SELECT id FROM schedule_runs WHERE schedule_id = ?1 ORDER BY id DESC LIMIT 1 OFFSET ?2)`, scheduleID, keep)
		return err
	})
	return id, err
}

// UpdateRun cambia una ejecución.
func (s *Store) UpdateRun(ctx context.Context, id int64, data []byte) error {
	return needRow(s.db.ExecContext(ctx, "UPDATE schedule_runs SET data = ? WHERE id = ?", string(data), id))
}

// Run es una ejecución guardada.
type Run struct {
	ID   int64
	Data []byte
}

// Runs devuelve las ejecuciones de una tarea, la más nueva primero.
func (s *Store) Runs(ctx context.Context, scheduleID string, limit int) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, data FROM schedule_runs WHERE schedule_id = ? ORDER BY id DESC LIMIT ?", scheduleID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var data string
		if err := rows.Scan(&r.ID, &data); err != nil {
			return nil, err
		}
		r.Data = []byte(data)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Setting lee un ajuste general; "" si no se ha guardado.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

// SetSetting guarda un ajuste general.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

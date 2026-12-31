package hub

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registra el controlador "sqlite" (sin CGO)

	"github.com/skulls562/colmena/internal/discord/hublink"
)

// Lo que se guarda: la huella de la clave de cada Colmena con alguien vinculado, el id de Discord de cada persona y
// fechas. Ni nombres, ni servidores, ni jugadores, ni direcciones.
const schema = `
CREATE TABLE IF NOT EXISTS colmenas (
	id TEXT PRIMARY KEY,
	disabled INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	last_seen INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS people (
	person TEXT PRIMARY KEY,
	colmena TEXT NOT NULL REFERENCES colmenas(id) ON DELETE CASCADE,
	tag TEXT NOT NULL,
	linked_at INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS people_colmena ON people(colmena);
CREATE TABLE IF NOT EXISTS blocked (
	person TEXT PRIMARY KEY,
	blocked_at INTEGER NOT NULL
) STRICT;
`

var (
	errNoColmena = errors.New("no hay ninguna Colmena con ese identificador")
	errNoPerson  = errors.New("esa persona no está en la central")
	errPerson    = errors.New("el identificador de una persona de Discord son solo cifras")
	errNotNow    = errors.New("no se puede unir a esa persona con esa Colmena")
)

type database struct{ *sql.DB }

func openDatabase(path string) (*database, error) {
	pragmas := url.Values{"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)", "foreign_keys(1)", "synchronous(NORMAL)", "secure_delete(1)"}, "_txlock": {"immediate"}}
	dsn := (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath(), RawQuery: pragmas.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err == nil {
		db.SetMaxOpenConns(1)
		_, err = db.Exec(schema)
	}
	if err != nil {
		return nil, fmt.Errorf("abrir los datos de la central: %w", err)
	}
	return &database{db}, nil
}

func (d *database) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // tras Commit no hace nada
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// route es a qué Colmena van las órdenes de una persona.
type route struct {
	colmena string
	// tag marca los botones que se le mandan: cambia en cada vínculo, y así los de uno anterior dejan de valer.
	tag string
}

// routeOf devuelve la ruta de una persona; vacía si no está vinculada.
func (d *database) routeOf(ctx context.Context, person string) (route, error) {
	var r route
	err := d.QueryRowContext(ctx, `SELECT p.colmena, p.tag FROM people p JOIN colmenas c ON c.id = p.colmena
		WHERE p.person = ? AND c.disabled = 0`, person).Scan(&r.colmena, &r.tag)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return r, err
}

func (d *database) isBlocked(ctx context.Context, person string) (yes bool, err error) {
	err = d.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM blocked WHERE person = ?)", person).Scan(&yes)
	return yes, err
}

func (d *database) isDisabled(ctx context.Context, id string) (yes bool, err error) {
	err = d.QueryRowContext(ctx, "SELECT disabled FROM colmenas WHERE id = ?", id).Scan(&yes)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return yes, err
}

// people son las personas unidas a una Colmena, y si está suspendida.
func (d *database) people(ctx context.Context, id string) (list []string, disabled bool, err error) {
	err = d.QueryRowContext(ctx, "SELECT disabled FROM colmenas WHERE id = ?", id).Scan(&disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return []string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows, err := d.QueryContext(ctx, "SELECT person FROM people WHERE colmena = ? ORDER BY linked_at, person", id)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	list = []string{}
	for rows.Next() {
		var person string
		if err := rows.Scan(&person); err != nil {
			return nil, false, err
		}
		list = append(list, person)
	}
	return list, disabled, rows.Err()
}

func (d *database) seen(ctx context.Context, id string, now time.Time) error {
	_, err := d.ExecContext(ctx, "UPDATE colmenas SET last_seen = ? WHERE id = ?", now.UnixMilli(), id)
	return err
}

// link une a una persona con una Colmena y devuelve la que tenía antes, si era otra.
func (d *database) link(ctx context.Context, person, id string, now time.Time) (before string, err error) {
	err = d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO colmenas (id, disabled, created_at, last_seen) VALUES (?1, 0, ?2, ?2) ON CONFLICT DO NOTHING", id, now.UnixMilli()); err != nil {
			return err
		}
		var refused bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM blocked WHERE person = ?1) OR EXISTS (SELECT 1 FROM colmenas WHERE id = ?2 AND disabled)
			OR (SELECT count(*) FROM people WHERE colmena = ?2 AND person <> ?1) >= ?3`, person, id, hublink.MaxPeople).Scan(&refused); err != nil {
			return err
		}
		if refused {
			return errNotNow
		}
		err := tx.QueryRowContext(ctx, "SELECT colmena FROM people WHERE person = ? AND colmena <> ?", person, id).Scan(&before)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO people (person, colmena, tag, linked_at) VALUES (?1, ?2, ?3, ?4)
			ON CONFLICT (person) DO UPDATE SET colmena = ?2, tag = ?3, linked_at = ?4`, person, id, strings.ToLower(rand.Text()[:tagSize]), now.UnixMilli()); err != nil {
			return err
		}
		return forgetEmpty(ctx, tx)
	})
	return before, err
}

// unlink separa a una persona y devuelve de qué Colmena; vacía si no lo estaba. Con only, solo si es esa.
func (d *database) unlink(ctx context.Context, person, only string) (id string, err error) {
	err = d.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM people WHERE person = ?1 AND (?2 = '' OR colmena = ?2) RETURNING colmena", person, only).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return forgetEmpty(ctx, tx)
	})
	return id, err
}

// forgetEmpty borra las Colmena sin nadie. Las suspendidas se recuerdan: si no, volverían a entrar.
func forgetEmpty(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM colmenas WHERE disabled = 0 AND id NOT IN (SELECT colmena FROM people)")
	return err
}

// Account es una Colmena con alguien vinculado, o suspendida.
type Account struct {
	ID                  string
	People              int
	Disabled            bool
	CreatedAt, LastSeen time.Time
}

// Accounts devuelve las Colmena que recuerda la central.
func (h *Hub) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT id, disabled, created_at, last_seen, (SELECT count(*) FROM people WHERE colmena = id)
		FROM colmenas ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		var a Account
		var created, seen int64
		if err := rows.Scan(&a.ID, &a.Disabled, &created, &seen, &a.People); err != nil {
			return nil, err
		}
		a.CreatedAt, a.LastSeen = time.UnixMilli(created), time.UnixMilli(seen)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (h *Hub) change(ctx context.Context, missing error, query string, args ...any) error {
	res, err := h.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, missing)
	}
	return nil
}

// Disable suspende una Colmena o la vuelve a admitir. Una central en marcha deja de repartirle en el acto y corta su
// conexión en segundos.
func (h *Hub) Disable(ctx context.Context, id string, disabled bool) error {
	return h.change(ctx, errNoColmena, "UPDATE colmenas SET disabled = ? WHERE id = ?", disabled, id)
}

// Remove olvida una Colmena y a sus personas. Puede volver a vincularse; para impedirlo, Disable.
func (h *Hub) Remove(ctx context.Context, id string) error {
	return h.change(ctx, errNoColmena, "DELETE FROM colmenas WHERE id = ?", id)
}

// Unlink separa a una persona de su Colmena.
func (h *Hub) Unlink(ctx context.Context, person string) error {
	if !validPerson(person) {
		return errPerson
	}
	id, err := h.db.unlink(ctx, person, "")
	if err == nil && id == "" {
		return errNoPerson
	}
	return err
}

// Block separa a una persona y deja de atenderla.
func (h *Hub) Block(ctx context.Context, person string) error {
	if !validPerson(person) {
		return errPerson
	}
	if _, err := h.db.ExecContext(ctx, "INSERT INTO blocked (person, blocked_at) VALUES (?, ?) ON CONFLICT DO NOTHING", person, time.Now().UnixMilli()); err != nil {
		return err
	}
	_, err := h.db.unlink(ctx, person, "")
	return err
}

// Unblock vuelve a atender a una persona.
func (h *Hub) Unblock(ctx context.Context, person string) error {
	return h.change(ctx, errNoPerson, "DELETE FROM blocked WHERE person = ?", person)
}

// validPerson indica si es un id de Discord: https://docs.discord.com/developers/reference#snowflakes
func validPerson(id string) bool {
	return id != "" && len(id) <= 20 && !strings.ContainsFunc(id, func(r rune) bool { return r < '0' || r > '9' })
}

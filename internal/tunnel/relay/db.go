package relay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registra el controlador "sqlite" (sin CGO)

	"github.com/skulls562/colmena/internal/tunnel/link"
)

var (
	errNoAccount = errors.New("no hay ninguna cuenta con ese identificador")
	errCode      = errors.New(link.ErrCode)
	errToken     = errors.New(link.ErrToken)
	errDisabled  = errors.New(link.ErrDisabled)
	errTaken     = errors.New(link.ErrTaken)
	errQuota     = errors.New(link.ErrQuota)
)

// Account es una Colmena emparejada.
type Account struct {
	ID        string
	Label     string
	Limits    Limits
	Disabled  bool
	CreatedAt time.Time
	LastSeen  time.Time
	// Names son los túneles que tiene reservados.
	Names []string
	// Players, In y Out son las conexiones y los bytes que recuerda el registro.
	Players int
	In, Out int64
}

const schema = `
CREATE TABLE IF NOT EXISTS codes (
	hash TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	limits TEXT NOT NULL,
	expires_at INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS accounts (
	id TEXT PRIMARY KEY,
	label TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	limits TEXT NOT NULL,
	disabled INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	last_seen INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS names (
	name TEXT PRIMARY KEY,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	used_at INTEGER NOT NULL
) STRICT;
CREATE TABLE IF NOT EXISTS visits (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	ip TEXT,
	started_at INTEGER NOT NULL,
	ended_at INTEGER NOT NULL,
	bytes_in INTEGER NOT NULL,
	bytes_out INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS visits_account ON visits(account_id);
CREATE INDEX IF NOT EXISTS visits_ended ON visits(ended_at);
CREATE INDEX IF NOT EXISTS visits_regular ON visits(account_id, ip) WHERE ip IS NOT NULL AND ` + playedAWhile + `;
`

// playedAWhile separa a quien jugó, al menos un minuto, de quien solo llamó a la puerta: la portería
// despide en segundos a los desconocidos.
const playedAWhile = "ended_at - started_at >= 60000"

const regularQuery = "SELECT EXISTS (SELECT 1 FROM visits WHERE account_id = ? AND ip = ? AND " + playedAWhile + ")"

type database struct{ *sql.DB }

func openDatabase(path string) (*database, error) {
	pragmas := url.Values{"_pragma": {"journal_mode(WAL)", "busy_timeout(5000)", "foreign_keys(1)", "synchronous(NORMAL)"}, "_txlock": {"immediate"}}
	dsn := (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath(), RawQuery: pragmas.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err == nil {
		db.SetMaxOpenConns(1)
		_, err = db.Exec(schema)
	}
	if err != nil {
		return nil, fmt.Errorf("abrir los datos del relay: %w", err)
	}
	return &database{db}, nil
}

func hashOf(secret []byte) string {
	sum := sha256.Sum256(secret)
	return hex.EncodeToString(sum[:])
}

func newID() string { return strings.ToLower(rand.Text()[:8]) }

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

// addCode guarda la huella de un código de emparejamiento y lo que tendrá su cuenta.
func (d *database) addCode(ctx context.Context, secret []byte, label string, l Limits, expires time.Time) error {
	limits, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, "INSERT INTO codes (hash, label, limits, expires_at) VALUES (?, ?, ?, ?)", hashOf(secret), label, string(limits), expires.UnixMilli())
	return err
}

// redeem gasta un código y crea su cuenta. El código se borra: no sirve dos veces.
func (d *database) redeem(ctx context.Context, secret, token []byte, now time.Time) (a Account, err error) {
	err = d.tx(ctx, func(tx *sql.Tx) error {
		var limits string
		err := tx.QueryRowContext(ctx, "DELETE FROM codes WHERE hash = ? AND expires_at > ? RETURNING label, limits", hashOf(secret), now.UnixMilli()).Scan(&a.Label, &limits)
		if errors.Is(err, sql.ErrNoRows) {
			return errCode
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(limits), &a.Limits); err != nil {
			return err
		}
		a.ID, a.CreatedAt, a.LastSeen = newID(), now, now
		_, err = tx.ExecContext(ctx, "INSERT INTO accounts (id, label, token_hash, limits, disabled, created_at, last_seen) VALUES (?, ?, ?, ?, 0, ?, ?)",
			a.ID, a.Label, hashOf(token), limits, now.UnixMilli(), now.UnixMilli())
		return err
	})
	return a, err
}

type scanner interface{ Scan(...any) error }

const accountColumns = "id, label, limits, disabled, created_at, last_seen"

func scanAccount(row scanner) (a Account, err error) {
	var limits string
	var created, seen int64
	if err := row.Scan(&a.ID, &a.Label, &limits, &a.Disabled, &created, &seen); err != nil {
		return a, err
	}
	a.CreatedAt, a.LastSeen = time.UnixMilli(created).UTC(), time.UnixMilli(seen).UTC()
	return a, json.Unmarshal([]byte(limits), &a.Limits)
}

// signIn busca la cuenta de una credencial. Se busca por su huella: comparar no revela nada.
func (d *database) signIn(ctx context.Context, token []byte, now time.Time) (Account, error) {
	a, err := scanAccount(d.QueryRowContext(ctx, "UPDATE accounts SET last_seen = ? WHERE token_hash = ? RETURNING "+accountColumns, now.UnixMilli(), hashOf(token)))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return a, errToken
	case err == nil && a.Disabled:
		return a, errDisabled
	}
	return a, err
}

func (d *database) account(ctx context.Context, id string) (Account, error) {
	a, err := scanAccount(d.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE id = ?", id))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return a, errToken
	case err == nil && a.Disabled:
		return a, errDisabled
	}
	return a, err
}

// claim reserva para una cuenta los nombres que anuncia y dice cuáles no puede usar. Un nombre es
// de quien lo anunció primero, también cuando está desconectado: si no, otro podría quedarse con la
// dirección que ya tienen los amigos. Al pasar del cupo se suelta el que lleva más tiempo sin usar.
func (d *database) claim(ctx context.Context, a Account, names []string, now time.Time) (failed map[string]error, err error) {
	failed = map[string]error{}
	err = d.tx(ctx, func(tx *sql.Tx) error {
		for i, name := range names {
			if i >= a.Limits.Tunnels {
				failed[name] = errQuota
				continue
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO names (name, account_id, used_at) VALUES (?1, ?2, ?3)
				ON CONFLICT (name) DO UPDATE SET used_at = excluded.used_at WHERE account_id = ?2`, name, a.ID, now.UnixMilli())
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 0 {
				failed[name] = errTaken
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM names WHERE account_id = ?1 AND name NOT IN
			(SELECT name FROM names WHERE account_id = ?1 ORDER BY used_at DESC, name LIMIT ?2)`, a.ID, a.Limits.Tunnels)
		return err
	})
	return failed, err
}

// Visit es una conexión de un jugador, sin nada de lo que dijo.
type Visit struct {
	Account, Name, IP string
	Start, End        time.Time
	In, Out           int64
}

func (d *database) addVisits(ctx context.Context, visits []Visit) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		for _, v := range visits {
			var ip any
			if v.IP != "" {
				ip = v.IP
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO visits (account_id, name, ip, started_at, ended_at, bytes_in, bytes_out)
				SELECT id, ?2, ?3, ?4, ?5, ?6, ?7 FROM accounts WHERE id = ?1`, v.Account, v.Name, ip, v.Start.UnixMilli(), v.End.UnixMilli(), v.In, v.Out); err != nil {
				return err
			}
		}
		return nil
	})
}

// regular dice si desde esa dirección ya se jugó un rato en una cuenta, mientras se guarde.
func (d *database) regular(ctx context.Context, account, ip string) (bool, error) {
	var known bool
	err := d.QueryRowContext(ctx, regularQuery, account, ip).Scan(&known)
	return known, err
}

// purge olvida lo que ya cumplió su plazo.
func (d *database) purge(ctx context.Context, c Config, now time.Time) error {
	_, ips := d.ExecContext(ctx, "UPDATE visits SET ip = NULL WHERE ip IS NOT NULL AND ended_at < ?", now.Add(-time.Duration(c.KeepIPHours)*time.Hour).UnixMilli())
	_, visits := d.ExecContext(ctx, "DELETE FROM visits WHERE ended_at < ?", now.AddDate(0, 0, -c.KeepDays).UnixMilli())
	_, codes := d.ExecContext(ctx, "DELETE FROM codes WHERE expires_at < ?", now.UnixMilli())
	return errors.Join(ips, visits, codes)
}

// NewCode crea un código de emparejamiento de un solo uso. Solo se guarda su huella.
func (r *Relay) NewCode(ctx context.Context, label string, l Limits, lasts time.Duration) (string, error) {
	if err := l.Validate(); err != nil {
		return "", err
	}
	if lasts < time.Minute || lasts > 7*24*time.Hour {
		return "", errors.New("un código dura entre 1 minuto y 7 días")
	}
	pin, err := link.PinOf(&r.cert)
	if err != nil {
		return "", err
	}
	p := link.Pairing{Address: r.Public, Pin: pin}
	if _, err := rand.Read(p.Secret[:]); err != nil {
		return "", err
	}
	return p.String(), r.db.addCode(ctx, p.Secret[:], label, l, time.Now().Add(lasts))
}

// Accounts devuelve las cuentas con sus túneles y su consumo.
func (r *Relay) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+accountColumns+" FROM accounts ORDER BY created_at, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.db.usage(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *database) usage(ctx context.Context, a *Account) error {
	rows, err := d.QueryContext(ctx, "SELECT name FROM names WHERE account_id = ?", a.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		a.Names = append(a.Names, name)
	}
	slices.Sort(a.Names)
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	return d.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(bytes_in), 0), coalesce(sum(bytes_out), 0) FROM visits WHERE account_id = ?", a.ID).Scan(&a.Players, &a.In, &a.Out)
}

func (r *Relay) changeAccount(ctx context.Context, query string, args ...any) error {
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, errNoAccount)
	}
	return nil
}

// Disable suspende una cuenta o la vuelve a admitir. Un relay en marcha lo aplica en segundos.
func (r *Relay) Disable(ctx context.Context, id string, disabled bool) error {
	return r.changeAccount(ctx, "UPDATE accounts SET disabled = ? WHERE id = ?", disabled, id)
}

// Remove borra una cuenta, con sus nombres y su registro. Su credencial deja de servir.
func (r *Relay) Remove(ctx context.Context, id string) error {
	return r.changeAccount(ctx, "DELETE FROM accounts WHERE id = ?", id)
}

// SetLimits cambia los límites de una cuenta.
func (r *Relay) SetLimits(ctx context.Context, id string, l Limits) error {
	if err := l.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return r.changeAccount(ctx, "UPDATE accounts SET limits = ? WHERE id = ?", string(data), id)
}

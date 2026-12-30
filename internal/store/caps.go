package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// Caps son las áreas de un servidor que alcanza una cuenta. El nivel dice cuánto puede hacer y el área, dónde:
// las áreas solo restan.
type Caps uint8

// Áreas. Los bits se guardan en la base: no cambian de valor.
const (
	CapView Caps = 1 << iota
	CapPower
	CapConsole
	CapFiles
	CapBackups
	CapPlayers

	CapsAll = CapView | CapPower | CapConsole | CapFiles | CapBackups | CapPlayers
)

// capNames son los nombres en la API, en el orden de sus bits.
var capNames = []string{"view", "power", "console", "files", "backups", "players"}

// Names devuelve los nombres de las áreas.
func (c Caps) Names() []string {
	out := []string{}
	for i, name := range capNames {
		if c&(1<<i) != 0 {
			out = append(out, name)
		}
	}
	return out
}

// ParseCaps lee nombres de áreas. Cualquier área añade view: sin ver el servidor no sirve de nada.
func ParseCaps(names []string) (Caps, error) {
	var c Caps
	for _, name := range names {
		i := slices.Index(capNames, name)
		if i < 0 {
			return 0, fmt.Errorf("el área %q no existe", name)
		}
		c |= 1 << i
	}
	return c.withView(), nil
}

func (c Caps) withView() Caps {
	if c == 0 {
		return 0
	}
	return c | CapView
}

// Level es cuánto puede hacer en un servidor alguien con quien se comparte.
type Level string

// Niveles de un servidor compartido.
const (
	LevelViewer   Level = "viewer"   // solo mirar
	LevelOperator Level = "operator" // usarlo
)

// Valid indica si el nivel existe.
func (l Level) Valid() bool { return l == LevelViewer || l == LevelOperator }

// Grant es lo que el dueño de un servidor le comparte a otra cuenta.
type Grant struct {
	Caps  Caps  `json:"caps"`
	Level Level `json:"level"`
	// Modify deja instalar contenido y cambiar archivos, que es ejecutar programas en el equipo. Solo cuenta con
	// LevelOperator.
	Modify bool `json:"modify"`
}

// Reach es hasta dónde llega una cuenta en un servidor, de menos a más.
type Reach int

// Alcances.
const (
	ReachNone Reach = iota
	ReachView
	ReachOperate
	ReachModify
	ReachOwner
)

// String es el nombre del alcance en la API.
func (r Reach) String() string {
	if r < ReachNone || r > ReachOwner {
		return ""
	}
	return [...]string{"", "viewer", "operator", "editor", "owner"}[r]
}

func (g Grant) reach() Reach {
	switch {
	case g.Caps&CapView == 0:
		return ReachNone
	case g.Level != LevelOperator:
		return ReachView
	case !g.Modify:
		return ReachOperate
	}
	return ReachModify
}

// CapsOn son las áreas de la cuenta en un servidor: todas si es suyo, las que diga su fila si se lo comparten y
// ninguna en los demás. Administrar el equipo no da ninguna.
func (u User) CapsOn(instanceID string) Caps {
	if u.Owned[instanceID] {
		return CapsAll
	}
	return u.Grants[instanceID].Caps
}

// ReachOn es hasta dónde llega la cuenta en un servidor.
func (u User) ReachOn(instanceID string) Reach {
	if u.Owned[instanceID] {
		return ReachOwner
	}
	return u.Grants[instanceID].reach()
}

// Owns indica si el servidor es de la cuenta.
func (u User) Owns(instanceID string) bool { return u.Owned[instanceID] }

// Owning devuelve la cuenta con un servidor más: el que acaba de crear, que no estaba cuando se leyó.
func (u User) Owning(instanceID string) User {
	owned := map[string]bool{instanceID: true}
	for id := range u.Owned {
		owned[id] = true
	}
	u.Owned = owned
	return u
}

// SeesSomething indica si la cuenta tiene algún servidor, suyo o compartido.
func (u User) SeesSomething() bool {
	if len(u.Owned) > 0 {
		return true
	}
	for _, g := range u.Grants {
		if g.reach() > ReachNone {
			return true
		}
	}
	return false
}

// Share es una fila de «con quién comparto este servidor».
type Share struct {
	UserID   string
	Username string
	Grant
}

const upsertShare = `INSERT INTO user_grants (user_id, instance_id, caps, level, can_modify) VALUES (?, ?, ?, ?, ?)
	ON CONFLICT (user_id, instance_id) DO UPDATE SET caps = excluded.caps, level = excluded.level, can_modify = excluded.can_modify`

func saveGrant(ctx context.Context, tx *sql.Tx, userID, instanceID string, g Grant) error {
	_, err := tx.ExecContext(ctx, upsertShare, userID, instanceID, g.Caps.withView(), g.Level, g.Modify && g.Level == LevelOperator)
	return mapError(err)
}

// SaveShare comparte un servidor con una cuenta o cambia lo que ya se le compartía. Da ErrNotFound si el servidor o
// la cuenta no existen, o si la cuenta es la dueña.
func (s *Store) SaveShare(ctx context.Context, instanceID, userID string, g Grant) error {
	if g.Caps == 0 || !g.Level.Valid() {
		return fmt.Errorf("compartir %s sin áreas o con el nivel %q", instanceID, g.Level)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		var ok int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM instances i, users u
			WHERE i.id = ? AND u.id = ? AND i.owner_id IS NOT u.id`, instanceID, userID).Scan(&ok); err != nil {
			return err
		}
		if ok == 0 {
			return ErrNotFound
		}
		return saveGrant(ctx, tx, userID, instanceID, g)
	})
}

// DeleteShare deja de compartir un servidor con una cuenta.
func (s *Store) DeleteShare(ctx context.Context, instanceID, userID string) error {
	return needRow(s.db.ExecContext(ctx, "DELETE FROM user_grants WHERE instance_id = ? AND user_id = ?", instanceID, userID))
}

// Shares devuelve con quién se comparte un servidor, por nombre.
func (s *Store) Shares(ctx context.Context, instanceID string) ([]Share, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.username, g.caps, g.level, g.can_modify
		FROM user_grants g JOIN users u ON u.id = g.user_id WHERE g.instance_id = ? ORDER BY u.username`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Share{}
	for rows.Next() {
		var x Share
		if err := rows.Scan(&x.UserID, &x.Username, &x.Caps, &x.Level, &x.Modify); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// OwnerName es el nombre de la cuenta dueña de un servidor; vacío si no es de nadie.
func (s *Store) OwnerName(ctx context.Context, instanceID string) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(u.username), '') FROM instances i JOIN users u ON u.id = i.owner_id WHERE i.id = ?", instanceID).Scan(&name)
	return name, err
}

// CopyShares comparte to con las mismas personas que from: la copia de pruebas de un servidor es del mismo dueño y la
// siguen viendo los mismos.
func (s *Store) CopyShares(ctx context.Context, from, to string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_grants (user_id, instance_id, caps, level, can_modify)
		SELECT user_id, ?, caps, level, can_modify FROM user_grants WHERE instance_id = ?`, to, from)
	return err
}

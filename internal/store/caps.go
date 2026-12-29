package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// Caps son las áreas de un servidor que alcanza una cuenta. El rol dice cuánto puede hacer y el área, dónde:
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

// Permissions son las áreas de una cuenta: Default vale para todo servidor sin entrada en Servers, también
// para los que se creen después.
type Permissions struct {
	Default Caps
	Servers map[string]Caps
}

// CapsOn son las áreas de la cuenta en un servidor. Un administrador las tiene siempre todas.
func (u User) CapsOn(instanceID string) Caps {
	if u.Role == RoleAdmin {
		return CapsAll
	}
	if c, ok := u.Grants[instanceID]; ok {
		return c
	}
	return u.DefaultCaps
}

// SeesSomething indica si la cuenta tiene algún permiso: un administrador, áreas por defecto o alguna fila.
func (u User) SeesSomething() bool {
	if u.Role == RoleAdmin || u.DefaultCaps&CapView != 0 {
		return true
	}
	for _, c := range u.Grants {
		if c&CapView != 0 {
			return true
		}
	}
	return false
}

// insertGrants guarda las filas por servidor de una cuenta.
func insertGrants(ctx context.Context, tx *sql.Tx, userID string, servers map[string]Caps) error {
	for instanceID, c := range servers {
		if _, err := tx.ExecContext(ctx, "INSERT INTO user_grants (user_id, instance_id, caps) VALUES (?, ?, ?)",
			userID, instanceID, c.withView()); err != nil {
			return mapError(err)
		}
	}
	return nil
}

// CopyGrants da a la instancia to las mismas filas por servidor que tiene from, también en las invitaciones
// pendientes: una copia no debe enseñar lo que la original esconde.
func (s *Store) CopyGrants(ctx context.Context, from, to string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_grants (user_id, instance_id, caps)
			SELECT user_id, ?, caps FROM user_grants WHERE instance_id = ?`, to, from); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE account_invites
			SET grants = json_set(grants, '$."' || ?1 || '"', json_extract(grants, '$."' || ?2 || '"'))
			WHERE used_at IS NULL AND json_extract(grants, '$."' || ?2 || '"') IS NOT NULL`, to, from)
		return err
	})
}

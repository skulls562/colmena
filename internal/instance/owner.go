package instance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/files"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

// Cada instancia es de una cuenta. Lo que puede crear y encender quien no administra el equipo se comprueba aquí y no
// en la API: también lo encienden las programaciones, quien entra a jugar y el arranque de Colmena.

const (
	// memberShare es la parte de la memoria del equipo, en porcentaje, que pueden ocupar a la vez entre todas las
	// cuentas que no lo administran: sus límites de una en una no protegen de que sean muchas.
	memberShare = 75
	// memberDisk es el espacio que debe quedar libre para que una de ellas cree otro servidor.
	memberDisk = 5 << 30
)

// load es la memoria reservada por una instancia encendida.
type load struct {
	owner string
	ramMB int
}

// Owner es la cuenta dueña de la instancia; vacía, de nadie.
func (i *Instance) Owner() string { return i.owner }

// AdoptOwnerless asigna en memoria las instancias que no tenían dueño (como tras crear la primera cuenta).
func (m *Manager) AdoptOwnerless(owner string) {
	if owner == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, i := range m.instances {
		if i.owner == "" {
			i.owner = owner
		}
	}
}

// need es la memoria que ocupará una instancia, o 0 si no se sabe.
func need(t *template.Template, cfg Config) int {
	if cfg.Limits.RAMMB > 0 {
		return cfg.Limits.RAMMB
	}
	for _, x := range t.Variables {
		if n, ok := cfg.Variables[x.Key].(int); ok && x.Memory {
			return java.Footprint(n)
		}
	}
	return 0
}

// limited devuelve la cuenta si tiene límites: la de quien no administra el equipo. nil es sin límites, también para
// una instancia de nadie, que solo se crea en pruebas.
func (m *Manager) limited(ctx context.Context, owner string) (*store.User, error) {
	if owner == "" {
		return nil, nil
	}
	u, err := m.opts.Store.UserByID(ctx, owner)
	if errors.Is(err, store.ErrNotFound) {
		return nil, conflict("la cuenta dueña de este servidor ya no existe")
	}
	if err != nil {
		return nil, fmt.Errorf("leer la cuenta dueña: %w", err)
	}
	if u.Suspended {
		return nil, conflict("la cuenta dueña de este servidor está suspendida")
	}
	if u.Role == store.RoleAdmin {
		return nil, nil
	}
	return &u, nil
}

// checkNew comprueba que la cuenta puede tener otra instancia. Llamar con mu.
func (m *Manager) checkNew(ctx context.Context, owner string, t *template.Template, cfg Config, dir *string) error {
	u, err := m.limited(ctx, owner)
	if u == nil || err != nil {
		return err
	}
	if !u.CanCreate {
		return fault.Forbidden("tu cuenta no puede crear servidores; pídeselo a quien administra este equipo")
	}
	if len(u.Owned) >= u.MaxServers {
		return conflict("tu cuenta admite %d servidores y ya los tienes (las copias de pruebas también cuentan): borra uno o pide más a quien administra este equipo", u.MaxServers)
	}
	if dir != nil && strings.TrimSpace(*dir) != "" {
		return fault.Forbidden("la carpeta de un servidor solo la elige quien administra este equipo")
	}
	if err := checkConfig(*u, t, Config{}, cfg); err != nil {
		return err
	}
	where := m.servers
	if where == "" {
		where = m.instancesDir()
	}
	return files.Room(where, 0, memberDisk)
}

// checkChange comprueba que la cuenta puede dejar así la configuración de su instancia.
func (m *Manager) checkChange(ctx context.Context, owner string, t *template.Template, old, next Config) error {
	u, err := m.limited(ctx, owner)
	if u == nil || err != nil {
		return err
	}
	return checkConfig(*u, t, old, next)
}

func checkConfig(u store.User, t *template.Template, old, next Config) error {
	for _, x := range t.Variables {
		value := next.Variables[x.Key]
		if x.Trusted && !reflect.DeepEqual(value, old.Variables[x.Key]) && !isDefault(x, value) {
			return &fault.Error{Kind: fault.KindForbidden, Field: "variables." + x.Key,
				Message: fmt.Sprintf("«%s» solo lo cambia quien administra este equipo", x.Label)}
		}
	}
	ram := need(t, next)
	if old.Template != "" {
		// Lo que ya tenía de más se puede dejar igual o bajar: si no, no podría ni cambiar otra cosa.
		if before := need(t, old); ram == before || (ram > 0 && ram < before) {
			return nil
		}
	}
	switch {
	case ram == 0:
		return invalid("limits.ram_mb", "ponle un límite de memoria: tu cuenta admite hasta %d MB", u.MaxRAMMB)
	case ram <= u.MaxRAMMB:
		return nil
	}
	return &fault.Error{Kind: fault.KindConflict, Field: ramField(t),
		Message: fmt.Sprintf("necesita %d MB de memoria y tu cuenta admite hasta %d MB en total", ram, u.MaxRAMMB)}
}

func ramField(t *template.Template) string {
	if n := slices.IndexFunc(t.Variables, func(x template.Variable) bool { return x.Memory }); n >= 0 {
		return "variables." + t.Variables[n].Key
	}
	return "limits.ram_mb"
}

func isDefault(x template.Variable, value any) bool {
	return value == nil || value == "" || reflect.DeepEqual(value, x.Default)
}

// admit reserva la memoria de una instancia que se va a encender. release la devuelve. Llamar con i.mu.
func (m *Manager) admit(i *Instance) (release func(), err error) {
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	u, err := m.limited(ctx, i.owner)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return func() {}, nil
	}
	ram := need(i.tpl, i.cfg)
	m.loadMu.Lock()
	defer m.loadMu.Unlock()
	mine, all := ram, ram
	for id, l := range m.loads {
		if id == i.id {
			continue
		}
		all += l.ramMB
		if l.owner == i.owner {
			mine += l.ramMB
		}
	}
	if ram == 0 {
		return nil, conflict("este servidor no tiene límite de memoria: pónselo en sus ajustes para poder encenderlo")
	}
	if mine > u.MaxRAMMB {
		return nil, conflict("con este servidor encendido serían %d MB de memoria y tu cuenta admite %d MB en total: apaga otro o bájale la memoria", mine, u.MaxRAMMB)
	}
	if total := m.totalRAM; total > 0 && all > total*memberShare/100 {
		return nil, conflict("ahora mismo no queda memoria en este equipo para encenderlo; prueba más tarde")
	}
	m.loads[i.id] = load{i.owner, ram}
	return func() {
		m.loadMu.Lock()
		defer m.loadMu.Unlock()
		delete(m.loads, i.id)
	}, nil
}

// OwnedBy devuelve las instancias de una cuenta, por orden de creación.
func (m *Manager) OwnedBy(owner string) []*Instance {
	list := m.all()
	return slices.DeleteFunc(list, func(i *Instance) bool { return i.owner != owner })
}

// Usage es lo que ocupan las instancias de una cuenta. RAMMB es la memoria reservada si estuvieran todas encendidas.
type Usage struct{ Servers, Running, RAMMB int }

// UsageOf suma lo que ocupa una cuenta, sin decir cuáles son.
func (m *Manager) UsageOf(owner string) Usage {
	var u Usage
	for _, i := range m.OwnedBy(owner) {
		i.mu.Lock()
		u.Servers++
		if i.run != nil {
			u.Running++
		}
		if i.tpl != nil {
			u.RAMMB += need(i.tpl, i.cfg)
		}
		i.mu.Unlock()
	}
	return u
}

// StopOwned apaga las instancias de una cuenta, que tampoco se encenderán cuando alguien intente entrar.
func (m *Manager) StopOwned(owner string) {
	for _, i := range m.OwnedBy(owner) {
		_ = i.turnOff() // un conflicto solo significa que ya estaba apagada
	}
}

// DeleteOwned apaga las instancias de una cuenta y las mueve a la papelera del equipo. Si ctx vence antes de que se
// apaguen, no borra ninguna de las que faltan.
func (m *Manager) DeleteOwned(ctx context.Context, owner string) error {
	m.StopOwned(owner)
	for _, i := range m.OwnedBy(owner) {
		if err := i.waitIdle(ctx); err != nil {
			return conflict("sus servidores todavía se están apagando; vuelve a intentarlo en un momento")
		}
		if err := m.Delete(ctx, i.id); err != nil && !errors.Is(err, errNotFound) {
			return err
		}
	}
	return nil
}

func (i *Instance) waitIdle(ctx context.Context) error {
	i.mu.Lock()
	r := i.run
	i.mu.Unlock()
	if r == nil {
		return nil
	}
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

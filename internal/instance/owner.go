package instance

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/mc/java"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

// Cada instancia es de una cuenta, y todas las cuentas crean y encienden las suyas sin topes. Lo único que no puede
// quien no es dueña del equipo es lo que alcanzaría los archivos de las demás: elegir la carpeta del servidor y las
// opciones de Java. Se comprueba aquí y no en la API porque también se llega por planes, modpacks y copias.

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

// account es la cuenta dueña de una instancia; nil si no es de nadie, que solo pasa en pruebas. Falla si se está
// quitando.
func (m *Manager) account(ctx context.Context, owner string) (*store.User, error) {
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
	if u.Removing {
		return nil, conflict("la cuenta dueña de este servidor se está quitando")
	}
	return &u, nil
}

// checkNew comprueba que la cuenta puede crear esta instancia. Llamar con mu.
func (m *Manager) checkNew(ctx context.Context, owner string, t *template.Template, cfg Config, dir *string) error {
	u, err := m.account(ctx, owner)
	if u == nil || err != nil || u.Role == store.RoleOwner {
		return err
	}
	if dir != nil && strings.TrimSpace(*dir) != "" {
		return fault.Forbidden("la carpeta de un servidor solo la elige la cuenta dueña de este equipo")
	}
	return checkConfig(t, Config{}, cfg)
}

// checkChange comprueba que la cuenta puede dejar así la configuración de su instancia.
func (m *Manager) checkChange(ctx context.Context, owner string, t *template.Template, old, next Config) error {
	u, err := m.account(ctx, owner)
	if u == nil || err != nil || u.Role == store.RoleOwner {
		return err
	}
	return checkConfig(t, old, next)
}

func checkConfig(t *template.Template, old, next Config) error {
	for _, x := range t.Variables {
		value := next.Variables[x.Key]
		if x.Trusted && !reflect.DeepEqual(value, old.Variables[x.Key]) && !isDefault(x, value) {
			return &fault.Error{Kind: fault.KindForbidden, Field: "variables." + x.Key,
				Message: fmt.Sprintf("«%s» solo lo cambia la cuenta dueña de este equipo", x.Label)}
		}
	}
	return nil
}

func isDefault(x template.Variable, value any) bool {
	return value == nil || value == "" || reflect.DeepEqual(value, x.Default)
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

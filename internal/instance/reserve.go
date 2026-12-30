package instance

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/task"
	"github.com/skulls562/colmena/internal/template"
)

// EventKind es algo que le pasó a una instancia y que puede disparar una tarea programada.
type EventKind string

// Eventos.
const (
	EventReady   EventKind = "ready"
	EventStopped EventKind = "stopped"
	EventCrashed EventKind = "crashed"
	EventJoin    EventKind = "player_join"
	EventLeave   EventKind = "player_leave"
	EventLine    EventKind = "console"
	EventDeleted EventKind = "deleted"
)

// Event es un suceso de una instancia. Text ya viene sin secretos.
type Event struct {
	Instance string
	Kind     EventKind
	Player   string
	Text     string
}

// waitPoll es cada cuánto se mira si la instancia llegó a un estado.
const waitPoll = 50 * time.Millisecond

// Observe registra quién recibe los sucesos. Se le llama con la instancia bloqueada: debe
// volver enseguida y no puede llamar al Manager. Solo hay un observador.
func (m *Manager) Observe(fn func(Event)) { m.observer.Store(&fn) }

func (m *Manager) notify(e Event) {
	if fn := m.observer.Load(); fn != nil {
		(*fn)(e)
	}
}

// PublishTask enseña el avance de una tarea a quien mira la instancia.
func (m *Manager) PublishTask(id string, t task.Task) {
	if i, err := m.Get(id); err == nil {
		i.hub.PublishTask(t)
	}
}

// IDs devuelve los identificadores de todas las instancias.
func (m *Manager) IDs() []string {
	var ids []string
	for _, i := range m.all() {
		ids = append(ids, i.id)
	}
	return ids
}

// Dir devuelve la carpeta de la instancia.
func (i *Instance) Dir() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.dir
}

// Contains indica si una ruta absoluta está dentro de la carpeta de las instancias o de la propia de alguna.
//
// Compara las dos rutas ya resueltas (enlaces, uniones y nombres cortos 8.3 de Windows como
// «RUNNER~1»): si no, una ruta resuelta no coincide con la carpeta tal como se configuró y una
// carpeta dentro de las instancias pasaría por fuera.
func (m *Manager) Contains(path string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	path = resolved(path)
	return within(resolved(m.instancesDir()), path) || (m.servers != "" && within(resolved(m.servers), path)) ||
		slices.ContainsFunc(m.claimed(""), func(dir string) bool { return within(resolved(dir), path) })
}

// within indica si path es dir o está dentro. Las dos, ya resueltas.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// resolved devuelve la ruta limpia con los enlaces y nombres cortos resueltos. Si la ruta aún no
// existe, resuelve su ancestro existente más profundo y le añade los componentes que faltan: así
// una carpeta nueva queda en la misma forma que la raíz ya resuelta.
func resolved(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for cur := path; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return path
		}
		rest = append(rest, filepath.Base(cur))
		cur = parent
	}
}

// Template devuelve la plantilla con la que está funcionando.
func (i *Instance) Template() *template.Template {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.tpl
}

// ProviderParams devuelve los datos que su plantilla le da al proveedor, ya rellenos.
func (i *Instance) ProviderParams() (map[string]string, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	step, ok := i.tpl.Provider()
	if !ok {
		return nil, conflict("esta instancia no usa ningún proveedor")
	}
	return i.tpl.ExpandParams(step, i.context())
}

// Location devuelve la zona horaria de sus tareas programadas.
func (i *Instance) Location() *time.Location {
	i.mu.Lock()
	defer i.mu.Unlock()
	loc, err := loadZone(i.cfg.Timezone)
	if err != nil {
		return time.Local
	}
	return loc
}

// Orphan indica que falta su plantilla: Redact no sabe entonces qué valores tapar.
func (i *Instance) Orphan() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.orphan
}

// HasSecrets indica si puede tener algún valor secreto, que puede acabar en sus archivos.
func (i *Instance) HasSecrets() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	// Lo que instala un proveedor crea sus propias claves, como la de server.properties.
	_, provided := i.tpl.Provider()
	return i.orphan || provided || len(i.tpl.SecretValues(i.cfg.Variables)) > 0
}

// Online indica si hay un proceso en marcha.
func (i *Instance) Online() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.run != nil
}

func (i *Instance) reservedLocked() error {
	if i.exclusive != "" {
		return conflict("%s", i.exclusive)
	}
	if i.writers > 0 {
		return conflict("hay una operación con sus archivos en marcha; espera a que termine")
	}
	return nil
}

// Use avisa de que se van a tocar los archivos de la instancia. Mientras no se llame a
// release no se puede borrar, reinstalar ni restaurar.
func (i *Instance) Use() (release func(), err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.deleted {
		return nil, errNotFound
	}
	if i.exclusive != "" {
		return nil, conflict("%s", i.exclusive)
	}
	i.writers++
	return sync.OnceFunc(func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.writers--
	}), nil
}

// Seize reserva la instancia entera: nadie puede encenderla ni tocar sus archivos hasta
// release. No la apaga; ver Drain.
func (i *Instance) Seize(reason string) (release func(), err error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.deleted {
		return nil, errNotFound
	}
	if i.cfg.Install.Status == InstallInstalling || i.cfg.Install.Status == InstallPending {
		return nil, conflict("espera a que termine la instalación")
	}
	if err := i.reservedLocked(); err != nil {
		return nil, err
	}
	i.seizeGen++
	gen := i.seizeGen
	i.exclusive = reason
	return sync.OnceFunc(func() {
		i.mu.Lock()
		defer i.mu.Unlock()
		if i.seizeGen == gen {
			i.exclusive = ""
		}
	}), nil
}

// Block impide encender la instancia y tocar sus archivos hasta que se reinicie Colmena.
func (i *Instance) Block(reason string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.seizeGen++
	i.exclusive = reason
}

// Drain apaga la instancia si hace falta y espera a que no quede proceso.
func (i *Instance) Drain(ctx context.Context) error {
	i.mu.Lock()
	idle := i.idle()
	var err error
	if !idle {
		err = i.requestStopLocked(false)
	}
	i.mu.Unlock()
	if err != nil || idle {
		return err
	}
	return i.await(ctx, func() (bool, error) { return i.idle(), nil })
}

// AwaitReady espera a que termine de encender. Falla si se cae antes.
func (i *Instance) AwaitReady(ctx context.Context) error {
	return i.await(ctx, func() (bool, error) {
		switch i.state {
		case StateRunning:
			return true, nil
		case StateCrashed, StateStopped:
			if i.asking || i.refused != nil {
				return false, i.refused
			}
			return false, conflict("la instancia no llegó a encenderse")
		}
		return false, nil
	})
}

// await repite cond, con la instancia bloqueada, hasta que se cumpla o venza ctx.
func (i *Instance) await(ctx context.Context, cond func() (bool, error)) error {
	tick := time.NewTicker(waitPoll)
	defer tick.Stop()
	for {
		i.mu.Lock()
		done, err := cond()
		if i.deleted {
			done, err = false, errNotFound
		}
		i.mu.Unlock()
		if done || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

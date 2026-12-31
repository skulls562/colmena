package instance

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/install"
	"github.com/skulls562/colmena/internal/isolate"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/template"
)

const (
	idLength     = 10
	consoleLines = 2000
	storeTimeout = 10 * time.Second
	renameWait   = 3 * time.Second
	dirPerm      = 0o750
)

// Options configura el gestor.
type Options struct {
	Store     *store.Store
	Catalog   *template.Catalog
	Isolator  isolate.Isolator
	Installer *install.Installer
	Log       *slog.Logger
	// DataDir contiene instances/ y trash/.
	DataDir string
	// Exe es la ruta de este ejecutable, para {{sys.colmena}}.
	Exe string
	// ReservedPorts no se pueden asignar (el de la propia interfaz).
	ReservedPorts []int

	// Intervalos; cero usa los normales. Second es la unidad de los tiempos de las
	// plantillas y solo se cambia en pruebas.
	SampleEvery, StoreEvery, Second time.Duration
	// Doors abre el paso de los jugadores a una instancia que admite portería y se está encendiendo;
	// release lo cierra al apagarse. Se le llama con la instancia bloqueada: no puede llamar al
	// Manager ni esperar a nadie. Sin él, una instancia con portería no se enciende.
	Doors func(Door) (release func(), err error)
	// Sleepers atiende el puerto de una instancia apagada que se enciende al entrar, con las mismas
	// reglas que Doors. Sin él no se puede elegir.
	Sleepers func(Door, Waker) (release func(), err error)
	// AfterFunc programa los reintentos; nil usa time.AfterFunc. Se le llama con la instancia
	// bloqueada: no puede ejecutar la función en ese momento.
	AfterFunc func(time.Duration, func()) Timer
	// Places son las reglas del sistema para las carpetas que elige la dueña del equipo; nil si no se puede elegir.
	Places Places
}

// Timer es un temporizador que se puede cancelar.
type Timer interface{ Stop() bool }

// Manager es el conjunto de instancias. Orden de bloqueo: Manager.mu, Instance.mu.
type Manager struct {
	opts     Options
	log      *slog.Logger
	totalRAM int
	closing  atomic.Bool
	running  sync.WaitGroup // procesos y tareas de instancias
	ctx      context.Context
	cancel   context.CancelFunc

	observer atomic.Pointer[func(Event)]
	keeper   atomic.Pointer[Keeper]

	mu        sync.RWMutex
	instances map[string]*Instance
	servers   string // carpeta elegida para los servidores nuevos; vacía, la de datos
}

// NewManager carga las instancias guardadas. Llama a Boot para ponerlas en marcha.
func NewManager(ctx context.Context, opts Options) (*Manager, error) {
	opts.SampleEvery = cmp.Or(opts.SampleEvery, 2*time.Second)
	opts.StoreEvery = cmp.Or(opts.StoreEvery, time.Minute)
	opts.Second = cmp.Or(opts.Second, time.Second)
	if opts.AfterFunc == nil {
		opts.AfterFunc = func(d time.Duration, fn func()) Timer { return time.AfterFunc(d, fn) }
	}
	m := &Manager{opts: opts, log: opts.Log, totalRAM: isolate.TotalRAMMB(), instances: map[string]*Instance{}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	for _, dir := range []string{m.instancesDir(), m.trashDir()} {
		if err := os.MkdirAll(dir, dirPerm); err != nil {
			return nil, fmt.Errorf("crear la carpeta de datos: %w", err)
		}
	}
	if err := m.loadServersDir(ctx); err != nil {
		return nil, err
	}
	records, err := opts.Store.Instances(ctx)
	if err != nil {
		return nil, fmt.Errorf("leer las instancias: %w", err)
	}
	for _, r := range records {
		var cfg Config
		if err := json.Unmarshal(r.Config, &cfg); err != nil {
			return nil, fmt.Errorf("la instancia %s está dañada: %w", r.ID, err)
		}
		m.instances[r.ID] = m.newInstance(r.ID, r.Owner, cfg, r.CreatedAt, r.UpdatedAt)
	}
	return m, nil
}

func (m *Manager) instancesDir() string { return filepath.Join(m.opts.DataDir, "instances") }
func (m *Manager) trashDir() string     { return filepath.Join(m.opts.DataDir, "trash") }

func (m *Manager) newInstance(id, owner string, cfg Config, created, updated time.Time) *Instance {
	i := &Instance{
		id: id, owner: owner, dir: cmp.Or(cfg.Dir, m.ownDir(id)), createdAt: created, updatedAt: updated, m: m,
		hub: console.NewHub(consoleLines, string(StateStopped)), cfg: cfg, state: StateStopped,
	}
	if i.cfg.Tags == nil {
		i.cfg.Tags = []string{}
	}
	t, ok := m.opts.Catalog.Get(cfg.Template)
	i.setTemplate(t, ok)
	return i
}

// Boot reanuda instalaciones a medias y enciende las instancias con arranque automático.
func (m *Manager) Boot() {
	m.finishMoves()
	for _, i := range m.all() {
		v := i.View()
		switch {
		case v.Install.Status == InstallPending || v.Install.Status == InstallInstalling:
			m.beginInstall(i)
		case v.Autostart && v.Install.Status == InstallReady:
			if err := i.start(true); err != nil {
				m.log.Warn("arranque automático fallido", "instance", i.id, "error", err)
			}
		default:
			i.mu.Lock()
			i.resleep()
			i.mu.Unlock()
		}
	}
}

func (m *Manager) all() []*Instance {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := slices.Collect(maps.Values(m.instances))
	slices.SortFunc(list, func(a, b *Instance) int {
		return cmp.Or(a.createdAt.Compare(b.createdAt), cmp.Compare(a.id, b.id))
	})
	return list
}

// List devuelve todas las instancias por orden de creación.
func (m *Manager) List() []View {
	views := []View{}
	for _, i := range m.all() {
		views = append(views, i.View())
	}
	return views
}

// Get busca una instancia.
func (m *Manager) Get(id string) (*Instance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	i, ok := m.instances[id]
	if !ok {
		return nil, errNotFound
	}
	return i, nil
}

// Name es el nombre que le puso el usuario a una instancia.
func (m *Manager) Name(id string) (string, error) {
	i, err := m.Get(id)
	if err != nil {
		return "", err
	}
	return i.View().Name, nil
}

func newID() string { return strings.ToLower(rand.Text()[:idLength]) }

// Create valida, guarda e instala (en segundo plano) una instancia nueva.
func (m *Manager) Create(ctx context.Context, in Input) (View, error) {
	if m.closing.Load() {
		return View{}, conflict("Colmena se está cerrando")
	}
	if in.Name == nil {
		return View{}, invalid("name", "el nombre es obligatorio")
	}
	if in.Template == nil {
		return View{}, invalid("template", "la plantilla es obligatoria")
	}
	t, ok := m.opts.Catalog.Get(*in.Template)
	if !ok {
		return View{}, invalid("template", "no existe esa plantilla")
	}
	if !t.Supported() {
		return View{}, invalid("template", "esta plantilla no funciona en este sistema operativo")
	}
	base := Config{
		Template: t.ID, TemplateVersion: t.Version, Limits: t.Limits, Restart: t.Restart,
		Tags: []string{}, Install: Install{Status: InstallPending},
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.apply(base, t, in, "", in.Owner)
	if err != nil {
		return View{}, err
	}
	i, _, err := m.settle(ctx, in.Owner, cfg, in.Dir)
	if err != nil {
		return View{}, err
	}
	m.instances[i.id] = i
	m.beginInstall(i)
	return i.View(), nil
}

// apply devuelve una configuración nueva con los cambios pedidos ya validados.
// Llamar con mu, porque reparte puertos entre instancias. self es la instancia que cambia y owner, su dueño.
func (m *Manager) apply(cfg Config, t *template.Template, in Input, self, owner string) (Config, error) {
	var err error
	if in.Name != nil {
		if cfg.Name, err = cleanName(*in.Name); err != nil {
			return Config{}, err
		}
	}
	if in.Tags != nil {
		if cfg.Tags, err = cleanTags(*in.Tags); err != nil {
			return Config{}, err
		}
	}
	if in.Autostart != nil {
		cfg.Autostart = *in.Autostart
	}
	if in.Timezone != nil {
		if _, err := loadZone(*in.Timezone); err != nil {
			return Config{}, err
		}
		cfg.Timezone = *in.Timezone
	}
	if in.Limits != nil {
		if err := in.Limits.Validate(); err != nil {
			return Config{}, invalid("limits", "%v", err)
		}
		cfg.Limits = *in.Limits
	}
	if in.Restart != nil {
		r := *in.Restart
		r.MaxAttempts = cmp.Or(r.MaxAttempts, t.Restart.MaxAttempts)
		r.DelayS = cmp.Or(r.DelayS, t.Restart.DelayS)
		if err := r.Validate(); err != nil {
			return Config{}, invalid("restart", "%v", err)
		}
		cfg.Restart = r
	}
	if cfg.Variables, err = mergeVariables(t, cfg.Variables, in.Variables); err != nil {
		return Config{}, err
	}
	if cfg.Ports, err = m.assignPorts(t, cfg, in.Ports, self, owner); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// mergeVariables aplica los cambios; un valor null vuelve al de la plantilla.
func mergeVariables(t *template.Template, current, changes map[string]any) (map[string]any, error) {
	merged := make(map[string]any, len(current)+len(changes))
	maps.Copy(merged, current)
	for key, value := range changes {
		if value == nil {
			delete(merged, key)
			if _, ok := t.Variable(key); ok {
				continue
			}
		}
		merged[key] = value
	}
	resolved, err := t.ResolveVariables(merged)
	var fe *template.FieldError
	if errors.As(err, &fe) {
		return nil, invalid(fe.Field, "%s", fe.Message)
	}
	return resolved, err
}

// portUse es un puerto ya ocupado, con su protocolo.
type portUse struct {
	port     int
	protocol string
	who      string // vacío: algo de otra cuenta, que no se nombra
}

func (u portUse) message(port int) string {
	if u.who == "" {
		return fmt.Sprintf("el puerto %d ya está ocupado en este equipo", port)
	}
	return fmt.Sprintf("el puerto %d ya lo usa %s", port, u.who)
}

func (u portUse) clashes(port int, protocol string) bool {
	return u.port == port && (u.protocol == protocol || u.protocol == template.ProtocolBoth || protocol == template.ProtocolBoth)
}

// assignPorts valida los puertos pedidos y busca uno libre para los que faltan.
func (m *Manager) assignPorts(t *template.Template, cfg Config, changes map[string]int, self, owner string) (map[string]int, error) {
	current := cfg.Ports
	for key := range changes {
		if _, ok := t.Port(key); !ok {
			return nil, invalid("ports."+key, "esta plantilla no tiene ese puerto")
		}
	}
	used := m.usedPorts(self, owner)
	if cfg.Gate.On {
		used = append(used, portUse{cfg.Gate.Port, template.ProtocolTCP, "la portería de esta instancia"})
	}
	find := func(port int, protocol string) (portUse, bool) {
		n := slices.IndexFunc(used, func(u portUse) bool { return u.clashes(port, protocol) })
		if n < 0 {
			return portUse{}, false
		}
		return used[n], true
	}
	out := make(map[string]int, len(t.Ports))
	var missing []template.Port
	// Primero los elegidos; así los automáticos no les quitan el sitio.
	for _, p := range t.Ports {
		port, asked := changes[p.Key]
		if !asked {
			if port = current[p.Key]; port == 0 {
				missing = append(missing, p)
				continue
			}
		}
		if port < template.MinPort || port > template.MaxPort {
			return nil, invalid("ports."+p.Key, "el puerto debe estar entre %d y %d", template.MinPort, template.MaxPort)
		}
		if other, busy := find(port, p.Protocol); busy {
			return nil, &fault.Error{Kind: fault.KindConflict, Field: "ports." + p.Key, Message: other.message(port)}
		}
		out[p.Key] = port
		used = append(used, portUse{port, p.Protocol, "otro puerto de esta instancia"})
	}
	for _, p := range missing {
		port := p.Default
		for tries := 0; ; tries++ {
			if _, busy := find(port, p.Protocol); !busy {
				break
			}
			if port++; tries >= portSearch || port > template.MaxPort {
				return nil, &fault.Error{Kind: fault.KindConflict, Field: "ports." + p.Key, Message: "no hay puertos libres cerca del habitual; elige uno"}
			}
		}
		out[p.Key] = port
		used = append(used, portUse{port, p.Protocol, "otro puerto de esta instancia"})
	}
	return out, nil
}

// usedPorts son los puertos de Colmena y los de todas las instancias menos except. Solo se nombran las de owner.
func (m *Manager) usedPorts(except, owner string) []portUse {
	var used []portUse
	for _, port := range m.opts.ReservedPorts {
		used = append(used, portUse{port, template.ProtocolTCP, "Colmena"})
	}
	for id, i := range m.instances {
		if id == except {
			continue
		}
		v, name, gate := i.View(), "", ""
		if i.owner == owner {
			name, gate = "«"+v.Name+"»", "la portería de «"+v.Name+"»"
		}
		for _, p := range v.Ports {
			used = append(used, portUse{p.Port, p.Protocol, name})
		}
		if g := i.Gate(); g.On {
			used = append(used, portUse{g.Port, template.ProtocolTCP, gate})
		}
	}
	return used
}

// save guarda la configuración. El dueño solo cuenta la primera vez.
func (m *Manager) save(ctx context.Context, i *Instance, cfg Config, updated time.Time) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := m.opts.Store.SaveInstance(ctx, store.InstanceRecord{ID: i.id, Owner: i.owner, Config: data, CreatedAt: i.createdAt, UpdatedAt: updated}); err != nil {
		return fmt.Errorf("guardar la instancia: %w", err)
	}
	return nil
}

// Update cambia la configuración de una instancia.
func (m *Manager) Update(ctx context.Context, id string, in Input) (View, error) {
	if in.Template != nil {
		return View{}, invalid("template", "la plantilla no se puede cambiar")
	}
	if in.Dir != nil {
		return View{}, invalid("dir", "para cambiar la carpeta hay que mover la instancia")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	if !ok {
		return View{}, errNotFound
	}
	if err := m.update(ctx, i, in); err != nil {
		return View{}, err
	}
	return i.View(), nil
}

func (m *Manager) update(ctx context.Context, i *Instance, in Input) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	t, ok := m.opts.Catalog.Get(i.cfg.Template)
	if !ok {
		return conflict("%s", i.broken)
	}
	if in.needsStopped() {
		if !i.idle() {
			return conflict("apaga la instancia para cambiar variables, puertos o límites")
		}
		if i.cfg.Install.Status == InstallInstalling {
			return conflict("espera a que termine la instalación")
		}
	}
	cfg, err := m.apply(i.cfg, t, in, i.id, i.owner)
	if err != nil {
		return err
	}
	if in.needsStopped() {
		if err := m.checkChange(ctx, i.owner, t, i.cfg, cfg); err != nil {
			return err
		}
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := m.save(ctx, i, cfg, now); err != nil {
		return err
	}
	i.cfg, i.updatedAt = cfg, now
	i.setTemplate(t, true)
	i.resleep()
	return nil
}

// Delete quita una instancia apagada y mueve su carpeta a la papelera.
func (m *Manager) Delete(ctx context.Context, id string) error {
	_, err := m.discard(ctx, id)
	return err
}

// discard es Delete y además dice dónde quedó su carpeta.
func (m *Manager) discard(ctx context.Context, id string) (string, error) {
	return m.discardInstance(ctx, id, false)
}

// discardInstance es discard; con held, quien llama ya reservó la instancia.
func (m *Manager) discardInstance(ctx context.Context, id string, held bool) (trash string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	if !ok {
		return "", errNotFound
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.idle() {
		return "", conflict("apaga la instancia antes de borrarla")
	}
	if i.cfg.Install.Status == InstallInstalling {
		return "", conflict("espera a que termine la instalación")
	}
	if held {
		if i.exclusive == "" {
			return "", errors.New("borrar sin haber reservado la instancia")
		}
		if i.writers > 0 {
			return "", conflict("hay una operación con sus archivos en marcha; espera a que termine")
		}
	} else if err := i.reservedLocked(); err != nil {
		return "", err
	}
	i.unsleep()
	moved := false
	bin, err := m.trashFor(i)
	if err == nil {
		trash = filepath.Join(bin, fmt.Sprintf("%s-%d", id, time.Now().UnixMilli()))
		moved, err = moveDir(i.dir, trash)
	}
	if err != nil {
		i.resleep()
		m.log.Error("mover a la papelera", "instance", id, "error", err)
		return "", conflict("no se pudo mover la carpeta a la papelera; cierra los programas que la estén usando")
	}
	if err := m.opts.Store.DeleteInstance(ctx, id); err != nil {
		if moved {
			err = errors.Join(err, os.Rename(trash, i.dir))
		}
		i.resleep()
		return "", fmt.Errorf("borrar la instancia: %w", err)
	}
	if old := i.cfg.Move.Old; old != "" {
		if err := m.sweep(old, id); err != nil {
			m.log.Warn("borrar la carpeta de antes de una mudanza", "instance", id, "folder", old, "error", err)
		}
	}
	i.deleted = true
	delete(m.instances, id)
	i.hub.Close()
	m.notify(Event{Instance: id, Kind: EventDeleted})
	return trash, nil
}

// moveDir renombra una carpeta. Insiste un poco: en Windows un antivirus puede tener
// un archivo abierto durante un instante. moved es false si la carpeta ya no existía.
func moveDir(from, to string) (moved bool, err error) {
	for deadline := time.Now().Add(renameWait); ; time.Sleep(100 * time.Millisecond) {
		err = os.Rename(from, to)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if time.Now().After(deadline) {
			return false, err
		}
	}
}

// Start enciende una instancia.
func (m *Manager) Start(id string) (View, error) {
	return m.act(id, func(i *Instance) error { return i.start(true) })
}

// Stop la apaga de forma limpia; si no responde a tiempo, la fuerza.
func (m *Manager) Stop(id string) (View, error) {
	return m.act(id, (*Instance).turnOff)
}

// Restart la apaga y la vuelve a encender (o la enciende si estaba apagada).
func (m *Manager) Restart(id string) (View, error) { return m.act(id, (*Instance).restart) }

// Kill fuerza el cierre del árbol de procesos.
func (m *Manager) Kill(id string) (View, error) { return m.act(id, (*Instance).kill) }

// Command envía una línea a la consola del juego.
func (m *Manager) Command(id, text string) error {
	_, err := m.act(id, func(i *Instance) error { return i.command(text) })
	return err
}

// Reinstall repite una instalación que falló o vuelve a ejecutarla con la instancia apagada.
func (m *Manager) Reinstall(id string) (View, error) {
	return m.act(id, func(i *Instance) error {
		i.mu.Lock()
		defer i.mu.Unlock()
		switch {
		case i.deleted:
			return errNotFound
		case m.closing.Load():
			return conflict("Colmena se está cerrando")
		case !i.idle():
			return conflict("apaga la instancia antes de reinstalar")
		case i.cfg.Install.Status == InstallInstalling || i.cfg.Install.Status == InstallPending:
			return conflict("ya se está instalando")
		case i.broken != "":
			return conflict("%s", i.broken)
		}
		if err := cmp.Or(i.reservedLocked(), i.reachable()); err != nil {
			return err
		}
		i.cfg.Install = Install{Status: InstallPending}
		i.unsleep()
		m.beginInstall(i)
		return nil
	})
}

func (m *Manager) act(id string, fn func(*Instance) error) (View, error) {
	i, err := m.Get(id)
	if err != nil {
		return View{}, err
	}
	if err := fn(i); err != nil {
		return View{}, err
	}
	return i.View(), nil
}

// beginInstall instala en segundo plano. No necesita bloqueos.
func (m *Manager) beginInstall(i *Instance) {
	m.running.Go(func() {
		if !i.setInstall(Install{Status: InstallInstalling}) {
			return
		}
		i.mu.Lock()
		dir, tpl, ctx, broken, brokenCode, brokenParams, err := i.dir, i.tpl, i.context(), i.broken, i.brokenCode, maps.Clone(i.brokenParams), i.reachable()
		i.mu.Unlock()
		var errCode string
		var errParams map[string]string
		if broken != "" {
			err, errCode, errParams = errors.New(broken), brokenCode, brokenParams
		}
		if err == nil {
			err = m.opts.Installer.Run(m.ctx, dir, tpl, ctx, func(step string) {
				i.system(step)
				i.setInstall(Install{Status: InstallInstalling, Step: step})
			})
		}
		if m.ctx.Err() != nil {
			return // Colmena se cierra: la instalación se reanuda en el próximo arranque
		}
		if err != nil {
			message := i.Redact(err.Error())
			i.system("La instalación falló: " + message)
			i.setInstall(Install{Status: InstallFailed, Error: message, ErrorCode: errCode, ErrorParams: errParams})
			return
		}
		i.system("Instalación terminada")
		i.setInstall(Install{Status: InstallReady})
	})
}

// setInstall guarda el avance de la instalación. Devuelve false si la instancia se borró.
func (i *Instance) setInstall(s Install) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.deleted {
		return false
	}
	i.cfg.Install = s
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := i.m.save(ctx, i, i.cfg, i.updatedAt); err != nil {
		i.m.log.Error("guardar el avance de la instalación", "instance", i.id, "error", err)
	}
	i.resleep()
	return true
}

func (m *Manager) saveMetric(id string, p store.MetricPoint) {
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := m.opts.Store.AddMetric(ctx, id, p); err != nil {
		m.log.Error("guardar métricas", "instance", id, "error", err)
	}
}

// Shutdown apaga todas las instancias de forma limpia. Si ctx vence, las fuerza.
func (m *Manager) Shutdown(ctx context.Context) {
	m.closing.Store(true)
	m.cancel()
	for _, i := range m.all() {
		i.mu.Lock()
		i.unsleep()
		i.mu.Unlock()
		_ = i.requestStop(false) // un conflicto solo significa que ya estaba apagada
	}
	done := make(chan struct{})
	go func() { m.running.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-ctx.Done():
	}
	m.log.Warn("se agotó el tiempo de cierre; se fuerzan las instancias que quedan")
	for _, i := range m.all() {
		_ = i.kill()
	}
	<-done
}

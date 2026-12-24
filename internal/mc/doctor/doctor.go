// Package doctor vigila los servidores de Minecraft: lee su consola, sus informes de fallo y su
// registro, y los convierte en incidentes agrupados, explicados en español y con arreglos
// propuestos del catálogo cerrado de acciones. Nunca aplica un arreglo por su cuenta.
//
// Lo único automático es volver a encender un servidor caído, y solo si la persona lo activó,
// solo si Colmena vio que la instancia cayó (su estado, nunca lo que diga la consola) y con un tope
// de intentos.
//
// La consola es entrada no confiable: los jugadores escriben en ella. Por eso el chat y las órdenes
// no se analizan, las reglas van pegadas al principio del mensaje que escribe el servidor y un
// nombre de plugin o de mod solo se usa si tiene forma de nombre (ver rules.go).
package doctor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/console"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/mc/players"
	"github.com/skulls562/colmena/internal/template"
)

// Instance es lo que el doctor necesita de una instancia; *instance.Instance lo cumple.
type Instance interface {
	ID() string
	Dir() string
	Subscribe(backlog int) ([]console.Event, *console.Subscription)
	View() instance.View
	Template() *template.Template
	ProviderParams() (map[string]string, error)
}

// Host es el conjunto de instancias.
type Host interface {
	IDs() []string
	Get(id string) (Instance, error)
	// Start enciende una instancia.
	Start(id string) error
}

// Sink recibe lo que pasa con los jugadores. players.Tracker lo cumple.
type Sink interface {
	Observe(instance string, at time.Time, f console.Facts)
	Closed(instance string, at time.Time)
}

// ErrNoIncident indica que el incidente ya no existe.
var ErrNoIncident = errors.New("ese aviso ya no existe")

// Options configura el doctor.
type Options struct {
	Host     Host
	Settings players.Settings
	Sinks    []Sink
	Log      *slog.Logger
	// Audit anota lo que hace el doctor por su cuenta (encender una instancia caída).
	Audit func(user, action, target, detail string, err error)
	Now   func() time.Time
	// HostRAMMB dice cuánta RAM tiene el equipo; nil no lo sabe.
	HostRAMMB func() int

	// Intervalos; cero usa los normales y solo se cambian en pruebas.
	Discover, Poll, RestartDelay time.Duration
	// MaxRestarts es cuántas veces se vuelve a encender un servidor caído dentro de RestartWindow.
	MaxRestarts   int
	RestartWindow time.Duration
}

const (
	defaultDiscover = 2 * time.Second
	defaultPoll     = 5 * time.Second
	// defaultRestartDelay deja tiempo a que la política de reintentos de la propia instancia actúe antes.
	defaultRestartDelay = 20 * time.Second
	defaultMaxRestarts  = 3
	defaultWindow       = 30 * time.Minute
	backlog             = 2000
)

// Doctor vigila todas las instancias de Minecraft.
type Doctor struct {
	opts Options
	log  *slog.Logger

	mu        sync.Mutex
	watchers  map[string]*watcher
	explainer Explainer
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// New crea el doctor. Hasta que se llame a Start no vigila nada.
func New(o Options) *Doctor {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Audit == nil {
		o.Audit = func(string, string, string, string, error) {}
	}
	set := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	set(&o.Discover, defaultDiscover)
	set(&o.Poll, defaultPoll)
	set(&o.RestartDelay, defaultRestartDelay)
	set(&o.RestartWindow, defaultWindow)
	if o.MaxRestarts == 0 {
		o.MaxRestarts = defaultMaxRestarts
	}
	return &Doctor{opts: o, log: o.Log, watchers: map[string]*watcher{}}
}

// SetExplainer enchufa el asistente de IA (M5). Hasta entonces no hay ninguno.
func (d *Doctor) SetExplainer(e Explainer) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.explainer = e
}

// Start empieza a vigilar en segundo plano hasta que ctx termine o se llame a Stop.
func (d *Doctor) Start(ctx context.Context) {
	d.mu.Lock()
	if d.cancel != nil {
		d.mu.Unlock()
		return
	}
	d.ctx, d.cancel = context.WithCancel(ctx)
	run := d.ctx
	d.mu.Unlock()
	d.wg.Go(func() {
		tick := time.NewTicker(d.opts.Discover)
		defer tick.Stop()
		for {
			d.discover(run)
			select {
			case <-run.Done():
				return
			case <-tick.C:
			}
		}
	})
}

// Stop deja de vigilar y espera a que terminen todas las tareas del doctor.
func (d *Doctor) Stop() {
	d.mu.Lock()
	cancel := d.cancel
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	d.wg.Wait()
}

// discover empieza a vigilar las instancias de Minecraft que todavía no se vigilan.
func (d *Doctor) discover(ctx context.Context) {
	for _, id := range d.opts.Host.IDs() {
		d.mu.Lock()
		_, watching := d.watchers[id]
		d.mu.Unlock()
		if watching {
			continue
		}
		inst, err := d.opts.Host.Get(id)
		if err != nil {
			continue
		}
		if step, ok := inst.Template().Provider(); !ok || step.Name != template.MinecraftServer {
			continue
		}
		w := newWatcher(d, inst)
		d.mu.Lock()
		d.watchers[id] = w
		d.mu.Unlock()
		d.wg.Go(func() { w.run(ctx) })
	}
}

// context es el de la vigilancia; antes de Start, uno que nunca termina.
func (d *Doctor) context() context.Context {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx == nil {
		return context.Background()
	}
	return d.ctx
}

func (d *Doctor) forget(id string, w *watcher) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.watchers[id] == w {
		delete(d.watchers, id)
	}
}

func (d *Doctor) watcher(id string) *watcher {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.watchers[id]
}

// Incidents devuelve los incidentes de una instancia, los más graves y recientes primero. Sin
// vigilancia todavía (acaba de crearse), una lista vacía.
func (d *Doctor) Incidents(id string) []Incident {
	w := d.watcher(id)
	if w == nil {
		return []Incident{}
	}
	return w.snapshot()
}

// Dismiss descarta un incidente: vuelve a salir solo si pasa otra vez.
func (d *Doctor) Dismiss(ctx context.Context, id, incident string) error {
	w := d.watcher(id)
	if w == nil {
		return ErrNoIncident
	}
	return w.dismiss(ctx, incident)
}

// Evidence prepara un incidente para el asistente de IA (M5): sus líneas de ejemplo y qué servidor es.
func (d *Doctor) Evidence(id, incident string) (Evidence, error) {
	w := d.watcher(id)
	if w == nil {
		return Evidence{}, ErrNoIncident
	}
	return w.evidence(incident)
}

// Explain pide al asistente de IA (M5) que explique un incidente y guarda lo que diga con él. Sus
// arreglos pasan otra vez por el catálogo. Sin asistente enchufado da un error de «no disponible».
func (d *Doctor) Explain(ctx context.Context, id, incident string) (Explanation, error) {
	d.mu.Lock()
	e := d.explainer
	d.mu.Unlock()
	if e == nil {
		return Explanation{}, fault.Unavailable("el asistente todavía no está disponible")
	}
	ev, err := d.Evidence(id, incident)
	if err != nil {
		return Explanation{}, err
	}
	x, err := e.Explain(ctx, ev)
	if err != nil {
		return Explanation{}, err
	}
	return d.keep(id, incident, x)
}

// keep guarda una explicación junto a su incidente.
func (d *Doctor) keep(id, incident string, x Explanation) (Explanation, error) {
	w := d.watcher(id)
	if w == nil {
		return Explanation{}, ErrNoIncident
	}
	env := w.fixEnv()
	x = x.checked(env)
	w.mu.Lock()
	defer w.mu.Unlock()
	if r := w.book.recs[incident]; r != nil { // pudo arreglarse mientras tanto
		r.explanation = &x
	}
	return x, nil
}

// fromManager adapta el gestor de instancias de Colmena.
type fromManager struct{ m *instance.Manager }

// FromManager adapta el gestor de instancias de Colmena a Host.
func FromManager(m *instance.Manager) Host { return fromManager{m} }

func (h fromManager) IDs() []string { return h.m.IDs() }

func (h fromManager) Get(id string) (Instance, error) {
	i, err := h.m.Get(id)
	if err != nil {
		return nil, err
	}
	return i, nil
}

func (h fromManager) Start(id string) error {
	_, err := h.m.Start(id)
	return err
}

// Watching indica si ya se está leyendo la consola de una instancia. Una recién creada tarda un momento.
func (d *Doctor) Watching(id string) bool {
	w := d.watcher(id)
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ready
}

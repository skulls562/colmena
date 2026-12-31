package tandem

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/backup"
	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/instance"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// Cloud abre la nube cifrada de una cuenta (cloud.Service).
type Cloud interface {
	Open(ctx context.Context, user string) (cloud.Remote, error)
	Explain(ctx context.Context, err error) error
}

// Options configura el servicio.
type Options struct {
	Store   *store.Store
	Manager *instance.Manager
	Backups *backup.Service
	Tasks   *task.Runner
	Cloud   Cloud
	Sealer  Sealer
	Log     *slog.Logger
	// Dir es la carpeta de trabajo, dentro de la de datos.
	Dir string
	// Device es el nombre de este equipo mientras la persona no le ponga otro.
	Device string
	// Audit anota lo que pasa sin una petición delante.
	Audit func(user, action, target, detail string, err error)
	// Ready deja listo para encender en este equipo un servidor que pudo venir de otro con otro sistema. La instancia está
	// reservada y se llama antes de cada encendido que pide el turno. Puede ser nil.
	Ready func(ctx context.Context, i *instance.Instance, step func(string)) error
	// Detach separa una copia aparte de su original (puertos fijos y demás). Puede ser nil.
	Detach func(i *instance.Instance) error
	// Farewell avisa a quien juega de que el servidor se apaga porque sigue en otro equipo. Puede ser nil.
	Farewell func(ctx context.Context, id string)
	// Refuse dice por qué un servidor no se puede sincronizar, por ejemplo porque está prestado a otra persona. Se llama con
	// el servicio bloqueado. Puede ser nil.
	Refuse func(id string) error

	// Now y Wait solo se cambian en las pruebas.
	Now  func() time.Time
	Wait func(ctx context.Context, d time.Duration) error
}

// link es lo que este equipo sabe de un servidor que sincroniza. Se guarda antes de cada paso que otro equipo pueda ver.
type link struct {
	// Server es su nombre en la nube, igual en todos los equipos.
	Server string `json:"server"`
	// Held es el turno que tiene este equipo. Trying, uno que pidió y no sabe si consiguió: hay que soltarlo.
	Held   *claim `json:"held,omitempty"`
	Trying *claim `json:"trying,omitempty"`
	// Behind indica que tiene el turno pero todavía no puso en la carpeta lo último de la nube: ni se enciende ni se sube.
	Behind bool `json:"behind,omitempty"`
	// Freeing es el turno que está soltando: desde que se apunta ya no se puede usar.
	Freeing *freed `json:"freeing,omitempty"`
	// Seen es la época más alta vista. La nube no puede enseñar una menor sin que le falte algo.
	Seen int `json:"seen"`
	// Tried es la época más alta que pidió este equipo, la consiguiera o no. La siguiente va por encima: con la misma, una toma
	// suya ya suelta que la nube tardó en enseñar taparía a la que vale, y otro equipo creería que está libre.
	Tried int `json:"tried,omitempty"`
	// Loose indica que se encendió sin Internet y sin el turno, porque la persona lo confirmó.
	Loose bool `json:"loose,omitempty"`
	// Evicted indica que otro equipo tomó el turno y falta poner a salvo lo de este.
	Evicted bool `json:"evicted,omitempty"`
	// SavedAt es cuándo se supo por última vez que todo lo de aquí estaba en la nube.
	SavedAt *time.Time `json:"saved_at,omitempty"`
	// Copies son las copias aparte que se hicieron.
	Copies []SeparateCopy `json:"copies,omitempty"`
}

// SeparateCopy es un servidor nuevo con lo que se jugó en este equipo mientras el otro seguía por su lado.
type SeparateCopy struct {
	Instance string    `json:"instance"`
	Name     string    `json:"name"`
	At       time.Time `json:"at"`
}

const maxCopies = 10

// server es un servidor sincronizado, en memoria.
type server struct {
	id    string
	owner string
	turn  chan struct{} // un trabajo a la vez

	// Lo que sigue se protege con Service.mu.
	link
	verified  time.Time // cuándo se comprobó en la nube que Held sigue siendo de este equipo
	let       bool      // encenderse sin turno, solo para el encendido que lo pidió
	asking    bool
	again     bool // se volvió a pedir mientras terminaba lo anterior
	refusal   error
	refusedAt time.Time
	phase     Phase
	done      int64
	total     int64
	problem   error
	retryAt   time.Time // no antes de esto se vuelve a intentar guardar
	fails     int
	saveAt    time.Time // cuándo toca el siguiente punto
	idleSince time.Time
	coldOnly  bool // no sabe pausar el guardado: solo se guarda apagado
	stopNoted bool
	gone      bool
	cancel    context.CancelFunc
	cleanedAt time.Time

	saidOffline time.Time // de qué corte de Internet se avisó en la consola
}

// Phase es lo que se está haciendo con un servidor.
type Phase string

// Fases.
const (
	PhaseNone      Phase = ""
	PhaseClaiming  Phase = "claiming"
	PhaseReading   Phase = "reading"
	PhaseUploading Phase = "uploading"
	PhaseFetching  Phase = "downloading"
	PhaseCopying   Phase = "copying"
)

// Service sincroniza los servidores de este equipo.
type Service struct {
	Options

	mu       sync.Mutex
	servers  map[string]*server
	accounts map[string]*account
	closed   bool

	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup
	poke chan struct{}
}

const (
	tick = 15 * time.Second
	// trustFor es lo que vale una comprobación del turno para encender sin preguntar otra vez.
	trustFor = 3 * time.Minute
	// settleQuiet es lo que se espera tras apagarse: puede ser un reinicio.
	settleQuiet = 15 * time.Second
	// repeatRefusal evita preguntar a la nube con cada intento de entrar de un jugador.
	repeatRefusal = 10 * time.Second
)

// New prepara el servicio y lee lo que quedó de la última vez. No usa la red; ver Run.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Wait == nil {
		o.Wait = sleep
	}
	s := &Service{Options: o, servers: map[string]*server{}, accounts: map[string]*account{}, poke: make(chan struct{}, 1)}
	s.ctx, s.stop = context.WithCancel(context.Background())
	if err := os.RemoveAll(s.tmp()); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.tmp(), dirPerm); err != nil {
		return nil, err
	}
	docs, err := o.Store.Docs(ctx, store.SyncServers, "")
	if err != nil {
		return nil, err
	}
	if err := s.sweep(docs); err != nil {
		o.Log.Warn("borrar lo que quedaba de servidores que ya no se sincronizan", "error", err)
	}
	for _, d := range docs {
		inst, err := o.Manager.Get(d.InstanceID)
		if err != nil {
			continue
		}
		sv := newServer(d.InstanceID, inst.Owner())
		if err := json.Unmarshal(d.Data, &sv.link); err != nil {
			return nil, err
		}
		s.servers[sv.id] = sv
		if err := sealOld(o.Sealer, s.work(sv.id)); err != nil {
			o.Log.Warn("cifrar lo guardado en claro para sincronizar", "instance", sv.id, "error", err)
		}
	}
	return s, nil
}

// sweep borra las carpetas de trabajo de servidores que ya no se sincronizan aquí: llevan su lista de archivos y sus claves.
func (s *Service) sweep(docs []store.Doc) error {
	list, err := os.ReadDir(s.Dir)
	if err != nil {
		return err
	}
	for _, e := range list {
		if e.Name() == filepath.Base(s.tmp()) || slices.ContainsFunc(docs, func(d store.Doc) bool { return d.ID == e.Name() }) {
			continue
		}
		err = errors.Join(err, os.RemoveAll(s.work(e.Name())))
	}
	return err
}

func newServer(id, owner string) *server {
	return &server{id: id, owner: owner, turn: make(chan struct{}, 1)}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Service) tmp() string { return filepath.Join(s.Dir, "tmp") }

// work es la carpeta de trabajo de un servidor.
func (s *Service) work(id string) string { return filepath.Join(s.Dir, id) }

func (s *Service) get(id string) *server {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.servers[id]
}

var errNotSynced = fault.WithCode(fault.NotFound("ese servidor no se sincroniza"), "sync.off", nil)

// lock espera a que nadie más trabaje con el servidor.
func (sv *server) lock(ctx context.Context) error {
	select {
	case sv.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (sv *server) tryLock() bool {
	select {
	case sv.turn <- struct{}{}:
		return true
	default:
		return false
	}
}

func (sv *server) unlock() { <-sv.turn }

// read copia lo guardado de un servidor.
func (s *Service) read(sv *server) link {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sv.link
}

// change cambia y guarda lo de un servidor. Si no se pudo guardar, no cambia: ningún paso visible desde otro equipo se
// da sin que un corte de luz deje escrito que se iba a dar.
func (s *Service) change(sv *server, fn func(*link)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sv.gone {
		return errNotSynced
	}
	next := sv.link
	next.Copies = slices.Clone(next.Copies)
	fn(&next)
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Store.UpdateDoc(ctx, store.SyncServers, sv.id, data); err != nil {
		return err
	}
	sv.link = next
	return nil
}

func (s *Service) set(sv *server, fn func(*server)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(sv)
}

func (s *Service) step(sv *server, p Phase, total int64) {
	s.set(sv, func(sv *server) { sv.phase, sv.done, sv.total = p, 0, total })
}

// Holds cumple instance.Keeper.
func (s *Service) Holds(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := s.servers[id]
	return sv == nil || s.holds(sv)
}

// holds dice si el turno es de este equipo y se comprobó hace poco. Llamar con mu.
func (s *Service) holds(sv *server) bool {
	if sv.let {
		return true
	}
	if sv.Held == nil || sv.Behind || sv.Freeing != nil || sv.Evicted || sv.verified.IsZero() {
		return false
	}
	age := s.Now().Sub(sv.verified)
	return age >= 0 && age < trustFor
}

// how es quién pide encender y qué ha confirmado.
type how string

const (
	howAuto    how = ""         // nunca quita el turno a otro equipo
	howTake    how = "takeover" // tomar el control de un equipo que no da señales
	howOffline how = "offline"  // encender sin saber si está en otro equipo
)

// Clases de tarea.
const (
	StartKind = "backup_sync_start" // comprobar, traer lo último y encender
	UseKind   = "backup_sync_use"   // traer a este equipo un servidor de la nube
)

const startWait = 30 * time.Second

// Ask cumple instance.Keeper: pide el turno en segundo plano y enciende. Se le llama con la instancia bloqueada.
func (s *Service) Ask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := s.servers[id]
	switch {
	case sv == nil:
		return nil
	case sv.asking:
		sv.again = true
		return nil
	case s.closed:
		return fault.Conflict("Colmena se está cerrando")
	case sv.refusal != nil && s.Now().Sub(sv.refusedAt) < repeatRefusal:
		return sv.refusal
	}
	sv.asking = true
	s.wg.Go(func() {
		// Quien enciende puede ser otra tarea a punto de terminar, como una restauración.
		var err error
		for wait := time.Duration(0); wait < startWait; wait += waitStep {
			if _, err = s.launch(sv, howAuto, ""); err == nil || s.ctx.Err() != nil {
				break
			}
			if sleep(s.ctx, waitStep) != nil {
				break
			}
		}
		if err != nil {
			s.answer(sv, err)
		}
	})
	return nil
}

const waitStep = 250 * time.Millisecond

// answer dice cómo acabó una petición de encender.
func (s *Service) answer(sv *server, err error) {
	s.mu.Lock()
	again := sv.again && err == nil
	sv.asking, sv.again, sv.refusal, sv.refusedAt = false, false, err, s.Now()
	s.mu.Unlock()
	inst, gerr := s.Manager.Get(sv.id)
	switch {
	case gerr != nil:
	case err != nil:
		inst.Refuse(err)
		inst.Say("No se encendió: " + fault.Text(err))
	case again && !inst.Online():
		// Se encendió, se apagó y se pidió otra vez antes de llegar aquí.
		if _, err := s.Manager.Start(sv.id); err != nil {
			inst.Refuse(err)
		}
	}
}

// launch pone en marcha la tarea que consigue el turno, trae lo último y enciende.
func (s *Service) launch(sv *server, h how, user string) (task.Task, error) {
	return s.Tasks.Start(task.Spec{Instance: sv.id, Kind: StartKind, User: user, Network: true,
		Run: func(ctx context.Context, p *task.Progress) error { return s.turnOn(ctx, sv, h, p) },
		After: func(err error) {
			s.answer(sv, err)
			if h != howAuto {
				s.Audit(user, "sync."+string(h), sv.id, "", err)
			}
		}})
}

// Start enciende un servidor confirmando algo: «takeover» toma el control de un equipo que lleva sin dar señales, y
// «offline» lo enciende sin poder comprobar si está en otro. Quien llama ya comprobó que lo pide su dueña.
func (s *Service) Start(id, force, user string) (task.Task, error) {
	sv := s.get(id)
	if sv == nil {
		return task.Task{}, errNotSynced
	}
	if h := how(force); h == howAuto || h == howTake || h == howOffline {
		return s.launch(sv, h, user)
	}
	return task.Task{}, fault.Invalid("force", "debe ser takeover u offline")
}

// reserve reserva la instancia, esperando un poco a que se suelte.
func reserve(ctx context.Context, inst *instance.Instance, why string) (release func(), err error) {
	limited, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	for {
		if release, err = inst.Seize(why); err == nil {
			return release, nil
		}
		if sleep(limited, waitStep) != nil {
			return nil, cmp.Or(ctx.Err(), err)
		}
	}
}

func (s *Service) turnOn(ctx context.Context, sv *server, h how, p *task.Progress) error {
	inst, err := s.Manager.Get(sv.id)
	if err != nil {
		return err
	}
	if err := sv.lock(ctx); err != nil {
		return err
	}
	defer sv.unlock()
	defer s.step(sv, PhaseNone, 0)
	if inst.Online() {
		return nil
	}
	release, err := reserve(ctx, inst, "se está comprobando si funciona en otro equipo")
	if err != nil {
		return err
	}
	j := &job{s: s, sv: sv, inst: inst, how: h, p: p}
	if err := j.acquire(ctx); err != nil {
		if !j.blocked {
			release()
		}
		return err
	}
	if err := j.ready(ctx); err != nil {
		release()
		return err
	}
	if s.read(sv).Loose {
		s.set(sv, func(sv *server) { sv.let = true })
		defer s.set(sv, func(sv *server) { sv.let = false })
	} else if !s.Holds(sv.id) {
		// ready puede tardar varios minutos: se comprueba que el turno siga siendo de aquí.
		remote, err := s.Cloud.Open(ctx, sv.owner)
		if err != nil {
			release()
			return err
		}
		if err := j.mineStill(ctx, remote); err != nil {
			release()
			return err
		}
	}
	return inst.StartHeld()
}

// Take cumple instance.Keeper: consigue el turno para un trabajo que ya reservó la instancia. No le cambia los archivos:
// si en la nube hay algo más nuevo, hay que encenderlo antes una vez.
func (s *Service) Take(ctx context.Context, id string) error {
	sv := s.get(id)
	if sv == nil {
		return nil
	}
	inst, err := s.Manager.Get(id)
	if err != nil {
		return err
	}
	if err := sv.lock(ctx); err != nil {
		return err
	}
	defer sv.unlock()
	defer s.step(sv, PhaseNone, 0)
	return (&job{s: s, sv: sv, inst: inst, still: true}).acquire(ctx)
}

// Enable empieza a sincronizar un servidor con la nube de su dueña.
func (s *Service) Enable(ctx context.Context, id string) error {
	inst, err := s.Manager.Get(id)
	if err != nil {
		return err
	}
	if s.get(id) != nil {
		return nil
	}
	if inst.View().Install.Status != instance.InstallReady {
		return fault.Conflict("espera a que termine la instalación")
	}
	if _, err := s.Cloud.Open(ctx, inst.Owner()); err != nil {
		return err
	}
	if err := s.attach(ctx, inst, link{Server: task.NewID() + task.NewID()}); err != nil {
		return err
	}
	s.Poke()
	return nil
}

// attach apunta que una instancia es la de aquí de un servidor sincronizado.
func (s *Service) attach(ctx context.Context, inst *instance.Instance, l link) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := errors.Join(os.RemoveAll(s.work(inst.ID())), os.MkdirAll(s.work(inst.ID()), dirPerm)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers[inst.ID()] != nil {
		return fault.Conflict("ese servidor ya se sincroniza")
	}
	if s.Refuse != nil {
		if err := s.Refuse(inst.ID()); err != nil {
			return err
		}
	}
	for _, other := range s.servers {
		if other.owner == inst.Owner() && other.Server == l.Server {
			return conflict("sync.already_here", "ese servidor ya está en este equipo", nil)
		}
	}
	if err := s.Store.PutDoc(ctx, store.SyncServers, store.Doc{ID: inst.ID(), InstanceID: inst.ID(), Data: data, CreatedAt: s.Now()}); err != nil {
		return err
	}
	sv := newServer(inst.ID(), inst.Owner())
	sv.link = l
	s.servers[sv.id] = sv
	return nil
}

// Disable deja de sincronizar en este equipo. Lo de aquí y lo de la nube se quedan como están.
func (s *Service) Disable(ctx context.Context, id string) error {
	sv := s.get(id)
	if sv == nil {
		return nil
	}
	s.set(sv, func(sv *server) {
		if sv.cancel != nil {
			sv.cancel()
		}
	})
	if err := sv.lock(ctx); err != nil {
		return err
	}
	defer sv.unlock()
	s.mu.Lock()
	gone, l := sv.gone, sv.link
	s.mu.Unlock()
	if gone {
		return nil
	}
	if err := s.Store.DeleteDoc(ctx, store.SyncServers, id); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	last := releasePoint(l, readTable(s.Sealer, s.work(id)).Point)
	s.forget(sv)
	if l.Held == nil {
		return nil
	}
	// Mejor soltar el turno, pero sin Internet también se puede dejar: a los cinco minutos otro equipo podrá tomarlo.
	limited, cancel := context.WithTimeout(ctx, startWait)
	defer cancel()
	if remote, err := s.Cloud.Open(limited, sv.owner); err == nil {
		f := freed{l.Held.Server, l.Held.Epoch, l.Held.Device, l.Held.Nonce, last}
		if err := s.mark(limited, remote, f.name()); err != nil {
			s.Log.Warn("soltar el turno al dejar de sincronizar", "instance", id, "error", err)
		}
	}
	return nil
}

// releasePoint elige el punto que se anuncia al soltar una toma: el propio si ya se subió alguno y estamos al día; si no,
// la base de la toma, para no retroceder el servidor en la nube.
func releasePoint(l link, have ref) ref {
	if l.Held == nil {
		return ref{}
	}
	if !l.Behind && !have.none() && have.Nonce == l.Held.Nonce {
		return have
	}
	return l.Held.Base
}

// forget olvida un servidor en memoria y en el disco de trabajo.
func (s *Service) forget(sv *server) {
	s.mu.Lock()
	sv.gone = true
	delete(s.servers, sv.id)
	s.mu.Unlock()
	if err := os.RemoveAll(s.work(sv.id)); err != nil {
		s.Log.Warn("borrar lo preparado para sincronizar", "instance", sv.id, "error", err)
	}
}

// mark sube un archivo cuyo nombre lo dice todo.
func (s *Service) mark(ctx context.Context, remote cloud.Remote, name string) error {
	return s.putData(ctx, remote, stateDir+"/"+name, []byte("colmena\n"))
}

func (s *Service) putData(ctx context.Context, remote cloud.Remote, name string, data []byte) error {
	if p, ok := remote.(cloud.BytesPutter); ok {
		return p.PutBytes(ctx, name, data)
	}
	f, err := os.CreateTemp(s.tmp(), "nota-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return remote.Put(ctx, f.Name(), name)
}

// all da los servidores en un orden fijo.
func (s *Service) all() []*server {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.SortedFunc(maps.Values(s.servers), func(a, b *server) int { return strings.Compare(a.id, b.id) })
}

// Poke hace que el siguiente repaso sea ya.
func (s *Service) Poke() {
	select {
	case s.poke <- struct{}{}:
	default:
	}
}

// Run empieza a trabajar en segundo plano.
func (s *Service) Run() {
	s.wg.Go(func() {
		t := time.NewTicker(tick)
		defer t.Stop()
		for {
			s.round(s.ctx)
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
			case <-s.poke:
			}
		}
	})
}

// round late si hace falta y atiende a cada servidor, sin esperar a que terminen de subir.
func (s *Service) round(ctx context.Context) {
	owners := map[string]bool{}
	for _, sv := range s.all() {
		if _, err := s.Manager.Get(sv.id); err != nil {
			s.abandon(ctx, sv)
			continue
		}
		if s.busy(sv) {
			owners[sv.owner] = true
		}
	}
	for owner := range owners {
		a := s.account(owner)
		if s.due(a) {
			if err := s.pass(ctx, a); err != nil && ctx.Err() == nil {
				s.Log.Debug("repaso de la sincronización", "error", err)
			}
		}
	}
	for _, sv := range s.all() {
		if s.busy(sv) && sv.tryLock() {
			s.wg.Go(func() {
				defer sv.unlock()
				s.tend(ctx, sv)
			})
		}
	}
}

// busy dice si un servidor necesita latidos y repasos. Con todo apagado y subido no se usa la red.
func (s *Service) busy(sv *server) bool {
	l := s.read(sv)
	return l.Held != nil || l.Trying != nil || l.Loose || l.Evicted || (l.Seen == 0 && l.SavedAt == nil)
}

// abandon suelta el turno de un servidor que se borró de este equipo.
func (s *Service) abandon(ctx context.Context, sv *server) {
	if !sv.tryLock() {
		return
	}
	defer sv.unlock()
	s.bury(ctx, sv)
}

// bury es abandon para quien ya tiene el turno de trabajo.
func (s *Service) bury(ctx context.Context, sv *server) {
	s.mu.Lock()
	gone, l := sv.gone, sv.link
	s.mu.Unlock()
	if gone {
		return
	}
	last := releasePoint(l, readTable(s.Sealer, s.work(sv.id)).Point)
	s.forget(sv)
	if l.Held == nil {
		return
	}
	remote, err := s.Cloud.Open(ctx, sv.owner)
	if err == nil {
		err = s.mark(ctx, remote, freed{l.Held.Server, l.Held.Epoch, l.Held.Device, l.Held.Nonce, last}.name())
	}
	if err != nil {
		s.Log.Warn("soltar el turno de un servidor borrado", "instance", sv.id, "error", err)
	}
}

// Shutdown deja de trabajar. Los juegos se apagan después; ver Finish.
func (s *Service) Shutdown() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.stop()
	s.wg.Wait()
}

// Finish sube, con los juegos ya apagados, lo último de los servidores que tienen el turno aquí, y lo suelta. Lo que no
// dé tiempo antes de que venza ctx se sube al volver a abrir Colmena.
func (s *Service) Finish(ctx context.Context) {
	var wg sync.WaitGroup
	for _, sv := range s.all() {
		if s.read(sv).Held == nil || !sv.tryLock() {
			continue
		}
		wg.Go(func() {
			defer sv.unlock()
			inst, err := s.Manager.Get(sv.id)
			if err != nil {
				s.bury(ctx, sv) // se borró hace nada
				return
			}
			if err := (&job{s: s, sv: sv, inst: inst}).wrapUp(ctx); err != nil {
				s.Log.Warn("quedan cambios sin subir; se subirán al volver a abrir Colmena", "instance", sv.id, "error", err)
			}
		})
	}
	wg.Wait()
}

// ForgetAccount olvida lo que había en memoria de una cuenta que se quitó.
func (s *Service) ForgetAccount(user string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.accounts, user)
}

// IDs son las instancias de este equipo que se sincronizan.
func (s *Service) IDs() []string {
	out := []string{}
	for _, sv := range s.all() {
		out = append(out, sv.id)
	}
	return out
}

package tandem

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/cloud"
	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/task"
)

// identity es quién es este equipo en la nube de una cuenta.
type identity struct {
	ID   string `json:"id"`
	Name string `json:"name"` // el que eligió la persona; vacío, el del sistema
	Boot string `json:"boot"`
	N    int    `json:"n"`
	// Boots es el último latido de cada vez que se abrió Colmena. Si aparece uno que no está aquí, hay dos equipos con
	// la misma identidad: alguien copió la carpeta de datos.
	Boots []mark `json:"boots"`
	// Limit es el tope de subida en bytes por segundo; 0, automático.
	Limit int64 `json:"limit"`
}

type mark struct {
	Boot string    `json:"boot"`
	N    int       `json:"n"`
	At   time.Time `json:"at,omitempty"`
}

// knows dice si ese latido lo dio este equipo.
func (i identity) knows(b beat) bool {
	return slices.ContainsFunc(i.Boots, func(m mark) bool { return m.Boot == b.Boot && b.N <= m.N })
}

// noteAt apunta la primera fecha que puso la nube a un arranque conocido.
func (i *identity) noteAt(b beat) bool {
	if b.At.IsZero() {
		return false
	}
	for idx := range i.Boots {
		if i.Boots[idx].Boot == b.Boot && b.N <= i.Boots[idx].N {
			if i.Boots[idx].At.IsZero() || b.At.Before(i.Boots[idx].At) {
				i.Boots = slices.Clone(i.Boots)
				i.Boots[idx].At = b.At
				return true
			}
			return false
		}
	}
	return false
}

// forgotten dice si un latido desconocido es anterior al arranque más antiguo retenido en Boots, por lo que pudo
// haber salido de la ventana de maxBoots sin que exista una copia de la carpeta de datos.
func (i identity) forgotten(b beat) bool {
	if len(i.Boots) < maxBoots || b.At.IsZero() || i.Boots[0].At.IsZero() {
		return false
	}
	if slices.ContainsFunc(i.Boots, func(m mark) bool { return m.Boot == b.Boot }) {
		return false
	}
	return b.At.Before(i.Boots[0].At)
}

// next es la identidad con un latido más.
func (i identity) next(newBoot bool) identity {
	if newBoot || i.Boot == "" {
		i.Boot, i.N = task.NewID(), 0
	}
	i.N++
	var at time.Time
	for _, m := range i.Boots {
		if m.Boot == i.Boot {
			at = m.At
			break
		}
	}
	boots := slices.DeleteFunc(slices.Clone(i.Boots), func(m mark) bool { return m.Boot == i.Boot })
	boots = append(boots, mark{Boot: i.Boot, N: i.N, At: at})
	i.Boots = boots[max(0, len(boots)-maxBoots):]
	return i
}

// account es la nube de una cuenta, en memoria.
type account struct {
	user string
	pass sync.Mutex // un repaso a la vez

	// Lo que sigue se protege con Service.mu.
	me      identity
	loaded  bool
	fresh   bool // ya tiene arranque propio
	state   state
	mine    beat      // el último latido propio, con la fecha que le puso la nube
	at      time.Time // cuándo salió bien el último repaso
	tried   time.Time
	wait    time.Duration // hasta el siguiente intento, si falla
	offline time.Time     // desde cuándo no hay conexión
	err     error
	watch   watch
	looking bool                 // hay un repaso pedido por la pantalla
	points  map[string]time.Time // de cuándo es lo último de cada servidor, en la hora de este equipo
	speed   int64                // bytes por segundo medidos sin límite
	timed   time.Time
}

const (
	maxBoots = 20
	// maxBusy es lo más que se espera si la nube pide ir más despacio. Sin Internet se prueba al ritmo de siempre.
	maxBusy = 5 * time.Minute
)

func (s *Service) account(user string) *account {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.accounts[user]
	if a == nil {
		a = &account{user: user}
		s.accounts[user] = a
	}
	return a
}

// load lee la identidad de este equipo o crea una. Cada vez que se abre Colmena estrena arranque.
func (s *Service) load(ctx context.Context, a *account) error {
	s.mu.Lock()
	loaded := a.loaded
	s.mu.Unlock()
	if loaded {
		return nil
	}
	text, err := s.Store.Setting(ctx, store.SyncDeviceSetting(a.user))
	if err != nil {
		return err
	}
	var me identity
	if text != "" {
		if err := json.Unmarshal([]byte(text), &me); err != nil {
			return err
		}
	}
	if me.ID == "" {
		me.ID = task.NewID()
	}
	return s.keep(ctx, a, me)
}

// keep guarda la identidad.
func (s *Service) keep(ctx context.Context, a *account, me identity) error {
	data, err := json.Marshal(me)
	if err != nil {
		return err
	}
	if err := s.Store.SetSetting(ctx, store.SyncDeviceSetting(a.user), string(data)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a.me, a.loaded = me, true
	return nil
}

func (s *Service) deviceName(a *account) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.me.Name != "" {
		return a.me.Name
	}
	return s.Device
}

func (s *Service) due(a *account) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Now().Sub(a.tried) >= max(a.wait, 0) && (a.wait > 0 || s.Now().Sub(a.at) >= beatEvery || s.Now().Before(a.at))
}

// pass late y lee la carpeta de estado. Todo lo que se decide sobre otros equipos sale de aquí.
func (s *Service) pass(ctx context.Context, a *account) error {
	a.pass.Lock()
	defer a.pass.Unlock()
	err := s.passOnce(ctx, a)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.Now()
	a.tried, a.err = now, err
	if err == nil {
		a.at, a.wait, a.offline = now, 0, time.Time{}
		return nil
	}
	if a.offline.IsZero() {
		a.offline = now
	}
	limit := beatEvery
	if errors.Is(err, cloud.ErrBusy) {
		limit = maxBusy
	}
	a.wait = min(limit, max(beatEvery/3, 2*a.wait))
	return err
}

func (s *Service) passOnce(ctx context.Context, a *account) error {
	if err := s.load(ctx, a); err != nil {
		return err
	}
	remote, err := s.Cloud.Open(ctx, a.user)
	if err != nil {
		return err
	}
	s.mu.Lock()
	me := a.me
	s.mu.Unlock()
	me = me.next(!a.fresh)
	// Antes de latir se apunta: así cualquier latido propio que haya en la nube se reconoce.
	if err := s.keep(ctx, a, me); err != nil {
		return err
	}
	a.fresh = true
	mine := beat{Device: me.ID, Boot: me.Boot, N: me.N}
	if err := s.mark(ctx, remote, mine.name()); err != nil {
		return s.Cloud.Explain(ctx, err)
	}
	st, err := s.list(ctx, remote)
	if err != nil {
		return err
	}
	var old []string
	slices.SortFunc(st.beats, func(a, b beat) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.N, b.N)) })
	dated := false
	for _, b := range st.beats {
		if b.Device != me.ID {
			continue
		}
		if b == (beat{b.Device, mine.Boot, mine.N, b.At}) {
			mine.At = b.At
		}
		if me.noteAt(b) {
			dated = true
		}
	}
	for _, b := range st.beats {
		if b.Device != me.ID {
			continue
		}
		if b == (beat{b.Device, mine.Boot, mine.N, b.At}) {
			continue
		}
		if me.knows(b) || me.forgotten(b) {
			old = append(old, path.Join(stateDir, b.name()))
			continue
		}
		return s.rename(ctx, a, me)
	}
	if dated {
		if err := s.keep(ctx, a, me); err != nil {
			return err
		}
	}
	now := s.Now()
	s.mu.Lock()
	a.watch.note(st, now)
	a.state, a.mine = st, mine
	s.mu.Unlock()
	name := s.deviceName(a)
	if st.label("device", me.ID) != cutLabel(name) {
		if err := s.mark(ctx, remote, label{Kind: "device", ID: me.ID, Stamp: task.NewID(), Text: name}.name()); err != nil {
			return s.Cloud.Explain(ctx, err)
		}
	}
	// El anterior se queda: el nuevo puede tardar en verse desde otro equipo, y sin ninguno no sabría si este sigue.
	if old = old[:max(0, len(old)-1)]; len(old) > 0 {
		if err := remote.Delete(ctx, old, false); err != nil {
			s.Log.Debug("borrar latidos viejos", "error", err)
		}
	}
	s.verify(a)
	return nil
}

var errTwin = fault.WithCode(fault.Conflict("otro equipo usa una copia de la carpeta de datos de este; se separaron"), "sync.twin", nil)

// rename da a este equipo otra identidad porque otro usa la suya. Los turnos que tuviera dejan de ser suyos: el otro
// puede estar usándolos.
func (s *Service) rename(ctx context.Context, a *account, me identity) error {
	me.ID, me.Boot, me.N, me.Boots = task.NewID(), "", 0, nil
	if err := s.keep(ctx, a, me); err != nil {
		return err
	}
	a.fresh = false
	for _, sv := range s.all() {
		if sv.owner != a.user {
			continue
		}
		if err := s.change(sv, func(l *link) {
			if l.Held != nil || l.Freeing != nil || l.Loose {
				l.Evicted = true
			}
			l.Held, l.Trying, l.Freeing, l.Loose = nil, nil, nil, false
		}); err != nil {
			return err
		}
	}
	s.Log.Warn("dos equipos con la misma identidad: este toma otra", "user", a.user)
	return errTwin
}

func (s *Service) list(ctx context.Context, remote cloud.Remote) (state, error) {
	entries, err := remote.Folder(ctx, stateDir)
	if err != nil {
		return state{}, s.Cloud.Explain(ctx, err)
	}
	return parseState(entries), nil
}

// verify compara cada turno de este equipo con lo que dice la nube.
func (s *Service) verify(a *account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.servers {
		if sv.owner != a.user || sv.Held == nil {
			continue
		}
		if h, ok := a.state.holder(sv.Server); ok && h.Nonce == sv.Held.Nonce {
			sv.verified = s.Now()
		} else {
			sv.verified = time.Time{}
		}
	}
}

// peek vuelve a leer el estado sin latir.
func (s *Service) peek(ctx context.Context, a *account, remote cloud.Remote) (state, error) {
	st, err := s.list(ctx, remote)
	if err != nil {
		return state{}, err
	}
	s.mu.Lock()
	a.state = st
	s.mu.Unlock()
	s.verify(a)
	return st, nil
}

func cutLabel(text string) string {
	f := strings.Split(label{Kind: "device", ID: "x", Stamp: "x", Text: text}.name(), ".")
	out, _ := plain.DecodeString(f[3])
	return string(out)
}

// Device es cómo se llama este equipo y cuánto puede subir.
type Device struct {
	Name string `json:"name"`
	// LimitKB es el tope de subida en KB por segundo; 0, automático.
	LimitKB int64 `json:"limit_kb"`
}

// Me devuelve los ajustes de este equipo para una cuenta.
func (s *Service) Me(ctx context.Context, user string) (Device, error) {
	a := s.account(user)
	if err := s.load(ctx, a); err != nil {
		return Device{}, err
	}
	name := s.deviceName(a)
	s.mu.Lock()
	defer s.mu.Unlock()
	return Device{name, a.me.Limit >> 10}, nil
}

const maxLimitKB = 10 << 20

// SetMe los cambia.
func (s *Service) SetMe(ctx context.Context, user string, in Device) (Device, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || cutLabel(in.Name) != in.Name || strings.ContainsFunc(in.Name, func(r rune) bool { return r < ' ' }) {
		return Device{}, fault.Invalid("name", "el nombre del equipo debe tener entre 1 y 60 letras")
	}
	if in.LimitKB < 0 || in.LimitKB > maxLimitKB {
		return Device{}, fault.Invalid("limit_kb", "el tope de subida no es válido")
	}
	a := s.account(user)
	a.pass.Lock()
	defer a.pass.Unlock()
	if err := s.load(ctx, a); err != nil {
		return Device{}, err
	}
	s.mu.Lock()
	me := a.me
	s.mu.Unlock()
	me.Name, me.Limit = in.Name, in.LimitKB<<10
	return in, s.keep(ctx, a, me)
}

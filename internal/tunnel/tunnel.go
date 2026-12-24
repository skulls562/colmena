// Package tunnel conecta Colmena con un relay para que los amigos lleguen a los servidores de
// Minecraft sin abrir puertos en casa. Colmena llama hacia fuera y mantiene la conexión; el relay
// le pasa por ella a cada jugador con su dirección real, y quien decide si entra es la portería.
package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/store"
	"github.com/skulls562/colmena/internal/tunnel/link"
)

// settingKey es donde se guarda la vinculación, y sealName, con qué nombre se cifra su credencial.
const (
	settingKey = "tunnel.link"
	sealName   = "tunnel-token"
)

// Phase es la situación del túnel.
type Phase string

// Situaciones.
const (
	Off        Phase = "off"        // sin emparejar
	Paused     Phase = "paused"     // emparejado, pero desconectado a propósito
	Connecting Phase = "connecting" // intentándolo
	Connected  Phase = "connected"
)

// Options configura el cliente.
type Options struct {
	Store *store.Store
	// Sealer cifra la credencial del relay.
	Sealer interface {
		SealSecret(name, secret string) string
		OpenSecret(name, sealed string) (string, error)
	}
	Log *slog.Logger
	// Serve atiende a un jugador que llegó para una instancia desde una dirección, hasta que se va.
	Serve func(conn net.Conn, instance string, from netip.Addr)

	// Tiempos; cero usa los normales. Solo se cambian en pruebas.
	MinBackoff, MaxBackoff, Refresh, Ping time.Duration
}

// saved es lo que se recuerda de un relay.
type saved struct {
	Relay    string   `json:"relay"`
	Pin      link.Pin `json:"pin"`
	Account  string   `json:"account"`
	Domain   string   `json:"domain"`
	GamePort int      `json:"game_port"`
	Token    string   `json:"token"` // cifrada
	Paused   bool     `json:"paused"`
}

// Published es una instancia publicada por el túnel.
type Published struct {
	Instance string
	Name     string
	Enabled  bool
	// Address es lo que escriben los jugadores, vacía sin relay.
	Address string
	// Open indica que el relay la tiene abierta ahora; si no puede, Error dice por qué.
	Open  bool
	Error string
}

// Status es la foto del túnel.
type Status struct {
	Phase Phase
	// Relay es la dirección del relay y Domain, su dominio para jugadores.
	Relay, Domain, Account string
	MaxTunnels             int
	// Since es cuándo empezó la conexión actual.
	Since   *time.Time
	Latency time.Duration
	// Error es el último problema, vacío si va bien.
	Error   string
	Players int
	// In y Out son los bytes de los jugadores desde que arrancó Colmena.
	In, Out int64
}

// Service es el cliente del túnel.
type Service struct {
	opts    Options
	changed chan struct{} // avisa a la sesión de que hay que anunciar otra vez

	// setup evita que dos cambios de vinculación se crucen.
	setup sync.Mutex

	mu      sync.Mutex
	link    *saved
	phase   Phase
	since   time.Time
	latency time.Duration
	problem string
	tunnels int                     // cuántos permite la cuenta
	open    map[string]string       // nombre anunciado → error, vacío si está abierto
	inside  map[*link.Player]string // jugadores dentro y por qué túnel
	stop    context.CancelFunc
	done    chan struct{}
	closed  bool

	traffic
}

// New lee la vinculación guardada. Llama a Start para conectar.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.MinBackoff == 0 {
		o.MinBackoff = time.Second
	}
	if o.MaxBackoff == 0 {
		o.MaxBackoff = time.Minute
	}
	if o.Refresh == 0 {
		o.Refresh = 30 * time.Second
	}
	if o.Ping == 0 {
		o.Ping = 15 * time.Second
	}
	s := &Service{opts: o, changed: make(chan struct{}, 1), phase: Off, open: map[string]string{}, inside: map[*link.Player]string{}}
	text, err := o.Store.Setting(ctx, settingKey)
	if err != nil || text == "" {
		return s, err
	}
	var l saved
	if json.Unmarshal([]byte(text), &l) != nil || !link.ValidAddress(l.Relay) || !link.ValidDomain(l.Domain) {
		o.Log.Warn("la vinculación con el relay está dañada; hay que emparejar otra vez")
		return s, nil
	}
	s.link, s.phase = &l, Paused
	return s, nil
}

// Start conecta si hay un relay y no está en pausa.
func (s *Service) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.stop != nil || s.link == nil || s.link.Paused {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	l, done := *s.link, make(chan struct{})
	s.stop, s.done, s.phase, s.problem = cancel, done, Connecting, ""
	go func() {
		defer close(done)
		s.loop(ctx, l)
	}()
}

// halt desconecta y espera a que no quede nadie dentro.
func (s *Service) halt() {
	s.mu.Lock()
	stop, done := s.stop, s.done
	s.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	<-done
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop, s.done, s.open, s.latency, s.problem = nil, nil, map[string]string{}, 0, ""
	s.phase = Paused
	if s.link == nil {
		s.phase = Off
	}
}

// Stop desconecta porque Colmena se cierra.
func (s *Service) Stop() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.halt()
}

// save guarda la vinculación y la deja en uso; nil la olvida.
func (s *Service) save(ctx context.Context, l *saved) error {
	text := ""
	if l != nil {
		data, err := json.Marshal(l)
		if err != nil {
			return err
		}
		text = string(data)
	}
	if err := s.opts.Store.SetSetting(ctx, settingKey, text); err != nil {
		return fmt.Errorf("guardar la vinculación con el relay: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.link = l
	if s.stop == nil {
		s.phase = Paused
		if l == nil {
			s.phase = Off
		}
	}
	return nil
}

func (s *Service) linked() *saved {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.link
}

var errUnpaired = fault.Conflict("todavía no hay ningún relay vinculado")

// Pair canjea un código de emparejamiento por una credencial, la guarda cifrada y conecta.
func (s *Service) Pair(ctx context.Context, code string) error {
	p, err := link.ParsePairing(code)
	if err != nil {
		return fault.Invalid("code", "%v", err)
	}
	s.setup.Lock()
	defer s.setup.Unlock()
	if s.linked() != nil {
		return fault.Conflict("ya hay un relay vinculado; desvincúlalo antes de usar otro")
	}
	w, err := pair(ctx, p)
	if err != nil {
		return err
	}
	l := &saved{Relay: p.Address, Pin: p.Pin, Account: w.Account, Domain: w.Domain, GamePort: w.GamePort, Token: s.opts.Sealer.SealSecret(sealName, w.Token)}
	if err := s.save(ctx, l); err != nil {
		return err
	}
	s.Start()
	return nil
}

// Unpair desconecta y olvida el relay. La cuenta sigue en él hasta que su dueño la borre.
func (s *Service) Unpair(ctx context.Context) error {
	s.setup.Lock()
	defer s.setup.Unlock()
	if s.linked() == nil {
		return errUnpaired
	}
	if err := s.save(ctx, nil); err != nil {
		return err
	}
	s.halt()
	return nil
}

// Pause desconecta sin olvidar el relay, o vuelve a conectar.
func (s *Service) Pause(ctx context.Context, paused bool) error {
	s.setup.Lock()
	defer s.setup.Unlock()
	now := s.linked()
	if now == nil {
		return errUnpaired
	}
	next := *now
	next.Paused = paused
	if err := s.save(ctx, &next); err != nil {
		return err
	}
	if paused {
		s.halt()
	}
	s.Start() // no hace nada si está en pausa o ya conectado
	return nil
}

// Publish publica una instancia con un nombre o, con enabled en falso, deja de publicarla y lo
// conserva.
func (s *Service) Publish(ctx context.Context, instance, name string, enabled bool) error {
	if !link.ValidName(name) {
		return fault.Invalid("name", "usa de 3 a 32 letras minúsculas, números o guiones; algunos nombres, como «www», están reservados")
	}
	err := s.opts.Store.SetInstanceTunnel(ctx, store.InstanceTunnel{InstanceID: instance, Subdomain: name, Enabled: enabled})
	if errors.Is(err, store.ErrDuplicate) {
		return &fault.Error{Kind: fault.KindConflict, Field: "name", Message: "otra instancia ya usa ese nombre"}
	}
	if err != nil {
		return err
	}
	s.announce()
	return nil
}

func (s *Service) announce() {
	select {
	case s.changed <- struct{}{}:
	default: // ya hay un aviso pendiente
	}
}

// Published dice cómo está publicada una instancia; ok es false si nunca se publicó.
func (s *Service) Published(ctx context.Context, instance string) (p Published, ok bool, err error) {
	list, err := s.opts.Store.InstanceTunnels(ctx)
	if err != nil {
		return p, false, err
	}
	n := slices.IndexFunc(list, func(t store.InstanceTunnel) bool { return t.InstanceID == instance })
	if n < 0 {
		return p, false, nil
	}
	t := list[n]
	p = Published{Instance: instance, Name: t.Subdomain, Enabled: t.Enabled}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.link != nil {
		p.Address = link.PlayerAddress(t.Subdomain, s.link.Domain, s.link.GamePort)
	}
	if problem, announced := s.open[t.Subdomain]; announced && problem != pending && t.Enabled && s.phase == Connected {
		p.Open, p.Error = problem == "", explain(problem)
	}
	return p, true, nil
}

// Status devuelve la foto del túnel.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Status{Phase: s.phase, Error: s.problem, Players: int(s.players.Load()), In: s.in.Load(), Out: s.out.Load()}
	if s.link != nil {
		out.Relay, out.Domain, out.Account = s.link.Relay, s.link.Domain, s.link.Account
	}
	if s.phase == Connected {
		since := s.since.UTC()
		out.Since, out.Latency, out.MaxTunnels = &since, s.latency, s.tunnels
	}
	return out
}

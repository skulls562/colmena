package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/discord"
	"github.com/skulls562/colmena/internal/discord/hublink"
)

// limits son los cupos. Solo los cambian las pruebas.
type limits struct {
	// conns son las Colmena conectadas y strangers, cuántas de ellas pueden no tener a nadie vinculado: así llenar
	// los cupos con claves nuevas no deja fuera a quien ya usa el bot.
	conns, strangers int
	// perIP son las conexiones a la vez de una dirección y ipEvery e ipBurst, su ritmo de intentos.
	perIP   int
	ipEvery time.Duration
	ipBurst int
	// frames es el ritmo de mensajes de una Colmena; al pasarlo, se deja de leer un momento.
	frames     rate.Limit
	frameBurst int

	greet        time.Duration // para identificarse
	suggest      time.Duration // para mandar sugerencias
	answer       time.Duration // para contestar antes de avisar de que no lo hizo
	strangerWait time.Duration // conectada sin nadie vinculado ni códigos
	housekeeping time.Duration
}

func defaultLimits() limits {
	return limits{
		conns: 300, strangers: 60, perIP: 6, ipEvery: 6 * time.Second, ipBurst: 10,
		frames: 10, frameBurst: 40,
		greet: 10 * time.Second, suggest: 2 * time.Second, answer: 25 * time.Second,
		strangerWait: 2 * time.Minute, housekeeping: 10 * time.Second,
	}
}

const (
	maxGreeting = 32
	// extraConns son las conexiones HTTP que caben además de las Colmena.
	extraConns = 100

	// refLife es algo menos que lo que Discord deja contestar una interacción (15 minutos).
	refLife = 14 * time.Minute
	// linkWithin es lo que tiene una Colmena para confirmar un código.
	linkWithin = time.Minute
	maxRefs    = 300
	maxCodes   = 20
	restWithin = 20 * time.Second

	maxUsername = 64
	maxLocale   = 16
	maxCode     = 64
	maxValues   = 25
)

// Options son lo que se decide al poner la central en marcha.
type Options struct {
	Token   discord.Token
	Version string
	Log     *slog.Logger
	// Ready se llama cuando ya se admiten Colmena, con la dirección real.
	Ready func(net.Addr)

	// En las pruebas: el Discord falso, los cupos y un sitio donde dejar la central en marcha.
	simulate string
	limits   limits
	started  *atomic.Pointer[server]
}

// code es un código anunciado y la conexión que lo anunció.
type code struct {
	from    *session
	expires time.Time
}

// server es una central en marcha.
type server struct {
	*Hub
	limits
	log     *slog.Logger
	ctx     context.Context
	discord *discord.Central
	work    sync.WaitGroup

	callers  *quota // intentos de conexión por dirección
	people   *quota // interacciones por persona
	tries    *quota // códigos por persona
	dmPerson *quota
	dmFrom   *quota // mensajes directos por Colmena
	dmAll    *rate.Limiter
	greeting chan struct{}

	mu       sync.Mutex
	closed   bool
	sessions map[string]*session // por Colmena
	ips      map[string]int
	codes    map[string]code // por huella
}

// Serve atiende hasta que se cancele ctx (devuelve nil) o hasta un fallo que reintentar no arregla, como
// discord.ErrToken o discord.ErrRefused.
func (h *Hub) Serve(ctx context.Context, o Options) error {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.limits == (limits{}) {
		o.limits = defaultLimits()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &server{
		Hub: h, limits: o.limits, log: o.Log, ctx: ctx,
		callers: newQuota(rate.Every(o.limits.ipEvery), o.limits.ipBurst),
		people:  newQuota(rate.Every(time.Second), 30),
		tries:   newQuota(rate.Every(2*time.Minute), 5),
		// Discord bloquea a quien insiste donde no le dejan escribir: 10.000 rechazos en 10 minutos.
		dmPerson: newQuota(rate.Every(30*time.Second), 20),
		dmFrom:   newQuota(rate.Every(3*time.Second), 40),
		dmAll:    rate.NewLimiter(5, 50),
		greeting: make(chan struct{}, maxGreeting),
		sessions: map[string]*session{}, ips: map[string]int{}, codes: map[string]code{},
	}
	var err error
	if s.discord, err = discord.NewCentral(o.Token, o.Version, o.Log, s.interaction); err != nil {
		return err
	}
	if o.simulate != "" {
		s.discord.Simulate(o.simulate)
	}
	ln, err := net.Listen("tcp", h.Listen)
	if err != nil {
		return fmt.Errorf("escuchar a las Colmena: %w", err)
	}
	web := &http.Server{
		Handler: http.HandlerFunc(s.colmena), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second,
		MaxHeaderBytes: 8 << 10,
		ErrorLog:       log.New(io.Discard, "", 0), // repite lo que manda un desconocido
	}
	web.SetKeepAlivesEnabled(false)
	s.work.Go(func() {
		if err := web.Serve(newCapped(ln, s.conns+extraConns)); !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("la central dejó de escuchar", "error", err)
			cancel()
		}
	})
	s.work.Go(s.housekeep)
	var failed error
	s.work.Go(func() {
		defer cancel()
		failed = s.discord.Run(ctx)
	})
	if o.started != nil {
		o.started.Store(s)
	}
	if o.Ready != nil {
		o.Ready(ln.Addr())
	}
	<-ctx.Done()
	_ = web.Close()
	s.mu.Lock()
	s.closed = true // desde aquí no empieza nada nuevo
	for _, x := range s.sessions {
		s.stop(x, websocket.StatusGoingAway)
	}
	s.mu.Unlock()
	s.work.Wait()
	return failed
}

// enter cuenta una petición para esperarla al parar.
func (s *server) enter(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ips[ip] >= s.perIP {
		return false
	}
	s.ips[ip]++
	s.work.Add(1)
	return true
}

func (s *server) exit(ip string) {
	s.mu.Lock()
	if s.ips[ip]--; s.ips[ip] <= 0 {
		delete(s.ips, ip)
	}
	s.mu.Unlock()
	s.work.Done()
}

// colmena atiende la petición de una Colmena hasta que se desconecta.
func (s *server) colmena(w http.ResponseWriter, r *http.Request) {
	// Una web no tiene nada que hacer aquí: los navegadores siempre mandan Origin.
	if r.URL.Path != hublink.Path || r.Method != http.MethodGet || r.Header.Get("Origin") != "" {
		http.NotFound(w, r)
		return
	}
	ip := caller(r)
	if !s.callers.allow(ip) || !s.enter(ip) {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	defer s.exit(ip)
	conn, id, ok := s.greet(w, r)
	if !ok {
		return
	}
	defer conn.CloseNow()
	people, disabled, err := s.db.people(s.ctx, id)
	if err != nil {
		s.log.Error("leer los vínculos de una Colmena", "error", err)
		conn.Close(websocket.StatusInternalError)
		return
	}
	if disabled {
		conn.Close(hublink.CloseDisabled)
		return
	}
	x := newSession(id, conn, s.limits, len(people) == 0)
	defer x.end()
	if !s.join(x) {
		conn.Close(hublink.CloseFull)
		return
	}
	defer s.leave(x)
	if err := conn.Ready(s.ctx, people); err != nil {
		return
	}
	if err := s.db.seen(s.ctx, id, time.Now()); err != nil {
		s.log.Error("anotar la conexión de una Colmena", "error", err)
	}
	s.attend(x)
}

func (s *server) greet(w http.ResponseWriter, r *http.Request) (*hublink.Conn, string, bool) {
	select {
	case s.greeting <- struct{}{}:
		defer func() { <-s.greeting }()
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
		return nil, "", false
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.limits.greet)
	defer cancel()
	conn, key, err := hublink.Accept(ctx, w, r, s.Address, s.key)
	if err != nil {
		s.log.Debug("una conexión no se identificó") // sin el motivo, que puede repetir lo recibido
		return nil, "", false
	}
	return conn, hublink.ID(key), true
}

// join apunta la conexión y corta la anterior de la misma Colmena.
func (s *server) join(x *session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.sessions[x.id]
	strangers := 0
	for _, y := range s.sessions {
		if y.stranger && y != old {
			strangers++
		}
	}
	if s.closed || old == nil && len(s.sessions) >= s.conns || x.stranger && strangers >= s.strangers {
		return false
	}
	if old != nil {
		s.dropCodes(old)
		s.stop(old, hublink.CloseReplaced)
	}
	s.sessions[x.id] = x
	return true
}

func (s *server) leave(x *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropCodes(x)
	if s.sessions[x.id] == x {
		delete(s.sessions, x.id)
	}
}

// dropCodes olvida los códigos que anunció una conexión. Con el cerrojo cogido.
func (s *server) dropCodes(x *session) {
	maps.DeleteFunc(s.codes, func(_ string, c code) bool { return c.from == x })
}

// stop cierra una conexión diciendo por qué, sin esperar. Solo se llama desde algo que work ya cuenta.
func (s *server) stop(x *session, why websocket.StatusCode) {
	x.end()
	x.stopOnce.Do(func() {
		x.told.Add(1)
		s.work.Go(func() {
			defer x.told.Done()
			x.conn.Close(why)
			x.conn.CloseNow()
		})
	})
}

func (s *server) session(id string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

// tell manda un mensaje sin esperar. Quien no lee lo que se le manda pierde la conexión, y nadie más lo nota.
func (s *server) tell(x *session, kind string, id uint64, data any) bool {
	frame, err := hublink.Encode(kind, id, data)
	if err != nil {
		s.log.Error("preparar un mensaje para una Colmena", "error", err)
		return false
	}
	select {
	case <-x.done:
		return false
	case x.out <- frame:
		return true
	default:
		s.stop(x, hublink.CloseProtocol)
		return false
	}
}

func (s *server) unlinked(id, person string) {
	if x := s.session(id); x != nil {
		s.tell(x, hublink.TypeUnlinked, 0, hublink.Person{Person: person})
	}
}

// housekeep aplica lo que se cambió por terminal y olvida lo caducado.
func (s *server) housekeep() {
	tick := time.NewTicker(s.housekeeping)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		s.mu.Lock()
		maps.DeleteFunc(s.codes, func(_ string, c code) bool { return now.After(c.expires) })
		waiting := map[*session]bool{}
		for _, c := range s.codes {
			waiting[c.from] = true
		}
		list := make([]*session, 0, len(s.sessions))
		for _, x := range s.sessions {
			list = append(list, x)
		}
		s.mu.Unlock()
		for _, x := range list {
			x.forgetExpired(now)
			people, disabled, err := s.db.people(s.ctx, x.id)
			if err != nil {
				if s.ctx.Err() == nil {
					s.log.Error("repasar las Colmena conectadas", "error", err)
				}
				break
			}
			s.mu.Lock()
			x.stranger = len(people) == 0
			s.mu.Unlock()
			switch {
			case disabled:
				s.stop(x, hublink.CloseDisabled)
			case len(people) == 0 && !waiting[x] && now.Sub(x.since) > s.strangerWait:
				s.stop(x, hublink.CloseIdle)
			}
		}
	}
}

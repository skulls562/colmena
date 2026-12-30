package relay

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/gate/mcwire"
	"github.com/skulls562/colmena/internal/listen"
	"github.com/skulls562/colmena/internal/tunnel/link"
)

const (
	greetTimeout = 10 * time.Second
	// maxGreeting son las Colmena que se están presentando a la vez; perMinuteControl, los intentos
	// de una dirección.
	maxGreeting      = 64
	maxGreetingPerIP = 4
	// reservedGreeting son los turnos que solo ocupan las direcciones desde las que ya entró una Colmena.
	reservedGreeting = maxGreeting * reservedPercent / 100
	perMinuteControl = 20
	// reservedPercent es la parte de los cupos que un desconocido no puede ocupar.
	reservedPercent = 30
	// announceEvery es lo mínimo entre dos anuncios de una cuenta, que escriben en disco.
	announceEvery = time.Second
	announceBurst = 5
	// maxStrays son los canales que una Colmena puede abrir sin que se los pidan.
	maxStrays = 16

	visitQueue = 4096
	visitBatch = 200
	acceptWait = 100 * time.Millisecond
)

// Options son lo que se decide al ponerlo en marcha.
type Options struct {
	Log *slog.Logger
	// Ready se llama cuando ya se aceptan conexiones, con las direcciones reales.
	Ready func(control, game net.Addr)
	// Recheck es cada cuánto se mira si una cuenta cambió; 0 usa 10 segundos.
	Recheck time.Duration
}

// server es un relay en marcha.
type server struct {
	*Relay
	Options
	ctx      context.Context
	greeting *tally
	callers  *tally
	visits   chan Visit
	work     sync.WaitGroup

	mu       sync.Mutex
	sessions map[string]*session // por cuenta
	routes   map[string]*session // por nombre de túnel
	homes    map[string]string   // por cuenta, la dirección desde la que entró su Colmena; no se guarda en disco
}

// Serve atiende hasta que ctx se cancele.
func (r *Relay) Serve(ctx context.Context, o Options) error {
	if o.Recheck == 0 {
		o.Recheck = 10 * time.Second
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	control, err := net.Listen("tcp", listen.Addr(r.Control))
	if err != nil {
		return fmt.Errorf("escuchar a las Colmena: %w", err)
	}
	defer control.Close()
	game, err := net.Listen("tcp", listen.Addr(r.Game))
	if err != nil {
		return fmt.Errorf("escuchar a los jugadores: %w", err)
	}
	defer game.Close()
	s := &server{
		Relay: r, Options: o, ctx: ctx, visits: make(chan Visit, visitQueue),
		greeting: newTally(maxGreeting, reservedGreeting, maxGreetingPerIP, perMinuteControl), callers: newTally(r.Conns, 0, r.PerIP, r.PerMinute),
		sessions: map[string]*session{}, routes: map[string]*session{}, homes: map[string]string{},
	}
	s.work.Go(func() { s.accept(control, s.greeting, s.isHome, s.colmena) })
	s.work.Go(func() { s.accept(game, s.callers, nil, s.caller) })
	var record sync.WaitGroup
	record.Go(s.record)
	s.work.Go(s.housekeeping)
	if o.Ready != nil {
		o.Ready(control.Addr(), game.Addr())
	}
	<-ctx.Done()
	control.Close()
	game.Close()
	s.mu.Lock()
	for _, x := range s.sessions {
		x.mux.Close()
	}
	s.mu.Unlock()
	s.work.Wait()
	close(s.visits)
	record.Wait()
	return nil
}

// admit cuenta una conexión y dice si cabe. known, que puede ser nil, dice si su dirección es conocida;
// solo se pregunta cuando ya no queda sitio para desconocidos.
func (s *server) admit(t *tally, ip string, now time.Time, known func(ip string) bool) bool {
	return t.enter(ip, now) || known != nil && known(ip) && t.enterKnown(ip)
}

// isHome dice si desde esa dirección ya entró una Colmena.
func (s *server) isHome(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, home := range s.homes {
		if home == ip {
			return true
		}
	}
	return false
}

// regular dice si desde esa dirección ya se jugó un rato en una cuenta.
func (s *server) regular(account, ip string) bool {
	ctx, cancel := context.WithTimeout(s.ctx, greetTimeout)
	defer cancel()
	known, err := s.db.regular(ctx, account, ip)
	if err != nil && s.ctx.Err() == nil {
		s.Log.Error("buscar una dirección conocida", "account", account, "error", err)
	}
	return known
}

// accept reparte las conexiones que caben según t. Al cancelar ctx, corta las que queden. Lo que
// devuelva handle sigue atendiendo la conexión cuando ya no ocupa su cupo.
func (s *server) accept(l net.Listener, t *tally, known func(ip string) bool, handle func(net.Conn, netip.AddrPort) (rest func())) {
	for {
		conn, err := l.Accept()
		if s.ctx.Err() != nil {
			if err == nil {
				conn.Close()
			}
			return
		}
		if err != nil { // p. ej. sin descriptores libres: pasa solo
			s.Log.Warn("no se pudo aceptar una conexión", "error", err)
			time.Sleep(acceptWait)
			continue
		}
		from, ok := conn.RemoteAddr().(*net.TCPAddr)
		if !ok {
			conn.Close()
			continue
		}
		ip := mcwire.Address(from.AddrPort().Addr())
		if !s.admit(t, ip, time.Now(), known) {
			conn.Close()
			continue
		}
		s.work.Go(func() {
			defer conn.Close()
			stop := context.AfterFunc(s.ctx, func() { conn.Close() })
			defer stop()
			rest := handle(conn, from.AddrPort())
			t.leave(ip)
			if rest != nil {
				rest()
			}
		})
	}
}

// colmena atiende a una Colmena: la empareja o abre su sesión.
func (s *server) colmena(raw net.Conn, from netip.AddrPort) (session func()) {
	conn := tls.Server(raw, link.ServerTLS(s.cert))
	_ = conn.SetDeadline(time.Now().Add(greetTimeout))
	var hello link.Hello
	if err := link.Read(conn, &hello, link.MaxHello); err != nil {
		return nil
	}
	a, welcome, err := s.greet(hello)
	if err != nil {
		reason := link.ErrInternal
		for _, known := range []error{errCode, errToken, errDisabled, errVersion} {
			if errors.Is(err, known) {
				reason = known.Error()
			}
		}
		if reason == link.ErrInternal {
			s.Log.Error("presentar una Colmena", "error", err)
		}
		_ = link.Write(conn, link.Welcome{Error: reason})
		conn.Close()
		return nil
	}
	if err := link.Write(conn, welcome); err != nil {
		return nil
	}
	if hello.Code != "" { // emparejada; vuelve a llamar con su credencial
		s.Log.Info("cuenta nueva", "account", a.ID, "label", a.Label)
		conn.Close()
		return nil
	}
	s.mu.Lock()
	s.homes[a.ID] = mcwire.Address(from.Addr())
	s.mu.Unlock()
	return func() {
		_ = conn.SetDeadline(time.Time{})
		mux, err := yamux.Server(link.Guard(conn), link.MuxConfig())
		if err != nil {
			return
		}
		defer mux.Close()
		s.run(newSession(a, mux, s.reserved(a.Limits.Conns)))
	}
}

var errVersion = errors.New(link.ErrVersion)

// greet decide quién es y le contesta.
func (s *server) greet(h link.Hello) (Account, link.Welcome, error) {
	if h.Version != link.Version {
		return Account{}, link.Welcome{}, errVersion
	}
	ctx, cancel := context.WithTimeout(s.ctx, greetTimeout)
	defer cancel()
	w := link.Welcome{Domain: s.Domain, GamePort: s.PlayerPort()}
	var a Account
	var err error
	if h.Code != "" {
		secret, bad := base64.RawURLEncoding.DecodeString(h.Code)
		if bad != nil || len(secret) != link.CodeSize {
			return a, w, errCode
		}
		token := make([]byte, link.TokenSize)
		if _, err := rand.Read(token); err != nil {
			return a, w, err
		}
		a, err = s.db.redeem(ctx, secret, token, time.Now())
		w.Token = base64.RawURLEncoding.EncodeToString(token)
	} else {
		token, bad := base64.RawURLEncoding.DecodeString(h.Token)
		if bad != nil || len(token) != link.TokenSize {
			return a, w, errToken
		}
		a, err = s.db.signIn(ctx, token, time.Now())
	}
	w.Account, w.MaxTunnels = a.ID, a.Limits.Tunnels
	return a, w, err
}

// run lleva una sesión hasta que se corte. La última que llega se queda con la cuenta: al volver
// tras un corte, la vieja puede tardar en darse por muerta.
func (s *server) run(x *session) {
	s.mu.Lock()
	old := s.sessions[x.account.ID]
	s.sessions[x.account.ID] = x
	if old != nil {
		s.dropRoutes(old)
	}
	s.mu.Unlock()
	if old != nil {
		s.work.Go(func() { old.bye(link.ErrReplaced) })
	}
	s.Log.Info("Colmena conectada", "account", x.account.ID)
	defer func() {
		s.mu.Lock()
		if s.sessions[x.account.ID] == x {
			delete(s.sessions, x.account.ID)
		}
		s.dropRoutes(x)
		s.mu.Unlock()
		x.mux.Close()
		s.Log.Info("Colmena desconectada", "account", x.account.ID)
	}()
	if err := x.openControl(); err != nil {
		return
	}
	s.work.Go(func() { x.refuseStrays() })
	s.work.Go(func() { s.recheck(x) })
	pace := rate.NewLimiter(rate.Every(announceEvery), announceBurst)
	for {
		var a link.Announce
		if err := link.Read(x.control, &a, link.MaxMessage); err != nil {
			return
		}
		if pace.Wait(s.ctx) != nil {
			return
		}
		results, err := s.publish(x, a.Names)
		if err != nil {
			s.Log.Error("publicar túneles", "account", x.account.ID, "error", err)
			return
		}
		if x.send(link.Reply{Results: results}) != nil {
			return
		}
	}
}

func (s *server) dropRoutes(x *session) {
	for name, owner := range s.routes {
		if owner == x {
			delete(s.routes, name)
		}
	}
}

// publish deja abiertos exactamente los túneles pedidos que se pueden abrir.
func (s *server) publish(x *session, names []string) ([]link.Result, error) {
	results, valid, seen := []link.Result{}, []string{}, map[string]bool{}
	for _, name := range names {
		switch {
		case seen[name]:
			continue
		case !link.ValidName(name):
			results = append(results, link.Result{Name: name, Error: link.ErrName})
		default:
			valid = append(valid, name)
		}
		seen[name] = true
	}
	ctx, cancel := context.WithTimeout(s.ctx, greetTimeout)
	defer cancel()
	failed, err := s.db.claim(ctx, x.current(), valid, time.Now())
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropRoutes(x)
	for _, name := range valid {
		r := link.Result{Name: name}
		if err := failed[name]; err != nil {
			r.Error = err.Error()
		} else if s.sessions[x.account.ID] == x { // pudo llegar otra mientras tanto
			s.routes[name] = x
		}
		results = append(results, r)
	}
	return results, nil
}

// recheck aplica a una sesión abierta lo que el dueño del relay cambie en su cuenta.
func (s *server) recheck(x *session) {
	tick := time.NewTicker(s.Recheck)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-x.mux.CloseChan():
			return
		case <-tick.C:
		}
		a, err := s.db.account(s.ctx, x.account.ID)
		switch {
		case errors.Is(err, errToken), errors.Is(err, errDisabled):
			x.bye(err.Error())
			return
		case err != nil:
			if s.ctx.Err() == nil {
				s.Log.Error("repasar una cuenta", "account", x.account.ID, "error", err)
			}
		default:
			x.update(a, s.reserved(a.Limits.Conns))
		}
	}
}

// record guarda el registro de conexiones por tandas, sin frenar a nadie.
func (s *server) record() {
	for v := range s.visits {
		batch := []Visit{v}
	more:
		for len(batch) < visitBatch {
			select {
			case next, ok := <-s.visits:
				if !ok {
					break more
				}
				batch = append(batch, next)
			default:
				break more
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), greetTimeout)
		if err := s.db.addVisits(ctx, batch); err != nil {
			s.Log.Error("guardar el registro de conexiones", "error", err)
		}
		cancel()
	}
}

// housekeeping olvida lo vencido al empezar y cada hora.
func (s *server) housekeeping() {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := s.db.purge(s.ctx, s.Config, time.Now()); err != nil && s.ctx.Err() == nil {
			s.Log.Error("borrar el registro vencido", "error", err)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

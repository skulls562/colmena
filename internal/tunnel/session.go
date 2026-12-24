package tunnel

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"

	"github.com/skulls562/colmena/internal/fault"
	"github.com/skulls562/colmena/internal/tunnel/link"
)

const (
	dialTimeout = 15 * time.Second
	// stableAfter es lo que tiene que durar una conexión para volver a reintentar deprisa.
	stableAfter = 30 * time.Second
	// maxPlayers son los jugadores a la vez por el túnel: ni un relay hostil pasa de ahí.
	maxPlayers = 256
	// refusedWait es la espera mínima cuando el relay dice que no: insistir no lo arregla.
	refusedWait = 5 * time.Minute
)

// traffic cuenta lo que pasa por el túnel.
type traffic struct {
	players atomic.Int64
	in, out atomic.Int64
}

// refused es un «no» del relay con su motivo.
type refused string

func (r refused) Error() string { return explain(string(r)) }

// explain traduce los motivos del relay. Lo que mande y no se conozca no se enseña.
func explain(reason string) string {
	switch reason {
	case "":
		return ""
	case link.ErrCode:
		return "ese código no existe, venció o ya se usó; pide otro al dueño del relay"
	case link.ErrToken:
		return "el relay ya no reconoce a esta Colmena; desvincúlala y empareja otra vez"
	case link.ErrDisabled:
		return "el dueño del relay suspendió esta cuenta"
	case link.ErrVersion:
		return "el relay usa otra versión; actualiza Colmena o el relay"
	case link.ErrReplaced:
		return "otra Colmena se conectó con esta misma vinculación"
	case link.ErrName:
		return "el relay no admite ese nombre; elige otro"
	case link.ErrTaken:
		return "ese nombre ya lo tiene otra persona en este relay; elige otro"
	case link.ErrQuota:
		return "este relay no permite más túneles a tu cuenta"
	}
	return "el relay tuvo un problema"
}

// dial abre el canal cifrado y se presenta.
func dial(ctx context.Context, address string, pin link.Pin, hello link.Hello) (*tls.Conn, link.Welcome, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	var w link.Welcome
	d := tls.Dialer{Config: link.ClientTLS(pin)}
	raw, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		if errors.Is(err, link.ErrPin) {
			return nil, w, link.ErrPin
		}
		return nil, w, errors.New("no se pudo conectar con el relay; comprueba que esté encendido y que su puerto esté abierto")
	}
	conn, _ := raw.(*tls.Conn)
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err = link.Write(conn, hello); err == nil {
		err = link.Read(conn, &w, link.MaxHello)
	}
	switch {
	case err != nil:
		err = errors.New("el relay cortó sin contestar")
	case w.Error != "":
		err = refused(w.Error)
	case !link.ValidDomain(w.Domain) || w.GamePort < 1 || w.GamePort > 65535 || len(w.Account) > 64:
		err = errors.New("el relay contestó algo que no se entiende")
	}
	if err != nil {
		conn.Close()
		return nil, w, err
	}
	return conn, w, conn.SetDeadline(time.Time{})
}

// pair canjea el secreto de un código.
func pair(ctx context.Context, p link.Pairing) (link.Welcome, error) {
	conn, w, err := dial(ctx, p.Address, p.Pin, link.Hello{Version: link.Version, Code: base64.RawURLEncoding.EncodeToString(p.Secret[:])})
	var no refused
	switch {
	case errors.As(err, &no) && string(no) == link.ErrCode:
		return w, fault.Invalid("code", "%v", err)
	case err != nil:
		return w, fault.Unavailable("%v", err)
	}
	conn.Close()
	if w.Token == "" {
		return w, fault.Unavailable("el relay no dio ninguna credencial")
	}
	return w, nil
}

// loop mantiene la sesión hasta que ctx se cancele, cada vez con más calma si falla.
func (s *Service) loop(ctx context.Context, l saved) {
	wait := s.opts.MinBackoff
	for {
		start := time.Now()
		err := s.session(ctx, l)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > stableAfter {
			wait = s.opts.MinBackoff
		}
		pause := wait/2 + rand.N(wait) // para que no vuelvan todas a la vez tras reiniciar un relay
		var no refused
		if errors.As(err, &no) {
			pause = max(pause, min(refusedWait, s.opts.MaxBackoff*5))
		}
		s.opts.Log.Warn("túnel desconectado", "relay", l.Relay, "error", err, "retry_in", pause.Round(time.Millisecond))
		s.mu.Lock()
		s.phase, s.problem, s.open = Connecting, err.Error(), map[string]string{}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		wait = min(wait*2, s.opts.MaxBackoff)
	}
}

// session es una conexión con el relay, de principio a fin.
func (s *Service) session(ctx context.Context, l saved) error {
	token, err := s.opts.Sealer.OpenSecret(sealName, l.Token)
	if err != nil {
		return errors.New("no se pudo descifrar la credencial del relay; desvincúlalo y empareja otra vez")
	}
	conn, w, err := dial(ctx, l.Relay, l.Pin, link.Hello{Version: link.Version, Token: token})
	if err != nil {
		return err
	}
	defer conn.Close()
	mux, err := yamux.Client(link.Guard(conn), link.MuxConfig())
	if err != nil {
		return err
	}
	var work sync.WaitGroup
	defer work.Wait()
	defer mux.Close()
	stop := context.AfterFunc(ctx, func() { mux.Close() })
	defer stop()
	control, err := mux.OpenStream()
	if err != nil {
		return errors.New("el relay cortó la conexión")
	}
	s.mu.Lock()
	s.phase, s.since, s.problem, s.tunnels, s.latency = Connected, time.Now(), "", w.MaxTunnels, 0
	if s.link != nil && (s.link.Domain != w.Domain || s.link.GamePort != w.GamePort) {
		// El dueño del relay cambió su dominio o su puerto: se usa ya, y se guarda al pausar o volver.
		next := *s.link
		next.Domain, next.GamePort = w.Domain, w.GamePort
		s.link = &next
	}
	s.mu.Unlock()
	s.opts.Log.Info("túnel conectado", "relay", l.Relay)
	work.Go(func() { s.receive(ctx, mux, &work) })
	work.Go(func() { s.measure(mux) })
	replies := make(chan error, 1)
	work.Go(func() { replies <- s.listen(control); mux.Close() })
	err = s.announcer(ctx, mux, control)
	mux.Close()
	if reason := <-replies; reason != nil {
		return reason
	}
	return err
}

// listen lee lo que dice el relay por el canal de control. Devuelve su motivo si se despide.
func (s *Service) listen(control net.Conn) error {
	for {
		var r link.Reply
		if err := link.Read(control, &r, link.MaxMessage); err != nil {
			return nil
		}
		if r.Bye != "" {
			return refused(r.Bye)
		}
		s.mu.Lock()
		for _, x := range r.Results {
			if _, asked := s.open[x.Name]; asked {
				s.open[x.Name] = x.Error
			}
		}
		s.mu.Unlock()
	}
}

// pending marca un túnel anunciado del que el relay aún no contestó.
const pending = "pending"

// announcer dice al relay qué túneles hay, al conectar y cada vez que cambian.
func (s *Service) announcer(ctx context.Context, mux *yamux.Session, control net.Conn) error {
	tick := time.NewTicker(s.opts.Refresh) // cubre las instancias que se borran
	defer tick.Stop()
	var last []string
	for first := true; ; first = false {
		names, err := s.names(ctx)
		if err != nil {
			return err
		}
		if first || !slices.Equal(names, last) {
			s.mu.Lock()
			s.open = map[string]string{}
			for _, name := range names {
				s.open[name] = pending
			}
			for p, name := range s.inside { // lo que se deja de publicar, se corta
				if _, still := s.open[name]; !still {
					go p.Close()
				}
			}
			s.mu.Unlock()
			_ = control.SetWriteDeadline(time.Now().Add(dialTimeout))
			if err := link.Write(control, link.Announce{Names: names}); err != nil {
				return errors.New("el relay cortó la conexión")
			}
			last = names
		}
		select {
		case <-mux.CloseChan():
			return errors.New("se cortó la conexión con el relay")
		case <-s.changed:
		case <-tick.C:
		}
	}
}

func (s *Service) names(ctx context.Context) ([]string, error) {
	list, err := s.opts.Store.InstanceTunnels(ctx)
	if err != nil {
		return nil, fmt.Errorf("leer los túneles: %w", err)
	}
	names := []string{}
	for _, t := range list {
		if t.Enabled {
			names = append(names, t.Subdomain)
		}
	}
	return names, nil
}

func (s *Service) measure(mux *yamux.Session) {
	tick := time.NewTicker(s.opts.Ping)
	defer tick.Stop()
	for {
		took, err := mux.Ping()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.latency = max(took, time.Microsecond) // 0 es «aún sin medir»
		s.mu.Unlock()
		select {
		case <-mux.CloseChan():
			return
		case <-tick.C:
		}
	}
}

// receive atiende a los jugadores que manda el relay.
func (s *Service) receive(ctx context.Context, mux *yamux.Session, work *sync.WaitGroup) {
	for {
		stream, err := mux.AcceptStream()
		if err != nil {
			return
		}
		if mux.NumStreams() > 2*maxPlayers {
			// Un canal cerrado aquí sigue ocupando memoria hasta que el relay también lo cierra. Si
			// no lo hace, no es de fiar.
			s.opts.Log.Warn("el relay deja abiertos demasiados canales; se corta la conexión")
			mux.Close()
			return
		}
		full := link.Stream{Stream: stream}
		if s.players.Add(1) > maxPlayers {
			s.players.Add(-1)
			full.Close()
			continue
		}
		work.Go(func() {
			defer s.players.Add(-1)
			defer full.Close()
			s.player(ctx, full)
		})
	}
}

func (s *Service) player(ctx context.Context, stream link.Stream) {
	p, err := link.ReadPlayer(stream, dialTimeout)
	if err != nil {
		s.opts.Log.Warn("el relay mandó un jugador que no se entiende", "error", err)
		return
	}
	list, err := s.opts.Store.InstanceTunnels(ctx)
	if err != nil {
		return
	}
	for _, t := range list {
		if t.Subdomain == p.Tunnel && t.Enabled {
			s.mu.Lock()
			s.inside[p] = p.Tunnel
			s.mu.Unlock()
			defer func() { s.mu.Lock(); defer s.mu.Unlock(); delete(s.inside, p) }()
			s.opts.Serve(&counted{p, &s.traffic}, t.InstanceID, p.From)
			return
		}
	}
}

// counted suma los bytes de un jugador a la cuenta del túnel.
type counted struct {
	*link.Player
	t *traffic
}

func (c *counted) Read(b []byte) (int, error) {
	n, err := c.Player.Read(b)
	c.t.in.Add(int64(n))
	return n, err
}

func (c *counted) Write(b []byte) (int, error) {
	n, err := c.Player.Write(b)
	c.t.out.Add(int64(n))
	return n, err
}

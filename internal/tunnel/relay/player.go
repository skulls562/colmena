package relay

import (
	"context"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/skulls562/colmena/internal/gate/mcwire"
	"github.com/skulls562/colmena/internal/tunnel/link"
)

const (
	awayLabel = "Sin conexión"
	awayText  = "Este servidor no está disponible ahora."
)

// route saca el túnel de la dirección que escribió el jugador: la parte pegada al dominio del
// relay. Lo que haya delante, como un código de invitación, es cosa de la portería.
func (s *server) route(host string) (string, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	rest, ok := strings.CutSuffix(host, "."+s.Domain)
	if !ok {
		return "", false
	}
	name := rest[strings.LastIndexByte(rest, '.')+1:]
	return name, link.ValidName(name)
}

// caller atiende a un jugador de principio a fin.
func (s *server) caller(conn net.Conn, from netip.AddrPort) (rest func()) {
	s.player(conn, from)
	return nil
}

func (s *server) player(conn net.Conn, from netip.AddrPort) {
	within := time.Duration(s.HelloSeconds) * time.Second
	body, err := mcwire.Next(conn, s.HelloBytes, within)
	if err != nil {
		return
	}
	hello, err := mcwire.ParseHandshake(body)
	if err != nil {
		return
	}
	name, ok := s.route(hello.Host)
	if !ok {
		return // quien rastrea direcciones no sabe el nombre: se cierra sin decir nada
	}
	s.mu.Lock()
	x := s.routes[name]
	s.mu.Unlock()
	ip := mcwire.Address(from.Addr())
	// La misma respuesta si el nombre no existe, si está desconectado o si está lleno. También está
	// llena una Colmena que no cierra sus canales: cada uno ocupa memoria aquí hasta que lo hace.
	if x == nil || x.mux.NumStreams() > 2*x.current().Limits.Conns+maxStrays || !s.admit(x.callers, ip, time.Now(), func(ip string) bool { return s.regular(x.account.ID, ip) }) {
		s.away(conn, hello.Next, within)
		return
	}
	defer x.callers.leave(ip)
	stream, err := x.mux.OpenStream()
	if err != nil {
		s.away(conn, hello.Next, within)
		return
	}
	out := link.Stream{Stream: stream}
	defer out.Close()
	_ = out.SetWriteDeadline(time.Now().Add(within))
	to, _ := conn.LocalAddr().(*net.TCPAddr)
	if to == nil || link.WritePlayer(out, from, to.AddrPort(), name) != nil {
		return
	}
	if _, err := out.Write(hello.Encode()); err != nil {
		return
	}
	v := Visit{Account: x.account.ID, Name: name, Start: time.Now()}
	if s.KeepIPHours > 0 {
		v.IP = ip
	}
	v.In, v.Out = s.pipe(conn, out, x.bandwidth)
	v.End = time.Now()
	select {
	case s.visits <- v:
	default: // el disco no da abasto: se pierde el registro, no la partida
	}
}

func (s *server) away(conn net.Conn, next int, within time.Duration) {
	if next == mcwire.Status {
		mcwire.AnswerStatus(conn, within, awayLabel, awayText)
		return
	}
	if _, err := mcwire.Next(conn, s.HelloBytes, within); err != nil {
		return
	}
	mcwire.Refuse(conn, awayText)
	mcwire.Linger(conn)
}

// pipe une al jugador con Colmena hasta que uno termine o calle demasiado. Devuelve los bytes que
// mandó y los que recibió.
func (s *server) pipe(player, colmena net.Conn, bandwidth *rate.Limiter) (in, out int64) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	idle := time.Duration(s.IdleSeconds) * time.Second
	_, _ = player.SetDeadline(time.Time{}), colmena.SetDeadline(time.Time{})
	var sent, received atomic.Int64
	done := make(chan struct{}, 2)
	go func() {
		relayBytes(ctx, colmena, player, bandwidth, idle, &sent)
		done <- struct{}{}
	}()
	go func() {
		relayBytes(ctx, player, colmena, bandwidth, idle, &received)
		done <- struct{}{}
	}()
	<-done
	limit := time.Now().Add(mcwire.Farewell)
	_, _ = player.SetDeadline(limit), colmena.SetDeadline(limit)
	timer := time.AfterFunc(mcwire.Farewell, cancel) // por si espera su turno de ancho de banda
	defer timer.Stop()
	<-done
	return sent.Load(), received.Load()
}

// relayBytes copia en un sentido. Al terminar avisa a quien recibe de que no hay más.
func relayBytes(ctx context.Context, dst, src net.Conn, bandwidth *rate.Limiter, idle time.Duration, count *atomic.Int64) {
	defer mcwire.CloseWrite(dst)
	buf := make([]byte, chunk)
	for ctx.Err() == nil {
		watch := time.AfterFunc(idle, func() { _ = src.SetReadDeadline(time.Now()) })
		n, err := src.Read(buf)
		watch.Stop()
		if n > 0 {
			if bandwidth.WaitN(ctx, n) != nil {
				return
			}
			watch := time.AfterFunc(idle, func() { _ = dst.SetWriteDeadline(time.Now()) })
			_, werr := dst.Write(buf[:n])
			watch.Stop()
			if werr != nil {
				return
			}
			count.Add(int64(n))
		}
		if err != nil {
			if err != io.EOF {
				cutShort(src, dst)
			}
			return
		}
	}
}

// cutShort se llama cuando una lectura no acabó bien: quien callaba o se cayó no merece espera.
func cutShort(conns ...net.Conn) {
	for _, c := range conns {
		_ = c.SetReadDeadline(time.Now())
	}
}

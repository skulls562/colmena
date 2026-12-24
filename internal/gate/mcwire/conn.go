package mcwire

import (
	"io"
	"net"
	"net/netip"
	"time"
)

const (
	// Farewell es lo que se espera a que un mensaje de despedida llegue antes de cerrar.
	Farewell    = time.Second
	maxLeftover = 64 << 10
	// maxQuestion es lo que puede ocupar la pregunta de estado o el ping.
	maxQuestion = 64
)

// Address es cómo se identifica a un jugador por su dirección: entera en IPv4 y por su red /64 en
// IPv6, donde cada casa tiene una y los equipos cambian de número a diario dentro de ella.
func Address(a netip.Addr) string {
	a = a.Unmap().WithZone("")
	if a.Is4() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}

// Next lee el siguiente paquete de una conexión, con su plazo.
func Next(conn net.Conn, limit int, within time.Duration) ([]byte, error) {
	if err := conn.SetDeadline(time.Now().Add(within)); err != nil {
		return nil, err
	}
	return ReadPacket(conn, limit)
}

// AnswerStatus contesta a la lista de servidores de un cliente que ya saludó, sin molestar al
// servidor real.
func AnswerStatus(conn net.Conn, within time.Duration, label, motd string) {
	if _, err := Next(conn, maxQuestion, within); err != nil { // la pregunta, sin datos
		return
	}
	if _, err := conn.Write(StatusReply(label, motd)); err != nil {
		return
	}
	ping, err := Next(conn, maxQuestion, within)
	if err != nil {
		return
	}
	// La respuesta al ping es idéntica al ping.
	_, _ = conn.Write(append(AppendVarint(nil, int32(len(ping))), ping...))
	Linger(conn)
}

// Refuse despide a quien intenta entrar. Después hay que llamar a Linger.
func Refuse(conn net.Conn, message string) {
	_, _ = conn.Write(Disconnect(message)) // si falla, ya se fue
	CloseWrite(conn)
}

// CloseWrite avisa de que no se va a escribir más, si la conexión lo permite.
func CloseWrite(conn net.Conn) {
	if c, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = c.CloseWrite() // si falla, la conexión ya cayó
	}
}

// Linger espera un momento a que el otro lado cierre. Cerrar con datos suyos sin leer cortaría en
// seco y podría perder la despedida.
func Linger(conn net.Conn) {
	CloseWrite(conn)
	if conn.SetDeadline(time.Now().Add(Farewell)) == nil {
		_, _ = io.CopyN(io.Discard, conn, maxLeftover)
	}
}

// Package link es lo que hablan entre sí Colmena y un relay: el código para emparejarse, el canal
// cifrado con la clave del relay fijada, los mensajes de control y cómo viaja cada jugador.
//
// Colmena abre una conexión TLS 1.3 hacia el relay y se presenta (Hello). Si es una sesión, encima
// corre yamux: el primer canal, que abre Colmena, es el de control, y por cada jugador el relay
// abre otro que empieza con una cabecera PROXY v2 con la dirección real y el nombre del túnel.
package link

import (
	"bufio"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/yamux"
	"github.com/pires/go-proxyproto"
	"golang.org/x/time/rate"
)

const (
	// Version es la de este protocolo. Un relay solo atiende la suya.
	Version = 1
	alpn    = "colmena-relay/1"

	// MaxHello y MaxMessage son lo más que ocupa un mensaje antes y después de presentarse.
	MaxHello   = 1 << 10
	MaxMessage = 16 << 10

	// CodeSize y TokenSize son los bytes al azar de un código y de una credencial.
	CodeSize  = 16
	TokenSize = 32

	// DefaultGamePort es el de Minecraft: con él, a los jugadores les basta el nombre.
	DefaultGamePort = 25565

	serverName = "colmena-relay"
	pairPrefix = "colmena-"
	maxAddress = 260
)

// Motivos por los que un relay no atiende.
const (
	ErrCode     = "bad_code"     // el código no existe, venció o ya se usó
	ErrToken    = "bad_token"    // la cuenta no existe
	ErrDisabled = "disabled"     // el dueño del relay la suspendió
	ErrVersion  = "bad_version"  // hablan versiones distintas
	ErrReplaced = "replaced"     // otra Colmena se conectó con la misma credencial
	ErrName     = "bad_name"     // nombre de túnel no válido o reservado
	ErrTaken    = "name_taken"   // lo tiene otra cuenta
	ErrQuota    = "too_many"     // más túneles de los que permite la cuenta
	ErrInternal = "relay_failed" // algo falló en el relay
)

// Hello es lo primero que dice Colmena: Code para emparejarse o Token para abrir una sesión.
type Hello struct {
	Version int    `json:"version"`
	Code    string `json:"code,omitempty"`
	Token   string `json:"token,omitempty"`
}

// Welcome es la respuesta. Con Error, el relay cierra.
type Welcome struct {
	Error string `json:"error,omitempty"`
	// Token es la credencial recién creada; solo al emparejarse.
	Token string `json:"token,omitempty"`
	// Account es el identificador público de la cuenta.
	Account string `json:"account,omitempty"`
	// Domain y GamePort forman la dirección de los jugadores: <túnel>.<Domain>:<GamePort>.
	Domain   string `json:"domain,omitempty"`
	GamePort int    `json:"game_port,omitempty"`
	// MaxTunnels es cuántos nombres puede tener la cuenta.
	MaxTunnels int `json:"max_tunnels,omitempty"`
}

// Announce son todos los túneles que Colmena quiere tener abiertos; reemplaza a los anteriores.
type Announce struct {
	Names []string `json:"names"`
}

// Reply contesta a un Announce o, con Bye, avisa de que el relay va a cerrar.
type Reply struct {
	Results []Result `json:"results,omitempty"`
	Bye     string   `json:"bye,omitempty"`
}

// Result dice si un túnel quedó abierto.
type Result struct {
	Name  string `json:"name"`
	Error string `json:"error,omitempty"`
}

// Write manda un mensaje: su tamaño y su JSON.
func Write(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), data...))
	return err
}

// Read lee un mensaje de hasta limit bytes, sin pasarse ni uno de lo que ocupa.
func Read(r io.Reader, v any, limit uint32) error {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return err
	}
	size := binary.BigEndian.Uint32(head[:])
	if size == 0 || size > limit {
		return errors.New("mensaje de tamaño no válido")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return errors.New("mensaje no válido")
	}
	return nil
}

// Pin es la huella de la clave pública de un relay.
type Pin [sha256.Size]byte

// PinOf calcula la huella de la clave de un certificado.
func PinOf(cert *tls.Certificate) (Pin, error) {
	if cert.Leaf == nil {
		return Pin{}, errors.New("el certificado no está leído")
	}
	return sha256.Sum256(cert.Leaf.RawSubjectPublicKeyInfo), nil
}

// ServerTLS es la configuración del canal en el relay.
func ServerTLS(cert tls.Certificate) *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13, NextProtos: []string{alpn}, SessionTicketsDisabled: true}
}

// ErrPin indica que quien contesta no es el relay con el que se emparejó.
var ErrPin = errors.New("la clave del relay no es la del emparejamiento: puede que alguien se haga pasar por él o que lo reinstalaran")

// ClientTLS es la configuración del canal en Colmena. No usa autoridades de certificación: solo
// acepta la clave que venía en el código de emparejamiento, que TLS obliga al relay a demostrar.
func ClientTLS(pin Pin) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, NextProtos: []string{alpn}, ServerName: serverName,
		InsecureSkipVerify: true, // VerifyConnection comprueba algo más estricto que una autoridad
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return ErrPin
			}
			got := sha256.Sum256(s.PeerCertificates[0].RawSubjectPublicKeyInfo)
			if subtle.ConstantTimeCompare(got[:], pin[:]) != 1 {
				return ErrPin
			}
			if s.NegotiatedProtocol != alpn {
				return errors.New("quien contesta no es un relay de Colmena")
			}
			return nil
		},
	}
}

// Pairing es lo que lleva un código de emparejamiento: dónde está el relay, cómo reconocerlo y un
// secreto que sirve una vez.
type Pairing struct {
	Address string
	Pin     Pin
	Secret  [CodeSize]byte
}

// String lo escribe en una sola palabra para copiar y pegar.
func (p Pairing) String() string {
	raw := append([]byte{Version}, p.Pin[:]...)
	raw = append(append(raw, p.Secret[:]...), p.Address...)
	return pairPrefix + base64.RawURLEncoding.EncodeToString(raw)
}

var errPairing = errors.New("ese código no está completo; cópialo entero, desde «colmena-»")

// ParsePairing lee un código de emparejamiento.
func ParsePairing(text string) (Pairing, error) {
	text, ok := strings.CutPrefix(strings.TrimSpace(text), pairPrefix)
	raw, err := base64.RawURLEncoding.DecodeString(text)
	const fixed = 1 + sha256.Size + CodeSize
	if !ok || err != nil || len(raw) <= fixed || len(raw) > fixed+maxAddress || raw[0] != Version {
		return Pairing{}, errPairing
	}
	p := Pairing{Address: string(raw[fixed:])}
	copy(p.Pin[:], raw[1:])
	copy(p.Secret[:], raw[1+sha256.Size:])
	if !ValidAddress(p.Address) {
		return Pairing{}, errPairing
	}
	return p, nil
}

var (
	name   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{1,30}[a-z0-9])$`)
	domain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	// reserved son nombres que confundirían a un jugador o que el dueño del relay puede querer.
	reserved = map[string]bool{
		"www": true, "mail": true, "smtp": true, "imap": true, "ftp": true, "ns1": true, "ns2": true, "dns": true, "api": true, "admin": true, "root": true,
		"panel": true, "relay": true, "control": true, "status": true, "colmena": true, "autoconfig": true, "autodiscover": true, "localhost": true,
	}
)

// ValidName dice si sirve como nombre de túnel: de 3 a 32 letras minúsculas, números o guiones.
func ValidName(s string) bool {
	return name.MatchString(s) && !reserved[s] && !strings.HasPrefix(s, "xn--")
}

// ValidDomain dice si es un nombre de dominio.
func ValidDomain(s string) bool { return len(s) <= 200 && domain.MatchString(s) }

// ValidAddress dice si es «nombre:puerto» o «ip:puerto».
func ValidAddress(s string) bool {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return false
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Zone() == ""
	}
	return ValidDomain(host)
}

// PlayerAddress es la dirección que escribe un jugador para llegar a un túnel.
func PlayerAddress(name, domain string, port int) string {
	host := name + "." + domain
	if port == DefaultGamePort {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

const (
	muxHeader = 12 // versión, tipo, señales (2), canal (4) y longitud (4)
	muxData   = 0
	muxPing   = 2
	muxSYN    = 1
	// pingsPerSecond sobra para el pulso y la medida de latencia, que son uno cada 15 o 20 segundos.
	pingsPerSecond = 2
	pingBurst      = 20
)

// guard vigila lo que llega antes de dárselo a yamux, que por cada ping que recibe abre una tarea sin
// límite: quien mandara millones sin leer las respuestas agotaría la memoria.
type guard struct {
	net.Conn
	pings *rate.Limiter
	head  [muxHeader]byte
	have  int    // bytes de la cabecera ya vistos
	skip  uint64 // bytes de datos que faltan por pasar
}

// Guard prepara una conexión para usarla con yamux.
func Guard(conn net.Conn) net.Conn {
	return &guard{Conn: conn, pings: rate.NewLimiter(pingsPerSecond, pingBurst)}
}

var errPings = errors.New("el otro lado manda demasiados pings")

func (g *guard) Read(b []byte) (int, error) {
	n, err := g.Conn.Read(b)
	for seen := b[:n]; len(seen) > 0; {
		if g.skip > 0 {
			pass := min(g.skip, uint64(len(seen)))
			g.skip -= pass
			seen = seen[pass:]
			continue
		}
		c := copy(g.head[g.have:], seen)
		g.have += c
		seen = seen[c:]
		if g.have < muxHeader {
			break
		}
		g.have = 0
		switch flags := binary.BigEndian.Uint16(g.head[2:]); g.head[1] {
		case muxData:
			g.skip = uint64(binary.BigEndian.Uint32(g.head[8:]))
		case muxPing:
			if flags&muxSYN != 0 && !g.pings.Allow() {
				return 0, errPings
			}
		}
	}
	return n, err
}

// MuxConfig es la configuración de yamux en los dos lados.
func MuxConfig() *yamux.Config {
	c := yamux.DefaultConfig()
	c.KeepAliveInterval = 20 * time.Second
	c.StreamCloseTimeout = time.Minute
	c.LogOutput = io.Discard // sus avisos no dicen nada que no llegue como error
	return c
}

// Stream es un canal de yamux que se puede cerrar solo de escritura, como una conexión TCP.
type Stream struct{ *yamux.Stream }

// CloseWrite avisa de que no se va a escribir más.
func (s Stream) CloseWrite() error { return s.Stream.Close() }

// Close cierra del todo. El de yamux dejaría seguir leyendo lo que el otro lado mande.
func (s Stream) Close() error {
	err := s.Stream.Close()
	return errors.Join(err, s.SetDeadline(time.Now()))
}

// WritePlayer presenta a un jugador: de dónde viene y a qué túnel va.
func WritePlayer(w io.Writer, from, to netip.AddrPort, tunnel string) error {
	h := proxyproto.HeaderProxyFromAddrs(2, tcpAddr(from), tcpAddr(to))
	if err := h.SetTLVs([]proxyproto.TLV{{Type: proxyproto.PP2_TYPE_AUTHORITY, Value: []byte(tunnel)}}); err != nil {
		return err
	}
	_, err := h.WriteTo(w)
	return err
}

// tcpAddr pasa las dos direcciones a IPv6: una cabecera no admite mezclar familias.
func tcpAddr(a netip.AddrPort) *net.TCPAddr {
	ip := a.Addr().Unmap().As16()
	return &net.TCPAddr{IP: ip[:], Port: int(a.Port())}
}

// Player es un jugador que llegó por el relay. Se lee por r porque la cabecera se leyó con él.
type Player struct {
	Stream
	r      *bufio.Reader
	From   netip.Addr
	Tunnel string
}

func (p *Player) Read(b []byte) (int, error) { return p.r.Read(b) }

// ReadPlayer lee la presentación. Solo se usa con canales del relay emparejado.
func ReadPlayer(s Stream, within time.Duration) (*Player, error) {
	if err := s.SetReadDeadline(time.Now().Add(within)); err != nil {
		return nil, err
	}
	p := &Player{Stream: s, r: bufio.NewReader(s)}
	h, err := proxyproto.Read(p.r)
	if err != nil {
		return nil, fmt.Errorf("leer de dónde viene el jugador: %w", err)
	}
	source, _, ok := h.TCPAddrs()
	if h.Version != 2 || !h.Command.IsProxy() || !ok {
		return nil, errors.New("cabecera de jugador no válida")
	}
	if p.From, ok = netip.AddrFromSlice(source.IP); !ok {
		return nil, errors.New("cabecera de jugador sin dirección")
	}
	p.From = p.From.Unmap()
	tlvs, err := h.TLVs()
	if err != nil {
		return nil, err
	}
	for _, t := range tlvs {
		if t.Type == proxyproto.PP2_TYPE_AUTHORITY {
			p.Tunnel = string(t.Value)
		}
	}
	if !ValidName(p.Tunnel) {
		return nil, errors.New("cabecera de jugador sin túnel")
	}
	return p, s.SetReadDeadline(time.Time{})
}

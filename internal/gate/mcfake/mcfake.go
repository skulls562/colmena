// Package mcfake son un servidor y un cliente de Minecraft de mentira que hablan lo mínimo del
// protocolo: estado y principio de la entrada. Solo se usa en pruebas.
package mcfake

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pires/go-proxyproto"

	"github.com/skulls562/colmena/internal/gate/mcwire"
)

const patience = 10 * time.Second

// Login es una entrada que llegó al servidor, tal como la leyó.
type Login struct {
	// From es de dónde viene para el servidor.
	From               string
	Host, Loader, Name string
	Raw                []byte
}

// Server es un servidor que enseña su MOTD, saluda a quien entra y le repite lo que diga.
type Server struct {
	Port int
	MOTD string

	mu     sync.Mutex
	logins []Login
	conns  map[net.Conn]bool
	l      net.Listener
}

// Serve abre un servidor en un puerto libre de este equipo.
func Serve(t testing.TB, motd string) *Server { t.Helper(); return ServeOn(t, 0, motd) }

// ServeOn abre un servidor en un puerto de este equipo; 0 elige uno libre.
func ServeOn(t testing.TB, port int, motd string) *Server {
	t.Helper()
	return serve(t, port, motd, false)
}

// ServeProxied es como ServeOn, pero corta a quien no empiece con una cabecera PROXY, como Paper.
func ServeProxied(t testing.TB, port int, motd string) *Server {
	t.Helper()
	return serve(t, port, motd, true)
}

func serve(t testing.TB, port int, motd string, proxied bool) *Server {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	if proxied {
		l = &proxyproto.Listener{Listener: l, ConnPolicy: func(proxyproto.ConnPolicyOptions) (proxyproto.Policy, error) { return proxyproto.REQUIRE, nil }}
	}
	s := &Server{Port: l.Addr().(*net.TCPAddr).Port, MOTD: motd, l: l, conns: map[net.Conn]bool{}}
	t.Cleanup(s.Close)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns[c] = true
			s.mu.Unlock()
			go s.handle(c)
		}
	}()
	return s
}

// Close corta el servidor y a quien esté dentro.
func (s *Server) Close() {
	s.l.Close()
	s.KickAll()
}

// KickAll corta a quien esté dentro.
func (s *Server) KickAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		c.Close()
	}
	s.conns = map[net.Conn]bool{}
}

// Logins son las entradas que ha visto.
func (s *Server) Logins() []Login {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Login{}, s.logins...)
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	body, err := mcwire.ReadPacket(c, 1<<16)
	if err != nil {
		return
	}
	h, err := mcwire.ParseHandshake(body)
	if err != nil {
		return
	}
	if h.Next == mcwire.Status {
		if _, err := mcwire.ReadPacket(c, 16); err != nil {
			return
		}
		_, _ = c.Write(mcwire.StatusReply("real", s.MOTD))
		if ping, err := mcwire.ReadPacket(c, 16); err == nil {
			_, _ = c.Write(append(mcwire.AppendVarint(nil, int32(len(ping))), ping...))
		}
		return
	}
	login, err := mcwire.ReadPacket(c, 1<<16)
	if err != nil {
		return
	}
	name, _, err := mcwire.ParseLogin(login)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.logins = append(s.logins, Login{From: c.RemoteAddr().String(), Host: h.Host, Loader: h.Loader, Name: name, Raw: append(append([]byte{}, body...), login...)})
	s.mu.Unlock()
	fmt.Fprintf(c, "HOLA %s\n", name)
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if strings.TrimSpace(line) == "echame" {
			fmt.Fprint(c, "ADIOS\n")
			return
		}
		fmt.Fprint(c, line)
	}
}

// Dialer es un cliente de Minecraft.
type Dialer struct {
	// Address es a dónde se conecta y Host, lo que el jugador escribió; vacío usa Address.
	Address, Host string
	// From es la dirección de este equipo desde la que sale, como 127.0.0.2; vacía, cualquiera.
	From string
}

// Dial conecta sin decir nada.
func (d Dialer) Dial() (net.Conn, error) {
	nd := net.Dialer{Timeout: patience}
	if d.From != "" {
		nd.LocalAddr = &net.TCPAddr{IP: net.ParseIP(d.From)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	c, err := nd.DialContext(ctx, "tcp", d.Address)
	if err != nil {
		return nil, err
	}
	return c, c.SetDeadline(time.Now().Add(patience))
}

// Hello es el saludo de un cliente: la dirección va tal cual, también con datos colados.
func Hello(host string, next int32) []byte {
	b := mcwire.AppendString(mcwire.AppendVarint(nil, 770), host)
	b = binary.BigEndian.AppendUint16(b, 25565)
	return mcwire.Packet(0, mcwire.AppendVarint(b, next))
}

// LoginStart es el paquete con el que se pide entrar.
func LoginStart(name string) []byte {
	return mcwire.Packet(0, append(mcwire.AppendString(nil, name), make([]byte, 16)...))
}

func (d Dialer) host() string {
	if d.Host != "" {
		return d.Host
	}
	h, _, _ := net.SplitHostPort(d.Address)
	return h
}

// text lee el texto JSON de un paquete.
func text(r io.Reader) (string, error) {
	body, err := mcwire.ReadPacket(r, 1<<20)
	if err != nil {
		return "", err
	}
	br := bytes.NewReader(body)
	id, err1 := binary.ReadUvarint(br)
	size, err2 := binary.ReadUvarint(br)
	if err := errors.Join(err1, err2); err != nil || id != 0 || int(size) != br.Len() {
		return "", errors.Join(errors.New("respuesta rara"), err)
	}
	out, err := io.ReadAll(br)
	return string(out), err
}

// Ping pregunta el estado y devuelve el MOTD, tras comprobar que el ping vuelve igual.
func (d Dialer) Ping() (string, error) {
	c, err := d.Dial()
	if err != nil {
		return "", err
	}
	defer c.Close()
	if _, err := c.Write(append(Hello(d.host(), mcwire.Status), 1, 0)); err != nil {
		return "", err
	}
	raw, err := text(c)
	if err != nil {
		return "", err
	}
	ping := mcwire.Packet(1, []byte("12345678"))
	if _, err := c.Write(ping); err != nil {
		return "", err
	}
	pong := make([]byte, len(ping))
	if _, err := io.ReadFull(c, pong); err != nil || !bytes.Equal(ping, pong) {
		return "", fmt.Errorf("el pong no es igual al ping: % x %w", pong, err)
	}
	// La descripción es un objeto o, en algunos servidores, un texto suelto.
	var v struct{ Description json.RawMessage }
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return "", err
	}
	var t mcwire.Text
	if json.Unmarshal(v.Description, &t) == nil {
		return t.Text, nil
	}
	return strings.Trim(string(v.Description), `"`), nil
}

// Joined es una entrada: dentro, o despedida con un mensaje.
type Joined struct {
	net.Conn
	r *bufio.Reader
	// Kicked es el motivo si no lo dejaron pasar.
	Kicked string
}

// Say manda una línea y devuelve la respuesta.
func (j *Joined) Say(line string) (string, error) {
	if _, err := fmt.Fprintln(j, line); err != nil {
		return "", err
	}
	got, err := j.r.ReadString('\n')
	return strings.TrimSpace(got), err
}

// Join intenta entrar con un nombre en un Server de este paquete.
func (d Dialer) Join(name string) (*Joined, error) {
	c, err := d.Dial()
	if err != nil {
		return nil, err
	}
	if _, err := c.Write(append(Hello(d.host(), mcwire.Login), LoginStart(name)...)); err != nil {
		c.Close()
		return nil, err
	}
	j := &Joined{Conn: c, r: bufio.NewReader(c)}
	first, err := j.r.Peek(1)
	if err != nil {
		c.Close()
		return nil, err
	}
	if first[0] == 'H' { // «HOLA», no el principio de un paquete de este tamaño
		_, err = j.r.ReadString('\n')
		return j, err
	}
	raw, err := text(j.r)
	if err != nil {
		c.Close()
		return nil, err
	}
	var t mcwire.Text
	err = json.Unmarshal([]byte(raw), &t)
	j.Kicked = t.Text
	c.Close()
	return j, err
}

package players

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
	"net/netip"
	"strconv"
	"time"

	"github.com/skulls562/colmena/internal/gate/mcwire"
)

const (
	// pingTimeout acota todo el intercambio: el servidor puede estar arrancando y no contestar.
	pingTimeout = 2 * time.Second
	// maxStatus es lo más que se lee de la respuesta; el icono del servidor ya ocupa decenas de KB.
	maxStatus = 256 << 10
)

// Status es lo que un servidor dice de sí mismo cuando se le pregunta por la lista de servidores.
type Status struct {
	Online int
	Max    int
	// Sample son los nombres que el servidor enseña, ya validados; no tienen por qué ser todos.
	Sample  []string
	Version string
	// Latency es lo que tardó en contestar.
	Latency time.Duration
}

// Ping pregunta a un servidor de Minecraft Java por su estado (el mismo protocolo que usa la lista
// de servidores del juego). Todo lo que contesta es dato no confiable: se acota y se valida.
//
// proxied dice que ese servidor exige antes una cabecera PROXY (ver mcwire.ProxyHeader).
func Ping(ctx context.Context, address string, port int, proxied bool) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	var d net.Dialer
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(address, strconv.Itoa(port)))
	if err != nil {
		return Status{}, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	handshake := varint(0)
	handshake = append(handshake, varint(-1)...) // versión de protocolo: «no lo sé»
	handshake = appendString(handshake, address)
	handshake = binary.BigEndian.AppendUint16(handshake, uint16(port))
	handshake = append(handshake, varint(1)...) // siguiente paso: estado
	var hello []byte
	if proxied {
		if hello, err = mcwire.ProxyHeader(netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), 0), port); err != nil {
			return Status{}, err
		}
	}
	hello = append(append(hello, varint(len(handshake))...), handshake...)
	if _, err := conn.Write(append(hello, 1, 0)); err != nil {
		return Status{}, err
	}
	body, err := readStatus(bufio.NewReader(conn))
	if err != nil {
		return Status{}, err
	}
	s, err := parseStatus(body)
	s.Latency = time.Since(start)
	return s, err
}

func readStatus(r *bufio.Reader) ([]byte, error) {
	size, err := readVarint(r)
	if err != nil || size < 2 || size > maxStatus {
		return nil, errors.New("respuesta no válida")
	}
	packet, err := io.ReadAll(io.LimitReader(r, int64(size)))
	if err != nil || len(packet) != size {
		return nil, errors.New("respuesta cortada")
	}
	br := bufio.NewReader(bytes.NewReader(packet))
	if id, err := readVarint(br); err != nil || id != 0 {
		return nil, errors.New("respuesta inesperada")
	}
	n, err := readVarint(br)
	if err != nil || n < 2 || n > size {
		return nil, errors.New("respuesta no válida")
	}
	text := make([]byte, n)
	if _, err := io.ReadFull(br, text); err != nil {
		return nil, errors.New("respuesta cortada")
	}
	return text, nil
}

func parseStatus(body []byte) (Status, error) {
	var raw struct {
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
		Players struct {
			Max    int `json:"max"`
			Online int `json:"online"`
			Sample []struct {
				Name string `json:"name"`
			} `json:"sample"`
		} `json:"players"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Status{}, fmt.Errorf("respuesta no válida: %w", err)
	}
	s := Status{Online: max(0, min(raw.Players.Online, 1_000_000)), Max: max(0, min(raw.Players.Max, 1_000_000)), Version: Sanitize(raw.Version.Name, 40)}
	for _, p := range raw.Players.Sample[:min(len(raw.Players.Sample), 50)] {
		if ValidName(p.Name) {
			s.Sample = append(s.Sample, p.Name)
		}
	}
	return s, nil
}

func varint(v int) []byte {
	u := uint32(int32(v))
	var out []byte
	for {
		b := byte(u & 0x7f)
		u >>= 7
		if u != 0 {
			out = append(out, b|0x80)
			continue
		}
		return append(out, b)
	}
}

func appendString(b []byte, s string) []byte {
	return append(append(b, varint(len(s))...), s...)
}

func readVarint(r io.ByteReader) (int, error) {
	var v uint32
	for i := range 5 {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		v |= uint32(b&0x7f) << (7 * i)
		if b&0x80 == 0 {
			return int(int32(v)), nil
		}
	}
	return 0, errors.New("número demasiado largo")
}

// Package mcwire lee y escribe lo mínimo del protocolo de Minecraft (Java) que hace falta para
// decidir si una conexión pasa: el saludo, el nombre con el que se entra y las respuestas de
// estado y de despedida. Lo usan la portería y el relay. Todo lo que lee viene de desconocidos.
package mcwire

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Intención con la que se conecta un cliente.
const (
	Status   = 1
	Login    = 2
	Transfer = 3
)

const (
	maxVarint = 5
	// maxLength es cuántos bytes puede ocupar la longitud de un paquete.
	maxLength = 3
	maxHost   = 255
)

var (
	// ErrFormat indica que lo recibido no es el protocolo de Minecraft o no respeta los límites.
	ErrFormat = errors.New("no es una conexión de Minecraft válida")

	name = regexp.MustCompile(`^\.?[A-Za-z0-9_]{1,16}$`)
	// loaderMark es la marca con la que un cliente de Forge o NeoForge dice en el saludo qué
	// cargador usa. Sin ella esos servidores lo rechazan.
	loaderMark = regexp.MustCompile(`^(?:FML|FORGE)[0-9]{0,2}$`)
)

// ValidName dice si es un nombre de jugador de Java, o de Bedrock con el punto de Floodgate.
func ValidName(s string) bool { return name.MatchString(s) }

// AppendVarint añade un número en el formato de Minecraft.
func AppendVarint(b []byte, v int32) []byte { return binary.AppendUvarint(b, uint64(uint32(v))) }

// AppendString añade un texto con su longitud delante.
func AppendString(b []byte, s string) []byte { return append(AppendVarint(b, int32(len(s))), s...) }

// Packet arma un paquete: longitud, identificador y datos.
func Packet(id int32, data []byte) []byte {
	body := append(AppendVarint(nil, id), data...)
	return append(AppendVarint(nil, int32(len(body))), body...)
}

// cursor recorre el cuerpo de un paquete. Tras un error no avanza y todo da cero.
type cursor struct {
	b   []byte
	bad bool
}

func (c *cursor) varint() int32 {
	var v uint32
	for i := range maxVarint {
		if c.bad || i >= len(c.b) {
			break
		}
		x := c.b[i]
		if i == maxVarint-1 && x > 0x0f { // no cabe en 32 bits
			break
		}
		v |= uint32(x&0x7f) << (7 * i)
		if x&0x80 == 0 {
			c.b = c.b[i+1:]
			return int32(v)
		}
	}
	c.bad = true
	return 0
}

func (c *cursor) take(n int) []byte {
	if c.bad || n < 0 || n > len(c.b) {
		c.bad = true
		return nil
	}
	out := c.b[:n]
	c.b = c.b[n:]
	return out
}

func (c *cursor) text() string {
	s := string(c.take(int(c.varint())))
	c.bad = c.bad || !utf8.ValidString(s)
	return s
}

// ReadPacket lee un paquete de hasta limit bytes y devuelve su cuerpo. Lee justo lo que ocupa: lo
// que venga detrás queda en r.
func ReadPacket(r io.Reader, limit int) ([]byte, error) {
	var head [maxLength]byte
	for i := range head {
		if _, err := io.ReadFull(r, head[i:i+1]); err != nil {
			return nil, err
		}
		if head[i]&0x80 != 0 {
			continue
		}
		c := cursor{b: head[:i+1]}
		size := int(c.varint())
		if size < 1 || size > limit {
			return nil, ErrFormat
		}
		body := make([]byte, size)
		_, err := io.ReadFull(r, body)
		return body, err
	}
	return nil, ErrFormat
}

// Handshake es el saludo con el que empieza toda conexión.
type Handshake struct {
	Protocol int32
	// Host es la dirección que escribió el jugador, sin lo que venga colado detrás.
	Host string
	// Loader es la marca del cargador de mods del cliente, vacía si no trae una conocida.
	Loader string
	Port   uint16
	Next   int
}

// ParseHandshake interpreta el cuerpo del primer paquete.
func ParseHandshake(body []byte) (Handshake, error) {
	c := cursor{b: body}
	id := c.varint()
	h := Handshake{Protocol: c.varint()}
	address := c.text()
	port := c.take(2)
	h.Next = int(c.varint())
	if c.bad || id != 0 || len(c.b) != 0 || h.Next < Status || h.Next > Transfer {
		return Handshake{}, ErrFormat
	}
	h.Port = binary.BigEndian.Uint16(port)
	// Detrás de un \0 los servidores que confían en un proxy leen la dirección y la identidad del
	// jugador: dejarlo pasar permitiría hacerse pasar por cualquiera.
	var extra string
	h.Host, extra, _ = strings.Cut(address, "\x00")
	if len(h.Host) > maxHost {
		return Handshake{}, ErrFormat
	}
	if mark, _, _ := strings.Cut(extra, "\x00"); loaderMark.MatchString(mark) {
		h.Loader = mark
	}
	return h, nil
}

// Encode vuelve a armar el saludo solo con lo que se entendió.
func (h Handshake) Encode() []byte {
	host := h.Host
	if h.Loader != "" {
		host += "\x00" + h.Loader + "\x00"
	}
	data := AppendString(AppendVarint(nil, h.Protocol), host)
	data = binary.BigEndian.AppendUint16(data, h.Port)
	return Packet(0, AppendVarint(data, int32(h.Next)))
}

// ParseLogin saca el nombre del paquete con el que se pide entrar y lo devuelve armado de nuevo,
// para que el servidor lea exactamente el nombre que se comprobó.
func ParseLogin(body []byte) (player string, packet []byte, err error) {
	c := cursor{b: body}
	id := c.varint()
	player = c.text()
	if c.bad || id != 0 || !ValidName(player) {
		return "", nil, ErrFormat
	}
	return player, Packet(0, append(AppendString(nil, player), c.b...)), nil
}

// Text es un mensaje del juego.
type Text struct {
	Text  string `json:"text"`
	Color string `json:"color,omitempty"`
}

func jsonPacket(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // solo se usa con los tipos de este paquete
	}
	return Packet(0, AppendString(nil, string(data)))
}

// Disconnect despide a quien intenta entrar, con un mensaje.
func Disconnect(message string) []byte { return jsonPacket(Text{message, "yellow"}) }

// StatusReply es lo que se ve en la lista de servidores. No enseña versión ni jugadores.
func StatusReply(label, motd string) []byte {
	type version struct {
		Name     string `json:"name"`
		Protocol int    `json:"protocol"`
	}
	type players struct {
		Max    int `json:"max"`
		Online int `json:"online"`
	}
	return jsonPacket(struct {
		Version     version `json:"version"`
		Players     players `json:"players"`
		Description Text    `json:"description"`
	}{version{label, -1}, players{}, Text{Text: motd}})
}

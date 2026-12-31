// Package hublink es el protocolo entre cada Colmena y la central de un bot de Discord compartido. Colmena siempre
// llama hacia fuera. Las dos partes se identifican con claves ed25519 y después intercambian mensajes JSON de un
// conjunto cerrado: solo hay órdenes de Discord hacia Colmena y respuestas hacia la central.
package hublink

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"time"
)

const (
	// Version cambia cuando las dos partes dejan de entenderse.
	Version = 1
	// Path es la única ruta que atiende la central.
	Path = "/colmena"

	// MaxFrame es lo más que ocupa un mensaje: sobra para el mayor que admite Discord.
	MaxFrame = 64 << 10
	// MaxPeople son las personas de Discord unidas a una misma Colmena.
	MaxPeople = 100
	// MaxCodeLife es lo más que dura un código anunciado.
	MaxCodeLife = 10 * time.Minute
)

// Lo que manda Colmena. Cada mensaje lleva un número y la central contesta a todos con TypeResult.
const (
	TypeCode    = "code"    // Code: hay un código para vincular
	TypeLinked  = "linked"  // Ref: el código valía y la cuenta quedó unida
	TypeUnlink  = "unlink"  // Person: esa persona ya no está unida
	TypeEdit    = "edit"    // Answer: la respuesta a una interacción
	TypeFollow  = "follow"  // Answer: otro mensaje, que solo ve quien pulsó
	TypeChoices = "choices" // Choices: sugerencias mientras se escribe
	TypeDirect  = "direct"  // Direct: un aviso por mensaje directo
)

// Lo que manda la central.
const (
	TypeInteraction = "interaction" // Interaction
	TypeUnlinked    = "unlinked"    // Person: se desvinculó en Discord o se unió a otra Colmena
	TypeResult      = "result"      // Result
)

// Frame es un mensaje. Data se lee con Decode según Type.
type Frame struct {
	Type string          `json:"type"`
	ID   uint64          `json:"id,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// Code anuncia un código por su huella (CodeHash): la central no conoce el código hasta que alguien lo escribe.
// La duración es relativa para que no importe que los relojes difieran.
type Code struct {
	Hash    string `json:"hash"`
	Seconds int    `json:"seconds"`
}

// Ref nombra una interacción.
type Ref struct {
	Ref string `json:"ref"`
}

// Person es el id de Discord de alguien.
type Person struct {
	Person string `json:"person"`
}

// Answer responde a una interacción.
type Answer struct {
	Ref     string  `json:"ref"`
	Message Message `json:"message"`
}

// Choices contesta a una interacción KindSuggest.
type Choices struct {
	Ref     string   `json:"ref"`
	Choices []Choice `json:"choices"`
}

// Choice es una sugerencia.
type Choice struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Direct es un mensaje directo a una persona unida a esta Colmena.
type Direct struct {
	Person  string  `json:"person"`
	Message Message `json:"message"`
}

// Result es cómo fue el mensaje con ese número; vacío es que bien.
type Result struct {
	Error Refusal `json:"error,omitempty"`
}

// Clases de interacción.
const (
	KindCommand = "command" // Name y Options
	KindButton  = "button"  // CustomID y Values
	KindSuggest = "suggest" // Name y Options, mientras se escribe
)

// Interaction es lo que alguien pidió en Discord. Nunca lleva su token: Ref solo vale en la conexión que la recibe.
type Interaction struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	Person string `json:"person"`
	// Username solo va al vincular, para enseñar en la web con quién se unió la cuenta.
	Username string            `json:"username,omitempty"`
	Locale   string            `json:"locale,omitempty"`
	Name     string            `json:"name,omitempty"`
	Options  map[string]string `json:"options,omitempty"`
	CustomID string            `json:"custom_id,omitempty"`
	Values   []string          `json:"values,omitempty"`
	// Private indica que se pulsó en un mensaje que solo ve esa persona; si no, en un aviso por mensaje directo.
	Private bool `json:"private,omitempty"`
}

// Message es un mensaje de Discord con solo lo que usa Colmena. No hay sitio para enlaces en botones, menciones,
// imágenes ni archivos.
type Message struct {
	Content    string      `json:"content"`
	Embeds     []Embed     `json:"embeds"`
	Components []Component `json:"components"`
}

// Embed es un recuadro.
type Embed struct {
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	Color       int     `json:"color"`
	Fields      []Field `json:"fields,omitempty"`
}

// Field es un apartado de un recuadro.
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Component es una fila, un botón o un menú, con los números de Discord.
type Component struct {
	Type        int         `json:"type"`
	Style       int         `json:"style,omitempty"`
	Label       string      `json:"label,omitempty"`
	CustomID    string      `json:"custom_id,omitempty"`
	Disabled    bool        `json:"disabled,omitempty"`
	Placeholder string      `json:"placeholder,omitempty"`
	Options     []Option    `json:"options,omitempty"`
	Components  []Component `json:"components,omitempty"`
}

// Option es una opción de un menú.
type Option struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Default bool   `json:"default,omitempty"`
}

// Refusal es por qué la central no hizo algo.
type Refusal string

// Motivos.
const (
	Expired  Refusal = "expired"  // la interacción no es de esta conexión o ya caducó
	Unlinked Refusal = "unlinked" // esa persona no está unida a esta Colmena
	Refused  Refusal = "refused"  // el contenido no se admite
	Busy     Refusal = "busy"     // demasiado seguido
	Failed   Refusal = "failed"   // Discord o la central no pudieron
)

// known cambia por Failed un motivo inventado: acaba en el registro de Colmena.
func (r Refusal) known() Refusal {
	switch r {
	case "", Expired, Unlinked, Refused, Busy, Failed:
		return r
	}
	return Failed
}

func (r Refusal) Error() string { return "la central no lo hizo: " + string(r) }

// ErrProtocol es un mensaje que no se entiende: la conexión se cierra.
var ErrProtocol = errors.New("mensaje no válido en la conexión del bot compartido")

// Encode prepara un mensaje.
func Encode(kind string, id uint64, data any) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(Frame{kind, id, raw})
	if err == nil && len(out) > MaxFrame {
		return nil, fmt.Errorf("%w: demasiado grande", ErrProtocol)
	}
	return out, err
}

// Decode lee data sin admitir campos desconocidos ni nada detrás.
func Decode[T any](data []byte) (T, error) {
	var out, zero T
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil {
		return zero, ErrProtocol // sin el detalle, que repetiría lo recibido
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return zero, ErrProtocol
	}
	return out, nil
}

// CodeHash es la huella de un código de vinculación, sin guiones, espacios ni diferencias de mayúsculas.
func CodeHash(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(code))))
	return hex.EncodeToString(sum[:])
}

// ID identifica a una Colmena: es la huella de su clave.
func ID(key ed25519.PublicKey) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:16])
}

// FormatKey escribe la clave pública de una central para fijarla en Colmena.
func FormatKey(key ed25519.PublicKey) string { return base64.RawURLEncoding.EncodeToString(key) }

// ParseKey lee lo que escribe FormatKey.
func ParseKey(s string) (ed25519.PublicKey, error) {
	key, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("la clave de la central no vale")
	}
	return key, nil
}

// CleanAddress comprueba la dirección pública de una central y la deja como se firma. Sin cifrar solo vale en este
// mismo equipo.
func CleanAddress(address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Hostname() == "" || u.Path != Path || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("la dirección de la central debe ser como wss://equipo.red.ts.net" + Path)
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); u.Scheme != "wss" && (u.Scheme != "ws" || ip == nil || !ip.IsLoopback()) {
		return "", errors.New("la central solo se usa con wss://")
	}
	return (&url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Host), Path: Path}).String(), nil
}

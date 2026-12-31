// Package discord es el bot de Discord de Colmena: se conecta al Gateway (solo abre conexiones hacia fuera, así que
// no hace falta publicar el equipo), atiende órdenes de barra y deja que cada persona actúe con su cuenta de Colmena.
// Quién puede hacer qué no se decide aquí: lo dice Panel.Permit, que es la regla de la API.
package discord

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/skulls562/colmena/internal/throttle"
)

// Need es lo que una orden necesita en un servidor. Quien implementa Panel lo traduce a la ruta equivalente de la API.
type Need uint8

// Lo que puede pedir una orden.
const (
	NeedView    Need = iota + 1 // verlo, como GET /api/instances/{id}
	NeedPlayers                 // quién está conectado, como GET …/minecraft/players
	NeedPower                   // encender y apagar, como POST …/start y …/stop
)

// Server es lo que el bot enseña de un servidor.
type Server struct {
	ID    string
	Name  string
	State string // instance.State
	// Players son los conectados; solo se enseñan a quien pasa NeedPlayers.
	Players []string
}

// Action es una orden de energía.
type Action string

// Órdenes de energía. Las tres piden NeedPower.
const (
	ActionStart   Action = "start"
	ActionStop    Action = "stop"
	ActionRestart Action = "restart"
)

// Details es lo que el panel enseña de más de un servidor, ya recortado a lo que puede ver la cuenta.
type Details struct {
	Address         string // para entrar desde fuera de casa; vacía si no la hay o no se puede enseñar
	LocalAddress    string // para entrar desde la misma red; vacía si no se puede enseñar
	Software        string // nombre del tipo de servidor (Paper, Forge…); vacío si no es de Minecraft
	MCVersion       string
	PlayersMax      int       // 0 si no se sabe
	StartedAt       time.Time // desde cuándo está en marcha; cero si no lo está
	RAMMB, RAMMaxMB int
	TPS             *float64
}

// Panel es lo que el bot necesita de Colmena. Ningún método confía en lo que venga de Discord: la cuenta sale del
// vínculo y el servidor, de Servers.
type Panel interface {
	// AccountName da el nombre de una cuenta que puede entrar; falla si ya no existe o se está quitando.
	AccountName(ctx context.Context, accountID string) (string, error)
	// Permit es la regla de la API (incluido el segundo factor) aplicada a la cuenta, leída en este momento. nil es
	// que puede.
	Permit(ctx context.Context, accountID, serverID string, need Need) error
	// Servers devuelve todos los del equipo: el bot los filtra con Permit antes de enseñar nada.
	Servers(ctx context.Context) ([]Server, error)
	// Details pide lo mismo que la API para enseñarlo; lo que no se sepa o no se pueda ver va vacío.
	Details(ctx context.Context, accountID, serverID string) (Details, error)
	// Power enciende, apaga o reinicia y lo deja en la auditoría a nombre de la cuenta. El bot llama antes a Permit.
	Power(ctx context.Context, accountID, serverID string, action Action) error
}

// Refusal es un error que se le puede decir tal cual a quien escribió la orden. Los demás solo van al registro.
type Refusal struct {
	Message string
	// English es la misma frase en inglés; vacía, se dice Message.
	English string
}

func (r *Refusal) Error() string { return r.Message }

// Errores que detienen el bot: no sirve reintentar hasta que se cambie algo.
var (
	ErrToken   = errors.New("discord no acepta el token del bot: genera uno nuevo y vuelve a ponerlo")
	ErrRefused = errors.New("discord rechazó la conexión del bot; revisa la aplicación en el portal de desarrolladores")
)

// Token es el token del bot. No se puede imprimir, registrar ni serializar por descuido.
type Token struct{ value *string }

// NewToken guarda el token sin los espacios de alrededor.
func NewToken(s string) Token {
	s = strings.TrimSpace(s)
	return Token{&s}
}

const hidden = "[token oculto]"

// String implementa fmt.Stringer.
func (Token) String() string { return hidden }

// GoString implementa fmt.GoStringer.
func (Token) GoString() string { return hidden }

// MarshalText implementa encoding.TextMarshaler.
func (Token) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// LogValue implementa slog.LogValuer.
func (Token) LogValue() slog.Value { return slog.StringValue(hidden) }

const maxToken = 256

func (t Token) reveal() string {
	if t.value == nil {
		return ""
	}
	return *t.value
}

// valid evita que un token mal pegado acabe en una cabecera.
func (t Token) valid() bool {
	s := t.reveal()
	return s != "" && len(s) <= maxToken && !strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' })
}

// Config es lo que necesita el bot.
type Config struct {
	Token Token
	Panel Panel
	Links *Links
	Log   *slog.Logger
	// Version de Colmena, para la cabecera User-Agent que pide Discord.
	Version string
}

// Status es cómo está el bot, para enseñarlo en la web.
type Status struct {
	Connected     bool
	Name          string // el nombre del bot en Discord
	ApplicationID string // para InviteURL
	Problem       string // por qué no está conectado
	// Code dice con el bot compartido qué es Problem; vacío con el propio.
	Code string
	// Idle es que el bot compartido no se conecta porque no hay nadie vinculado ni ningún código pendiente.
	Idle bool
}

// Bot es una conexión con Discord. Run se llama una sola vez.
type Bot struct {
	token    Token
	panel    Panel
	links    *Links
	log      *slog.Logger
	agent    string
	client   *http.Client
	out      transport
	wsClient *http.Client
	handles  sync.WaitGroup
	busy     chan struct{}
	// forward, si existe, recibe las interacciones en lugar de este bot: transport.go, Central.
	forward func(context.Context, interaction)

	registerState atomic.Int32

	// Lo que sigue al panel y a los avisos: panel.go, watch.go y alerts.go.
	events chan Event
	outbox chan alert
	alerts *throttle.Throttle
	follow follow

	mu     sync.Mutex
	status Status

	// Lo que cambian las pruebas.
	api            string
	gatewayAllowed func(string) bool
	minBackoff     time.Duration
	maxBackoff     time.Duration
	identifyGap    time.Duration
	minHeartbeat   time.Duration
	healthyAfter   time.Duration
}

const (
	apiBase       = "https://discord.com/api/v10"
	projectURL    = "https://github.com/skulls562/colmena"
	maxConcurrent = 8
)

// New comprueba la configuración; no abre ninguna conexión.
func New(c Config) (*Bot, error) {
	if !c.Token.valid() {
		return nil, ErrToken
	}
	b, err := newBot(c)
	if err != nil {
		return nil, err
	}
	b.out = restTransport{b}
	return b, nil
}

// newBot prepara el bot sin decidir por dónde contesta.
func newBot(c Config) (*Bot, error) {
	if c.Panel == nil || c.Links == nil {
		return nil, errors.New("al bot de Discord le faltan el panel o los vínculos")
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	// La API y el Gateway no redirigen: seguir una redirección podría llevar el token a otra parte.
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	version := cleanHeader(c.Version)
	return &Bot{
		token: c.Token, panel: c.Panel, links: c.Links, log: c.Log,
		agent: "DiscordBot (" + projectURL + ", " + version + ")",
		client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: noRedirect,
		},
		// El Gateway usa el timeout del contexto al conectar; Client.Timeout cortaría la conexión viva.
		wsClient: &http.Client{CheckRedirect: noRedirect},
		busy:     make(chan struct{}, maxConcurrent),
		events:   make(chan Event, maxEvents), outbox: make(chan alert, maxEvents),
		alerts: throttle.New(alertGap, maxAlertGap),
		follow: newFollow(),
		api:    apiBase, gatewayAllowed: discordGateway,
		minBackoff: time.Second, maxBackoff: 2 * time.Minute,
		// Discord admite un identify cada 5 s y 1000 al día.
		identifyGap:  5 * time.Second,
		minHeartbeat: time.Second,
		healthyAfter: 30 * time.Second,
	}, nil
}

func cleanHeader(s string) string {
	var out strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r >= ' ' && r <= '~' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// discordGateway indica si a esa dirección se le puede mandar el token.
func discordGateway(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "wss" || u.Opaque != "" || u.User != nil || u.Fragment != "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	if u.Path != "" && u.Path != "/" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	sub, ok := strings.CutSuffix(host, ".discord.gg")
	if !ok || sub == "" {
		return false
	}
	for label := range strings.SplitSeq(sub, ".") {
		if label == "" || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		if strings.ContainsFunc(label, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
		}) {
			return false
		}
	}
	return true
}

// InviteURL es el enlace para añadir el bot a un servidor de Discord. No pide ningún permiso en él.
func InviteURL(applicationID string) string {
	return "https://discord.com/oauth2/authorize?" + url.Values{
		"client_id": {applicationID}, "scope": {"bot applications.commands"}, "permissions": {"0"},
	}.Encode()
}

// Status devuelve cómo está el bot.
func (b *Bot) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.status
}

func (b *Bot) setStatus(change func(*Status)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change(&b.status)
}
